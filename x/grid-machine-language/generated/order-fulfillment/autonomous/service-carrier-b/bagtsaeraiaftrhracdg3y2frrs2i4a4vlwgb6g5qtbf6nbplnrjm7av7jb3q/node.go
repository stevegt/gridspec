package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ipfs/go-cid"

	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

const (
	compiledMode          = "service"
	compiledProgram       = "bagtsaerafzulza3dk6cx2fbno6kifhqdxingohzws4sp5h5sgy6g2xmnmn6q"
	compiledISA           = "bagtsaeraszqxlvxdknhnfxx7imftslmuw7asbkcc3ypniufhcz6hbm3pibyq"
	compiledSubject       = "bafkreifivp4ptparx26wybwcrpu4566fufs32buloy52n5aapqiqi6yozu"
	compiledRoleArtifact  = ""
	compiledLibgrid       = "bagtsaera2yl5gh3gz42m2vgetgnvfxn2rzunuhapwxxccedol7cujoc5xtnq"
	compiledServiceModule = "bagtsaeraggno724flmjrnodln7sm7lt3otwv5pb5dmgppl4uciojs4bxcy4q"
	compiledServiceTarget = "bagtsaeragwk5npk6ottmelptxomk6j4wcsydcz6sqb54y35nr37oncbyx2ba"
)

type routeConfig struct {
	Selector    string `json:"selector"`
	Destination string `json:"destination"`
	Address     string `json:"address"`
	Key         string `json:"key"`
}

type nodeConfig struct {
	Store          string        `json:"store"`
	Listen         string        `json:"listen"`
	Run            string        `json:"run"`
	Key            string        `json:"key"`
	BootstrapCAR   string        `json:"bootstrap_car"`
	LauncherDir    string        `json:"launcher_dir"`
	RepositoryRoot string        `json:"repository_root"`
	Ready          string        `json:"ready"`
	Completion     string        `json:"completion"`
	Fault          string        `json:"fault"`
	RetryMillis    int           `json:"retry_millis"`
	Start          bool          `json:"start"`
	Routes         []routeConfig `json:"routes"`
}

type outboxRecord struct {
	Selector string `json:"selector"`
	Root     string `json:"root"`
	Frame    []byte `json:"frame"`
}

type serviceRecord struct {
	Effect         string `json:"effect"`
	Request        string `json:"request"`
	Reply          string `json:"reply"`
	ReplySignature string `json:"reply_signature"`
	Capability     string `json:"capability"`
	Role           string `json:"role"`
	Protocol       string `json:"protocol"`
	Clock          int64  `json:"clock"`
}

type runtime struct {
	ctx           context.Context
	config        nodeConfig
	store         *gridmachine.DirectoryStore
	private       ed25519.PrivateKey
	public        cid.Cid
	program       cid.Cid
	isa           cid.Cid
	runCID        cid.Cid
	subject       cid.Cid
	artifact      cid.Cid
	libgrid       cid.Cid
	workflow      gridmachine.OrderWorkflow
	runner        gridmachine.AgentRunner
	serviceTarget gridmachine.ServiceTarget
	routes        map[string]routeConfig
	processMu     sync.Mutex
}

func main() {
	configPath := flag.String("config", "", "checked node configuration")
	flag.Parse()
	if *configPath == "" {
		fatalf("-config is required")
	}
	data, err := os.ReadFile(*configPath)
	if err != nil {
		fatalf("read config: %v", err)
	}
	var config nodeConfig
	if err := json.Unmarshal(data, &config); err != nil {
		fatalf("decode config: %v", err)
	}
	node, err := openRuntime(context.Background(), config)
	if err != nil {
		fatalf("open node: %v", err)
	}
	if err := node.run(); err != nil {
		fatalf("run node: %v", err)
	}
}

func fatalf(format string, values ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", values...)
	os.Exit(1)
}

func parseCID(text, name string) (cid.Cid, error) {
	value, err := cid.Parse(text)
	if err != nil || !value.Defined() || value.String() != text {
		return cid.Undef, fmt.Errorf("%s is not a canonical CID", name)
	}
	return value, nil
}

func parseOptionalCID(text, name string) (cid.Cid, error) {
	if text == "" {
		return cid.Undef, nil
	}
	return parseCID(text, name)
}

func openRuntime(ctx context.Context, config nodeConfig) (*runtime, error) {
	if config.Store == "" || config.Listen == "" || config.Run == "" || config.Key == "" || config.BootstrapCAR == "" || config.Ready == "" {
		return nil, fmt.Errorf("store, listen, run, key, bootstrap CAR, and ready path are required")
	}
	if config.RetryMillis <= 0 {
		config.RetryMillis = 100
	}
	store, err := gridmachine.OpenDirectoryStore(config.Store)
	if err != nil {
		return nil, err
	}
	if _, err := gridmachine.ImportTransferCARv2(ctx, config.BootstrapCAR, store); err != nil {
		return nil, fmt.Errorf("import checked launch CAR: %w", err)
	}
	key, err := os.ReadFile(config.Key)
	if err != nil {
		return nil, err
	}
	if len(key) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("private key has %d bytes", len(key))
	}
	result := &runtime{ctx: ctx, config: config, store: store, private: ed25519.PrivateKey(key), routes: make(map[string]routeConfig)}
	if result.program, err = parseCID(compiledProgram, "compiled program"); err != nil {
		return nil, err
	}
	if result.isa, err = parseCID(compiledISA, "compiled ISA"); err != nil {
		return nil, err
	}
	if result.runCID, err = parseCID(config.Run, "configured run"); err != nil {
		return nil, err
	}
	if result.subject, err = parseCID(compiledSubject, "compiled subject"); err != nil {
		return nil, err
	}
	if result.artifact, err = parseOptionalCID(compiledRoleArtifact, "compiled role artifact"); err != nil {
		return nil, err
	}
	if result.libgrid, err = parseCID(compiledLibgrid, "compiled libgrid"); err != nil {
		return nil, err
	}
	if compiledMode == "service" {
		if result.artifact, err = parseCID(compiledServiceTarget, "compiled service target"); err != nil {
			return nil, err
		}
	}
	result.public, err = gridmachine.PutAgentPublicKey(ctx, store, result.private.Public().(ed25519.PublicKey))
	if err != nil {
		return nil, err
	}
	for _, route := range config.Routes {
		selector, err := parseCID(route.Selector, "route selector")
		if err != nil {
			return nil, fmt.Errorf("invalid route selector: %w", err)
		}
		if route.Address == "" {
			return nil, fmt.Errorf("route %s has no address", selector)
		}
		if _, duplicate := result.routes[selector.KeyString()]; duplicate {
			return nil, fmt.Errorf("duplicate route %s", selector)
		}
		if _, err := parseCID(route.Destination, "route destination"); err != nil {
			return nil, err
		}
		if _, err := parseCID(route.Key, "route key"); err != nil {
			return nil, err
		}
		result.routes[selector.KeyString()] = route
	}
	result.workflow, err = gridmachine.BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		return nil, err
	}
	if !result.workflow.Image.Descriptor.Equals(result.program) || !result.workflow.Builtins.ISA.Equals(result.isa) {
		return nil, fmt.Errorf("checked launch program or ISA differs from compiled node")
	}
	runContext, err := gridmachine.LoadISARunContext(ctx, store, result.runCID)
	if err != nil || !runContext.Program.Equals(result.program) {
		return nil, fmt.Errorf("checked launch run differs from compiled program: %w", err)
	}
	if compiledMode == "role" {
		if !result.artifact.Defined() || config.LauncherDir == "" || config.RepositoryRoot == "" {
			return nil, fmt.Errorf("role artifact, launcher directory, and repository root are required")
		}
		if err := os.MkdirAll(config.LauncherDir, 0o700); err != nil {
			return nil, err
		}
		processLauncher, err := os.MkdirTemp(config.LauncherDir, "process-")
		if err != nil {
			return nil, err
		}
		reducer, err := gridmachine.BuildTargetReducer(ctx, store, result.artifact, gridmachine.TargetLauncherOptions{
			Directory: processLauncher, RepositoryRoot: config.RepositoryRoot,
			Go: "go", Chrome: "chromium", CC: "cc", Clang: "clang", WASMLD: "wasm-ld",
			AVRGCC: "avr-gcc", SimAVR: "simavr", RustC: "rustc",
		})
		if err != nil {
			return nil, err
		}
		sourceArtifact, err := gridmachine.ResolveRoleTargetArtifact(ctx, store, result.artifact)
		if err != nil {
			return nil, err
		}
		result.runner = gridmachine.AgentRunner{Store: store, PrivateKey: result.private, Artifact: sourceArtifact.CID, Reducer: reducer}
	} else if compiledMode == "service" {
		serviceModule, err := parseCID(compiledServiceModule, "compiled service module")
		if err != nil {
			return nil, err
		}
		artifact, err := gridmachine.ResolveServiceTargetArtifact(ctx, store, result.artifact)
		if err != nil || !artifact.Module.Equals(serviceModule) {
			return nil, fmt.Errorf("compiled service target selects another module: %w", err)
		}
		if err := os.MkdirAll(config.LauncherDir, 0o700); err != nil {
			return nil, err
		}
		processLauncher, err := os.MkdirTemp(config.LauncherDir, "service-")
		if err != nil {
			return nil, err
		}
		result.serviceTarget, err = gridmachine.BuildServiceTarget(ctx, store, result.artifact, gridmachine.ServiceTargetOptions{
			Directory: processLauncher, Go: "go", CC: "cc", Clang: "clang", WASMLD: "wasm-ld", RustC: "rustc",
		})
		if err != nil {
			return nil, err
		}
	} else {
		return nil, fmt.Errorf("unknown compiled node mode %q", compiledMode)
	}
	for _, directory := range []string{
		result.inboxPending(), result.inboxProcessed(), result.outboxPending(), result.outboxSent(),
		filepath.Join(config.Store, "service-ledger"), filepath.Join(config.Store, "fault-markers"),
	} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (node *runtime) run() error {
	listener, err := net.Listen("tcp", node.config.Listen)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(node.config.Ready), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(node.config.Ready, []byte(listener.Addr().String()+"\n"), 0o600); err != nil {
		return err
	}
	go node.serve(listener)
	if err := node.processInbox(); err != nil {
		return err
	}
	if compiledMode == "role" && node.config.Start {
		if err := node.ensureInitialDelivery(); err != nil {
			return err
		}
	}
	ticker := time.NewTicker(time.Duration(node.config.RetryMillis) * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		if err := node.processInbox(); err != nil {
			fmt.Fprintf(os.Stderr, "process inbox: %v\n", err)
		}
		if err := node.sendPending(); err != nil {
			fmt.Fprintf(os.Stderr, "send pending: %v\n", err)
		}
	}
	return nil
}

func (node *runtime) serve(listener net.Listener) {
	for {
		connection, err := listener.Accept()
		if err != nil {
			fatalf("accept peer: %v", err)
		}
		go node.handleConnection(connection)
	}
}

func (node *runtime) handleConnection(connection net.Conn) {
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(30 * time.Second))
	frame, err := gridmachine.ReadPeerFrame(connection, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read peer: %v\n", err)
		return
	}
	if err := gridmachine.ImportTransferBundle(node.ctx, frame.Bundle, node.store); err != nil {
		fmt.Fprintf(os.Stderr, "import peer: %v\n", err)
		return
	}
	message, signature, err := gridmachine.LoadSignedNodeMessage(node.ctx, node.store, frame.Bundle.Root)
	if err != nil || message.Kind != frame.Kind || !signature.Signer.Equals(frame.Sender) ||
		!message.Program.Equals(node.program) || !message.Run.Defined() {
		fmt.Fprintf(os.Stderr, "verify peer: %v\n", err)
		return
	}
	expectedDestination := node.subject
	if compiledMode == "service" {
		expectedDestination = node.public
	}
	if !frame.Destination.Equals(expectedDestination) {
		fmt.Fprintf(os.Stderr, "peer selected another destination\n")
		return
	}
	encoded, err := gridmachine.EncodePeerFrame(frame)
	if err != nil {
		return
	}
	if _, err := writeOnce(filepath.Join(node.inboxPending(), frame.Bundle.Root.String()+".frame"), encoded); err != nil {
		fmt.Fprintf(os.Stderr, "persist peer: %v\n", err)
		return
	}
	ackMessage, ackSignature, err := gridmachine.SignNodeMessage(node.ctx, node.store, node.private, gridmachine.NodeMessage{
		Kind: gridmachine.PeerAck, Program: node.program, Run: message.Run,
		Message: frame.Bundle.Root, Clock: message.Clock,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "sign ack: %v\n", err)
		return
	}
	_ = ackMessage
	bundle, err := gridmachine.BuildNodeMessageBundle(node.ctx, node.store, ackSignature.CID)
	if err != nil {
		return
	}
	ack := gridmachine.PeerFrame{Kind: gridmachine.PeerAck, Sender: node.public, Destination: frame.Sender, Bundle: bundle}
	if err := gridmachine.WritePeerFrame(connection, ack); err != nil {
		fmt.Fprintf(os.Stderr, "write ack: %v\n", err)
		return
	}
	if err := node.processInbox(); err != nil {
		fmt.Fprintf(os.Stderr, "process accepted peer: %v\n", err)
	}
}

func (node *runtime) ensureInitialDelivery() error {
	marker := filepath.Join(node.config.Store, "initial-delivery")
	if _, err := os.Stat(marker); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, signature, err := gridmachine.SignNodeMessage(node.ctx, node.store, node.private, gridmachine.NodeMessage{
		Kind: gridmachine.PeerDelivery, Program: node.program, Run: node.runCID,
		Role: node.subject, Clock: 1,
	})
	if err != nil {
		return err
	}
	bundle, err := gridmachine.BuildNodeMessageBundle(node.ctx, node.store, signature.CID)
	if err != nil {
		return err
	}
	frame := gridmachine.PeerFrame{Kind: gridmachine.PeerDelivery, Sender: node.public, Destination: node.subject, Bundle: bundle}
	encoded, err := gridmachine.EncodePeerFrame(frame)
	if err != nil {
		return err
	}
	if _, err := writeOnce(filepath.Join(node.inboxPending(), signature.CID.String()+".frame"), encoded); err != nil {
		return err
	}
	if _, err := writeOnce(marker, []byte(signature.CID.String()+"\n")); err != nil {
		return err
	}
	return node.processInbox()
}

func (node *runtime) processInbox() error {
	node.processMu.Lock()
	defer node.processMu.Unlock()
	entries, err := os.ReadDir(node.inboxPending())
	if err != nil {
		return err
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].Name() < entries[right].Name() })
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".frame") {
			continue
		}
		path := filepath.Join(node.inboxPending(), entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		frame, err := gridmachine.ReadPeerFrame(bytes.NewReader(data), 0)
		if err != nil {
			return err
		}
		message, signature, err := gridmachine.LoadSignedNodeMessage(node.ctx, node.store, frame.Bundle.Root)
		if err != nil || !signature.Signer.Equals(frame.Sender) {
			return fmt.Errorf("verify durable inbox %s: %w", entry.Name(), err)
		}
		if compiledMode == "role" {
			err = node.processRoleMessage(message, signature)
		} else {
			err = node.processServiceMessage(message, signature)
		}
		if err != nil {
			return fmt.Errorf("process %s: %w", entry.Name(), err)
		}
		if err := os.Rename(path, filepath.Join(node.inboxProcessed(), entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (node *runtime) processRoleMessage(message gridmachine.NodeMessage, signature gridmachine.DetachedSignature) error {
	if !message.Role.Equals(node.subject) {
		return fmt.Errorf("node message belongs to another role")
	}
	switch message.Kind {
	case gridmachine.PeerCapabilityGrant:
		route, err := node.route(message.Protocol)
		if err != nil {
			return err
		}
		expected, _ := parseCID(route.Key, "service route key")
		if !signature.Signer.Equals(expected) {
			return fmt.Errorf("capability grant signer is not selected provider")
		}
		effect, err := gridmachine.LoadSideEffectProtocol(node.ctx, node.store, message.Protocol)
		if err != nil {
			return err
		}
		if _, err := gridmachine.VerifyCapabilityToken(
			node.ctx, node.store, message.Capability, node.public, effect.CapabilityClass,
			message.Run, message.Protocol, message.Clock,
		); err != nil {
			return err
		}
		return node.queueMessage(gridmachine.NodeMessage{
			Kind: gridmachine.PeerServiceRequest, Program: node.program, Run: message.Run,
			Role: node.subject, Protocol: message.Protocol, Request: message.Request,
			Acceptance: message.Acceptance, Capability: message.Capability, Clock: message.Clock,
		}, message.Protocol)
	case gridmachine.PeerDelivery, gridmachine.PeerServiceReply:
		if message.Kind == gridmachine.PeerServiceReply {
			route, err := node.route(message.Protocol)
			if err != nil {
				return err
			}
			expected, _ := parseCID(route.Key, "service route key")
			if !signature.Signer.Equals(expected) {
				return fmt.Errorf("service reply wrapper signer is not selected provider")
			}
		}
		request := gridmachine.AgentRunRequest{
			Program: node.program, Run: message.Run, Role: node.subject,
			Incoming: message.Message, Clock: message.Clock,
		}
		if message.Kind == gridmachine.PeerServiceReply {
			request.IncomingSignature = message.MessageSignature
			request.Capability = message.Capability
		}
		result, _, err := gridmachine.RunOrRecoverAgentOnce(node.ctx, node.runner, request)
		if err != nil {
			return err
		}
		transition, err := gridmachine.LoadAgentTransition(node.ctx, node.store, result.Transition)
		if err != nil {
			return err
		}
		switch result.Outcome.Kind {
		case gridmachine.ISAActionHandoff:
			return node.queueMessage(gridmachine.NodeMessage{
				Kind: gridmachine.PeerDelivery, Program: node.program, Run: message.Run,
				Role: result.Outcome.Role, Message: result.Message, Clock: transition.Clock + 1,
			}, result.Outcome.Role)
		case gridmachine.ISAActionRequest:
			return node.queueMessage(gridmachine.NodeMessage{
				Kind: gridmachine.PeerCapabilityRequest, Program: node.program, Run: message.Run,
				Role: node.subject, Protocol: result.Outcome.Protocol, Request: result.Message,
				Acceptance: result.Acceptance, Clock: transition.Clock + 1,
			}, result.Outcome.Protocol)
		case gridmachine.ISAActionHalt:
			completion := map[string]string{
				"program": node.program.String(), "run": message.Run.String(), "role": node.subject.String(),
				"acceptance": result.Acceptance.String(), "transition": result.Transition.String(),
				"state": result.Outcome.State.String(), "result": result.Outcome.Result.String(),
			}
			encoded, _ := json.MarshalIndent(completion, "", "  ")
			encoded = append(encoded, '\n')
			if node.config.Completion == "" {
				return fmt.Errorf("completion path is required for halting role")
			}
			_, err := writeOnce(node.config.Completion, encoded)
			return err
		default:
			return fmt.Errorf("unexpected role action %q", result.Outcome.Kind)
		}
	default:
		return fmt.Errorf("role cannot process %q", message.Kind)
	}
}

func (node *runtime) processServiceMessage(message gridmachine.NodeMessage, signature gridmachine.DetachedSignature) error {
	if message.Kind != gridmachine.PeerCapabilityRequest && message.Kind != gridmachine.PeerServiceRequest {
		return fmt.Errorf("service cannot process %q", message.Kind)
	}
	accepted, err := gridmachine.VerifySideEffectRequestAcceptance(node.ctx, node.store, message.Request, message.Acceptance)
	if err != nil {
		return err
	}
	if !accepted.Agent.Equals(signature.Signer) || !accepted.Role.Equals(message.Role) {
		return fmt.Errorf("service caller is not the accepted request signer")
	}
	effect, err := gridmachine.LoadSideEffectProtocol(node.ctx, node.store, message.Protocol)
	if err != nil {
		return err
	}
	if message.Kind == gridmachine.PeerCapabilityRequest {
		notBefore := message.Clock - 1
		if notBefore < 0 {
			notBefore = 0
		}
		grant, err := gridmachine.IssueCapabilityToken(
			node.ctx, node.store, node.private, accepted.Agent, effect.CapabilityClass,
			message.Run, message.Protocol, notBefore, message.Clock+100,
		)
		if err != nil {
			return err
		}
		return node.queueMessage(gridmachine.NodeMessage{
			Kind: gridmachine.PeerCapabilityGrant, Program: node.program, Run: message.Run,
			Role: message.Role, Protocol: message.Protocol, Request: message.Request,
			Acceptance: message.Acceptance, Capability: grant.Signature, Clock: message.Clock,
		}, message.Role)
	}
	recordPath := filepath.Join(node.config.Store, "service-ledger", message.Request.String()+".json")
	var record serviceRecord
	if data, err := os.ReadFile(recordPath); err == nil {
		if err := json.Unmarshal(data, &record); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else {
		count, err := node.serviceCount(effect.Name)
		if err != nil {
			return err
		}
		result, err := node.serviceTarget.Evaluate(node.ctx, effect.Name, count)
		if err != nil {
			return err
		}
		payload, err := gridmachine.PutISAValue(node.ctx, node.store, node.workflow, result.Payload)
		if err != nil {
			return err
		}
		reply, replySignature, err := gridmachine.CreateSignedSideEffectReply(
			node.ctx, node.store, node.private, message.Capability, message.Acceptance,
			message.Request, result.Status, payload, message.Clock,
		)
		if err != nil {
			return err
		}
		record = serviceRecord{
			Effect: effect.Name, Request: message.Request.String(), Reply: reply.String(),
			ReplySignature: replySignature.String(), Capability: message.Capability.String(),
			Role: message.Role.String(), Protocol: message.Protocol.String(), Clock: message.Clock,
		}
		encoded, _ := json.MarshalIndent(record, "", "  ")
		encoded = append(encoded, '\n')
		if _, err := writeOnce(recordPath, encoded); err != nil {
			return err
		}
		node.maybeFault("after-service-commit")
	}
	reply, err := parseCID(record.Reply, "ledger reply")
	if err != nil {
		return err
	}
	replySignature, err := parseCID(record.ReplySignature, "ledger reply signature")
	if err != nil {
		return err
	}
	capability, err := parseCID(record.Capability, "ledger capability")
	if err != nil {
		return err
	}
	return node.queueMessage(gridmachine.NodeMessage{
		Kind: gridmachine.PeerServiceReply, Program: node.program, Run: message.Run,
		Role: message.Role, Protocol: message.Protocol, Request: message.Request,
		Message: reply, Capability: capability, MessageSignature: replySignature, Clock: message.Clock,
	}, message.Role)
}

func (node *runtime) serviceCount(effect string) (int, error) {
	entries, err := os.ReadDir(filepath.Join(node.config.Store, "service-ledger"))
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(node.config.Store, "service-ledger", entry.Name()))
		if err != nil {
			return 0, err
		}
		var record serviceRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return 0, err
		}
		if record.Effect == effect {
			count++
		}
	}
	return count, nil
}

func (node *runtime) queueMessage(message gridmachine.NodeMessage, selector cid.Cid) error {
	route, err := node.route(selector)
	if err != nil {
		return err
	}
	destination, _ := parseCID(route.Destination, "route destination")
	_, signature, err := gridmachine.SignNodeMessage(node.ctx, node.store, node.private, message)
	if err != nil {
		return err
	}
	bundle, err := gridmachine.BuildNodeMessageBundle(node.ctx, node.store, signature.CID)
	if err != nil {
		return err
	}
	frame, err := gridmachine.EncodePeerFrame(gridmachine.PeerFrame{
		Kind: message.Kind, Sender: node.public, Destination: destination, Bundle: bundle,
	})
	if err != nil {
		return err
	}
	record, _ := json.Marshal(outboxRecord{Selector: selector.String(), Root: signature.CID.String(), Frame: frame})
	if _, err := writeOnce(filepath.Join(node.outboxPending(), signature.CID.String()+".json"), record); err != nil {
		return err
	}
	if compiledMode == "role" {
		node.maybeFault("after-queue")
	}
	return nil
}

func (node *runtime) sendPending() error {
	entries, err := os.ReadDir(node.outboxPending())
	if err != nil {
		return err
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].Name() < entries[right].Name() })
	var first error
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(node.outboxPending(), entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var record outboxRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return err
		}
		selector, err := parseCID(record.Selector, "outbox selector")
		if err != nil {
			return err
		}
		route, err := node.route(selector)
		if err != nil {
			return err
		}
		if err := node.sendRecord(route, record); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if err := os.Rename(path, filepath.Join(node.outboxSent(), entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return first
}

func (node *runtime) sendRecord(route routeConfig, record outboxRecord) error {
	connection, err := net.DialTimeout("tcp", route.Address, 2*time.Second)
	if err != nil {
		return err
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := io.Copy(connection, bytes.NewReader(record.Frame)); err != nil {
		return err
	}
	ackFrame, err := gridmachine.ReadPeerFrame(connection, 0)
	if err != nil {
		return err
	}
	if ackFrame.Kind != gridmachine.PeerAck || !ackFrame.Destination.Equals(node.public) {
		return fmt.Errorf("peer returned an invalid acknowledgement frame")
	}
	if err := gridmachine.ImportTransferBundle(node.ctx, ackFrame.Bundle, node.store); err != nil {
		return err
	}
	ack, signature, err := gridmachine.LoadSignedNodeMessage(node.ctx, node.store, ackFrame.Bundle.Root)
	if err != nil {
		return err
	}
	expected, _ := parseCID(route.Key, "route key")
	root, _ := parseCID(record.Root, "outbox root")
	if !signature.Signer.Equals(expected) || !ack.Message.Equals(root) {
		return fmt.Errorf("acknowledgement signer or root does not match delivery")
	}
	return nil
}

func (node *runtime) route(selector cid.Cid) (routeConfig, error) {
	route, found := node.routes[selector.KeyString()]
	if !found {
		return routeConfig{}, fmt.Errorf("no checked route for %s", selector)
	}
	return route, nil
}

func (node *runtime) maybeFault(name string) {
	if node.config.Fault != name {
		return
	}
	path := filepath.Join(node.config.Store, "fault-markers", name)
	created, err := writeOnce(path, []byte("armed\n"))
	if err != nil {
		fatalf("write fault marker: %v", err)
	}
	if created {
		fmt.Fprintf(os.Stderr, "FAULT %s\n", name)
		select {}
	}
}

func (node *runtime) inboxPending() string {
	return filepath.Join(node.config.Store, "node-inbox", "pending")
}
func (node *runtime) inboxProcessed() string {
	return filepath.Join(node.config.Store, "node-inbox", "processed")
}
func (node *runtime) outboxPending() string {
	return filepath.Join(node.config.Store, "node-outbox", "pending")
}
func (node *runtime) outboxSent() string {
	return filepath.Join(node.config.Store, "node-outbox", "sent")
}

func writeOnce(path string, data []byte) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		existing, readErr := os.ReadFile(path)
		if readErr != nil {
			return false, readErr
		}
		if !bytes.Equal(existing, data) {
			return false, fmt.Errorf("durable file %s already has different bytes", path)
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return false, err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return false, err
	}
	if err := file.Close(); err != nil {
		return false, err
	}
	return true, nil
}
