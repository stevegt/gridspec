package gridmachine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

type targetStepV1RecordingStore struct {
	Store
	mutex sync.Mutex
	puts  map[string]uint64
}

func (store *targetStepV1RecordingStore) Put(ctx context.Context, blockCID cid.Cid, data []byte) error {
	if err := store.Store.Put(ctx, blockCID, data); err != nil {
		return err
	}
	store.mutex.Lock()
	store.puts[blockCID.KeyString()]++
	store.mutex.Unlock()
	return nil
}

func (store *targetStepV1RecordingStore) putCount(blockCID cid.Cid) uint64 {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	return store.puts[blockCID.KeyString()]
}

type targetStepV1CorruptStore struct {
	Store
	corrupt cid.Cid
}

func (store targetStepV1CorruptStore) Get(ctx context.Context, blockCID cid.Cid) ([]byte, error) {
	data, err := store.Store.Get(ctx, blockCID)
	if err != nil {
		return nil, err
	}
	if blockCID.Equals(store.corrupt) && len(data) > 0 {
		result := bytes.Clone(data)
		result[len(result)-1] ^= 0xff
		return result, nil
	}
	return data, nil
}

type targetStepV1FailingPutStore struct {
	Store
	fail cid.Cid
}

func (store targetStepV1FailingPutStore) Put(ctx context.Context, blockCID cid.Cid, data []byte) error {
	if blockCID.Equals(store.fail) {
		return errors.New("injected put failure")
	}
	return store.Store.Put(ctx, blockCID, data)
}

type targetStepV1Fixture struct {
	root               string
	store              *targetStepV1RecordingStore
	assembler          WATAssembler
	protocols          TargetStepV1Protocols
	providerA          TargetStepV1BuildResult
	application        TargetStepV1BuildResult
	kernel             TargetStepV1BuildResult
	providerAStart     []byte
	providerAResult    []byte
	applicationRequest []byte
	applicationResult  []byte
	start              []byte
	denied             []byte
	suspension         []byte
	complete           []byte
	action             []byte
	actionCID          cid.Cid
	suspensionPolicy   cid.Cid
	limits             TargetStepV1Limits
}

func TestTargetStepV1ProtocolAndPrimitiveMessages(t *testing.T) {
	ctx := context.Background()
	store := newTargetStepV1MemoryStore()
	protocols, err := BootstrapTargetStepV1Protocols(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateTargetStepV1WIT(TargetStepV1WIT()); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTargetStepV1WIT([]byte("resource continuation")); err == nil {
		t.Fatal("WIT resource was allowed to replace a durable Grid continuation")
	}
	for _, blockCID := range []cid.Cid{
		protocols.ABI, protocols.Primitive, protocols.SourceMap, protocols.Artifact,
		protocols.BuildReceipt, protocols.ExecutionReceipt, protocols.Compiler,
		protocols.Engine, protocols.WIT, protocols.Conformance,
	} {
		if _, err := readExact(ctx, store, blockCID); err != nil {
			t.Fatalf("protocol block %s: %v", blockCID, err)
		}
	}
	request := GridPrimitiveV3Request{
		Operation: GridPrimitiveV3SHA256, Arguments: [][]byte{[]byte("payload")},
		Limits: targetStepV1TestLimits(),
	}
	encoded, requestCID, err := EncodeGridPrimitiveV3Request(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, decodedCID, err := DecodeGridPrimitiveV3Request(encoded)
	if err != nil || !decodedCID.Equals(requestCID) || decoded.Operation != request.Operation ||
		!bytes.Equal(decoded.Arguments[0], request.Arguments[0]) {
		t.Fatalf("primitive request round trip = %#v, %s, %v", decoded, decodedCID, err)
	}
	host, err := NewGridPrimitiveV3Host(ctx, store, nil, []byte("config"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := host.Close(context.Background()); err != nil {
			t.Errorf("close primitive host: %v", err)
		}
	})
	responseBytes, err := host.Execute(ctx, encoded)
	if err != nil {
		t.Fatal(err)
	}
	response, err := DecodeGridPrimitiveV3Response(responseBytes)
	if err != nil || !response.OK || !response.Request.Equals(requestCID) || len(response.Values) != 1 {
		t.Fatalf("primitive response = %#v, %v", response, err)
	}
	wantDigest := sha256.Sum256([]byte("payload"))
	if !bytes.Equal(response.Values[0], wantDigest[:]) {
		t.Fatalf("SHA-256 = %x, want %x", response.Values[0], wantDigest)
	}
	if _, _, err := DecodeGridPrimitiveV3Request([]byte("not Grid-CBOR")); err == nil {
		t.Fatal("malformed primitive request was accepted")
	}
}

func TestTargetStepV1EndToEndRestart(t *testing.T) {
	fixture := buildTargetStepV1Fixture(t)
	ctx := context.Background()
	wasmProtocols, err := WASMModuleCIDs()
	if err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]TargetStepV1BuildResult{
		"provider": fixture.providerA, "application": fixture.application, "kernel": fixture.kernel,
	} {
		module, readErr := readExact(ctx, fixture.store, build.Module)
		if readErr != nil {
			t.Fatal(readErr)
		}
		inputs, extractErr := ExtractBuildInputs(module)
		if extractErr != nil {
			t.Fatal(extractErr)
		}
		if len(inputs.Steps) != 2 ||
			!inputs.Steps[0].Compiler.Equals(fixture.protocols.Compiler) ||
			!inputs.Steps[1].Compiler.Equals(wasmProtocols.Assembler) ||
			len(inputs.Steps[1].Sources) != 1 || !inputs.Steps[1].Sources[0].Equals(build.WAT) {
			t.Fatalf("%s module build inputs = %#v", name, inputs)
		}
	}
	closure, err := TargetStepV1ClosureCIDs(
		ctx, fixture.store, fixture.providerA.Receipt, fixture.application.Receipt, fixture.kernel.Receipt,
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []cid.Cid{
		fixture.providerA.Module, fixture.application.Module, fixture.kernel.Module,
		fixture.protocols.ABI, fixture.protocols.Primitive, fixture.protocols.WIT,
	} {
		if !containsCID(closure, required) {
			t.Fatalf("target-step-v1 closure omits %s", required)
		}
	}
	host, err := NewGridPrimitiveV3Host(ctx, fixture.store, nil, []byte("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	session := TargetStepV1Session{
		Store: fixture.store, Host: host, KernelArtifact: fixture.kernel.Artifact,
		SuspensionProtocol: fixture.suspensionPolicy, Limits: fixture.limits,
		MaxKernelInvocations: 8,
	}
	first, err := session.Run(ctx, fixture.start)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Suspended || !bytes.Equal(first.Message, fixture.suspension) {
		t.Fatalf("first run = suspended %v, %x", first.Suspended, first.Message)
	}
	firstReceipt, err := LoadTargetStepV1ExecutionReceipt(ctx, fixture.store, first.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if firstReceipt.KernelInvocations != 3 || firstReceipt.ApplicationInvocations != 1 ||
		firstReceipt.DisposedInstances != 4 || !firstReceipt.ApplicationModule.Equals(fixture.application.Module) ||
		host.Stats().ActiveInstances != 0 {
		t.Fatalf("first execution receipt or live instances = %#v, %#v", firstReceipt, host.Stats())
	}
	if got := fixture.store.putCount(fixture.actionCID); got != 1 {
		t.Fatalf("accepted outside-action record put count = %d, want 1", got)
	}
	if err := host.Close(ctx); err != nil {
		t.Fatal(err)
	}

	// A new native engine and empty handle table resume only from the durable
	// suspension message and disk CAS. Replaying that same continuation is also
	// deterministic and cannot repeat the accepted outside-action record.
	restartedHost, err := NewGridPrimitiveV3Host(ctx, fixture.store, nil, []byte("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := restartedHost.Close(context.Background()); err != nil {
			t.Errorf("close restarted primitive host: %v", err)
		}
	}()
	session.Host = restartedHost
	for replay := 0; replay < 2; replay++ {
		resumed, err := session.Run(ctx, fixture.suspension)
		if err != nil {
			t.Fatal(err)
		}
		if resumed.Suspended || !bytes.Equal(resumed.Message, fixture.complete) {
			t.Fatalf("resume %d = suspended %v, %x", replay, resumed.Suspended, resumed.Message)
		}
		receipt, err := LoadTargetStepV1ExecutionReceipt(ctx, fixture.store, resumed.Receipt)
		if err != nil {
			t.Fatal(err)
		}
		if receipt.KernelInvocations != 1 || receipt.ApplicationInvocations != 0 || receipt.DisposedInstances != 1 {
			t.Fatalf("resume receipt = %#v", receipt)
		}
	}
	if got := fixture.store.putCount(fixture.actionCID); got != 1 {
		t.Fatalf("restart or replay repeated accepted outside action: %d puts", got)
	}

	// A different handler pCID makes the same kernel select provider A's exact
	// application module. The native host sees only a generic module CID and the
	// target-step ABI; it does not choose between providers.
	providerA, err := session.Run(ctx, fixture.providerAStart)
	if err != nil {
		t.Fatal(err)
	}
	if providerA.Suspended || !bytes.Equal(providerA.Message, fixture.providerAResult) {
		t.Fatalf("provider A selection = suspended %v, %x", providerA.Suspended, providerA.Message)
	}
	providerAReceipt, err := LoadTargetStepV1ExecutionReceipt(ctx, fixture.store, providerA.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if !providerAReceipt.ApplicationModule.Equals(fixture.providerA.Module) ||
		providerAReceipt.KernelInvocations != 2 || providerAReceipt.ApplicationInvocations != 1 ||
		providerAReceipt.DisposedInstances != 3 {
		t.Fatalf("provider A execution receipt = %#v", providerAReceipt)
	}
	if got := fixture.store.putCount(fixture.actionCID); got != 1 {
		t.Fatalf("provider A selection performed provider B outside action: %d puts", got)
	}

	denied, err := session.Run(ctx, fixture.denied)
	if err != nil {
		t.Fatal(err)
	}
	deniedEnvelope, err := gridwire.ParseEnvelope(denied.Message)
	if err != nil || deniedEnvelope.Protocol.Equals(fixture.suspensionPolicy) {
		t.Fatalf("capability denial did not return a terminal Grid message: %v", err)
	}
	if got := fixture.store.putCount(fixture.actionCID); got != 1 {
		t.Fatalf("capability denial performed outside action: %d puts", got)
	}

	applicationSession := session
	applicationSession.KernelArtifact = fixture.application.Artifact
	if _, err := applicationSession.Run(ctx, fixture.start); err == nil || !strings.Contains(err.Error(), "not a kernel") {
		t.Fatalf("application accepted as kernel: %v", err)
	}
	writeTargetStepV1Evidence(t, fixture, firstReceipt)
}

func TestTargetStepV1FailureBoundaries(t *testing.T) {
	fixture := buildTargetStepV1Fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	host, err := NewGridPrimitiveV3Host(ctx, fixture.store, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := host.Close(context.Background()); err != nil {
			t.Errorf("close primitive host: %v", err)
		}
	}()

	t.Run("malformed messages", func(t *testing.T) {
		session := TargetStepV1Session{
			Store: fixture.store, Host: host, KernelArtifact: fixture.kernel.Artifact,
			SuspensionProtocol: fixture.suspensionPolicy, Limits: fixture.limits,
			MaxKernelInvocations: 8,
		}
		for _, malformed := range [][]byte{{0x80}, append(bytes.Clone(fixture.start), 0x00)} {
			if _, err := session.Run(ctx, malformed); err == nil {
				t.Fatalf("malformed kernel message %x was accepted", malformed)
			}
			if _, err := host.Execute(ctx, malformed); err == nil {
				t.Fatalf("malformed primitive message %x was accepted", malformed)
			}
		}
	})

	t.Run("missing module", func(t *testing.T) {
		missing, err := gridwire.RawCID([]byte("missing target-step-v1 module"))
		if err != nil {
			t.Fatal(err)
		}
		response := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMValidate, [][]byte{
			[]byte(missing.String()), []byte(fixture.protocols.ABI.String()),
		}, fixture.limits)
		if response.OK || response.Code != "missing-or-corrupt-block" {
			t.Fatalf("missing-module response = %#v", response)
		}
	})

	t.Run("ABI mismatch", func(t *testing.T) {
		wrongABI, err := gridwire.RawCID([]byte("wrong ABI"))
		if err != nil {
			t.Fatal(err)
		}
		response := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMValidate, [][]byte{
			[]byte(fixture.application.Module.String()), []byte(wrongABI.String()),
		}, fixture.limits)
		if response.OK || response.Code != "abi-mismatch" {
			t.Fatalf("ABI-mismatch response = %#v", response)
		}
	})

	t.Run("instruction and data limits", func(t *testing.T) {
		limits := fixture.limits
		limits.MaxInstructions = 1
		response := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMCall, [][]byte{
			[]byte(fixture.application.Module.String()), []byte(fixture.protocols.ABI.String()), fixture.start,
		}, limits)
		if response.OK || response.Code != "instruction-limit" {
			t.Fatalf("instruction-limit response = %#v", response)
		}
		limits = fixture.limits
		limits.MaxOutputBytes = 8
		request := GridPrimitiveV3Request{Operation: GridPrimitiveV3ConfigRead, Limits: limits}
		encoded, _, err := EncodeGridPrimitiveV3Request(request)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := host.Execute(ctx, encoded); err == nil || !strings.Contains(err.Error(), "cannot contain") {
			t.Fatalf("unrepresentable output limit error = %v", err)
		}
		limits = fixture.limits
		limits.MaxInputBytes = 1
		if _, _, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
			Operation: GridPrimitiveV3ConfigRead, Limits: limits,
		}); err == nil {
			t.Fatal("input limit smaller than its request was accepted")
		}
	})

	t.Run("stale handle", func(t *testing.T) {
		instantiate := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMInstantiate, [][]byte{
			[]byte(fixture.application.Module.String()), []byte(fixture.protocols.ABI.String()),
		}, fixture.limits)
		if !instantiate.OK || len(instantiate.Values) != 1 {
			t.Fatalf("instantiate response = %#v", instantiate)
		}
		dispose := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMDispose, instantiate.Values, fixture.limits)
		if !dispose.OK {
			t.Fatalf("dispose response = %#v", dispose)
		}
		invoke := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMInvoke, [][]byte{
			instantiate.Values[0], fixture.start,
		}, fixture.limits)
		if invoke.OK || invoke.Code != "stale-handle" {
			t.Fatalf("stale-handle response = %#v", invoke)
		}
	})

	t.Run("stream cancellation", func(t *testing.T) {
		limits := fixture.limits
		limits.Timeout = 20 * time.Millisecond
		response := executeTargetStepV1Primitive(t, host, GridPrimitiveV3StreamListen, [][]byte{
			[]byte("127.0.0.1:0"), encodePrimitiveUint64(5000),
		}, limits)
		if response.OK || response.Code != "time-limit" {
			t.Fatalf("stream time-limit response = %#v", response)
		}
	})

	t.Run("forbidden import and memory", func(t *testing.T) {
		forbidden := assembleTargetStepV1TestWAT(t, fixture.assembler,
			targetStepV1FailureWATModule(`(import "ambient" "filesystem" (func $filesystem))`, "4 4", "(i32.const 1)"))
		forbiddenCID := putTargetStepV1TestModule(t, ctx, fixture.store, forbidden)
		response := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMValidate, [][]byte{
			[]byte(forbiddenCID.String()), []byte(fixture.protocols.ABI.String()),
		}, fixture.limits)
		if response.OK || response.Code != "forbidden-import" {
			t.Fatalf("forbidden-import response = %#v", response)
		}

		tooMuchMemory := assembleTargetStepV1TestWAT(t, fixture.assembler, targetStepV1FailureWAT("5 5", "(i32.const 1)"))
		memoryCID := putTargetStepV1TestModule(t, ctx, fixture.store, tooMuchMemory)
		response = executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMValidate, [][]byte{
			[]byte(memoryCID.String()), []byte(fixture.protocols.ABI.String()),
		}, fixture.limits)
		if response.OK || response.Code != "invalid-module" {
			t.Fatalf("memory-limit response = %#v", response)
		}
	})

	t.Run("trap and time cancellation", func(t *testing.T) {
		trap := assembleTargetStepV1TestWAT(t, fixture.assembler, targetStepV1FailureWAT("4 4", "unreachable"))
		trapCID := putTargetStepV1TestModule(t, ctx, fixture.store, trap)
		response := executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMCall, [][]byte{
			[]byte(trapCID.String()), []byte(fixture.protocols.ABI.String()), fixture.start,
		}, fixture.limits)
		if response.OK || response.Code != "module-trap" {
			t.Fatalf("trap response = %#v", response)
		}
		if stats := host.Stats(); stats.ActiveInstances != 0 {
			t.Fatalf("trap retained %d active instances", stats.ActiveInstances)
		}

		// A trap in the selected kernel follows the same explicit failure path;
		// changing the artifact kind must not grant it special host authority.
		kernelArtifact, err := LoadTargetStepV1ModuleArtifact(ctx, fixture.store, fixture.kernel.Artifact)
		if err != nil {
			t.Fatal(err)
		}
		kernelArtifact.CID = cid.Undef
		kernelArtifact.Module = trapCID
		trappingKernel, err := putTargetStepV1ModuleArtifact(ctx, fixture.store, fixture.protocols, kernelArtifact)
		if err != nil {
			t.Fatal(err)
		}
		trappingSession := TargetStepV1Session{
			Store: fixture.store, Host: host, KernelArtifact: trappingKernel.CID,
			SuspensionProtocol: fixture.suspensionPolicy, Limits: fixture.limits,
			MaxKernelInvocations: 8,
		}
		if _, err := trappingSession.Run(ctx, fixture.start); err == nil || !strings.Contains(err.Error(), "module-trap") {
			t.Fatalf("trapping kernel error = %v", err)
		}

		// Keep the infinite loop inside an i32-valued block so the fixture is a
		// valid module even though control can never reach the fallback value.
		loopBody := "(block (result i32) (loop $forever (br $forever)) (i32.const 0))"
		loop := assembleTargetStepV1TestWAT(t, fixture.assembler, targetStepV1FailureWAT("4 4", loopBody))
		loopCID := putTargetStepV1TestModule(t, ctx, fixture.store, loop)
		limits := fixture.limits
		limits.Timeout = 20 * time.Millisecond
		response = executeTargetStepV1Primitive(t, host, GridPrimitiveV3WASMCall, [][]byte{
			[]byte(loopCID.String()), []byte(fixture.protocols.ABI.String()), fixture.start,
		}, limits)
		if response.OK || response.Code != "time-limit" {
			t.Fatalf("time-limit response = %#v", response)
		}
		if stats := host.Stats(); stats.ActiveInstances != 0 {
			t.Fatalf("time limit retained %d active instances", stats.ActiveInstances)
		}

		canceledContext, cancel := context.WithCancel(ctx)
		cancel()
		request, _, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
			Operation: GridPrimitiveV3WASMCall,
			Arguments: [][]byte{
				[]byte(fixture.application.Module.String()), []byte(fixture.protocols.ABI.String()), fixture.start,
			},
			Limits: fixture.limits,
		})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := host.Execute(canceledContext, request)
		if err != nil {
			t.Fatal(err)
		}
		canceled, err := DecodeGridPrimitiveV3Response(encoded)
		if err != nil || canceled.OK || canceled.Code != "canceled" {
			t.Fatalf("canceled response = %#v, %v", canceled, err)
		}
	})

	t.Run("corrupt block and primitive failure", func(t *testing.T) {
		corruptHost, err := NewGridPrimitiveV3Host(ctx, targetStepV1CorruptStore{
			Store: fixture.store, corrupt: fixture.application.Module,
		}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		response := executeTargetStepV1Primitive(t, corruptHost, GridPrimitiveV3WASMValidate, [][]byte{
			[]byte(fixture.application.Module.String()), []byte(fixture.protocols.ABI.String()),
		}, fixture.limits)
		if response.OK || response.Code != "missing-or-corrupt-block" {
			t.Fatalf("corrupt-block response = %#v", response)
		}
		if err := corruptHost.Close(ctx); err != nil {
			t.Fatal(err)
		}

		failureData := []byte("failure")
		failureCID, err := gridwire.RawCID(failureData)
		if err != nil {
			t.Fatal(err)
		}
		failingHost, err := NewGridPrimitiveV3Host(ctx, targetStepV1FailingPutStore{
			Store: fixture.store, fail: failureCID,
		}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		response = executeTargetStepV1Primitive(t, failingHost, GridPrimitiveV3BlockPut, [][]byte{failureData}, fixture.limits)
		if response.OK || response.Code != "primitive-failure" {
			t.Fatalf("primitive-failure response = %#v", response)
		}
		if err := failingHost.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
}

func buildTargetStepV1Fixture(t testing.TB) targetStepV1Fixture {
	t.Helper()
	image := os.Getenv("GRID_WAT_ASSEMBLER_IMAGE")
	if image == "" {
		t.Skip("set GRID_WAT_ASSEMBLER_IMAGE to run target-step-v1 WebAssembly conformance")
	}
	root := os.Getenv("GRID_AUTONOMOUS_FIXTURE_DIR")
	if root == "" {
		root = t.TempDir()
	} else if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	directoryStore, err := OpenDirectoryStore(filepath.Join(root, "store"))
	if err != nil {
		t.Fatal(err)
	}
	store := &targetStepV1RecordingStore{Store: directoryStore, puts: make(map[string]uint64)}
	ctx := context.Background()
	protocols, err := BootstrapTargetStepV1Protocols(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	assembler := DockerWATAssembler{Image: image}
	appSource, err := putTargetStepV1Raw(ctx, store, orderWorkflowSource)
	if err != nil {
		t.Fatal(err)
	}
	providerAStartProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/select-provider-a/v1")
	startProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/select-provider-b/v1")
	providerARequestProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/provider-a-request/v1")
	appRequestProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/provider-b-request/v1")
	appResultProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/app-result/v1")
	suspensionProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/suspension/v1")
	completeProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/complete/v1")
	deniedProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/capability-denied/v1")
	deniedRequestProtocol := putTargetStepV1TestProtocol(t, ctx, store, "grid-native-wasm/denied-request/v1")
	providerAStart := targetStepV1TestMessage(t, providerAStartProtocol, "order-42")
	start := targetStepV1TestMessage(t, startProtocol, "order-42")
	denied := targetStepV1TestMessage(t, deniedRequestProtocol, "missing shipping promise")
	providerARequest := targetStepV1TestMessage(t, providerARequestProtocol, "quote order-42")
	appRequest := targetStepV1TestMessage(t, appRequestProtocol, "quote order-42")
	providerAAppResult := targetStepV1TestMessage(t, appResultProtocol, "carrier-a")
	appResult := targetStepV1TestMessage(t, appResultProtocol, "carrier-b")
	suspension := targetStepV1TestMessage(t, suspensionProtocol, "continuation-root")
	complete := targetStepV1TestMessage(t, completeProtocol, "order-complete")
	providerAResult := targetStepV1TestMessage(t, completeProtocol, "carrier-a-selected")
	denial := targetStepV1TestMessage(t, deniedProtocol, "capability-denied")
	providerA, err := BuildTargetStepV1Module(ctx, store, TargetStepV1BuildRequest{
		Kind: TargetStepV1Application, Source: appSource,
		Mappings: []TargetStepV1Mapping{{
			Request: providerARequest, Response: providerAAppResult, Source: appSource,
			Symbol: "carrier-a-quote", Line: 252,
		}},
	}, assembler)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargetStepV1BuildReceipt(ctx, store, providerA.Receipt); err != nil {
		t.Fatal(err)
	}
	application, err := BuildTargetStepV1Module(ctx, store, TargetStepV1BuildRequest{
		Kind: TargetStepV1Application, Source: appSource,
		Mappings: []TargetStepV1Mapping{{
			Request: appRequest, Response: appResult, Source: appSource,
			Symbol: "buyer-select-carrier", Line: 274,
		}},
	}, assembler)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargetStepV1BuildReceipt(ctx, store, application.Receipt); err != nil {
		t.Fatal(err)
	}
	limits := targetStepV1TestLimits()
	providerACall, providerACallCID, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
		Operation: GridPrimitiveV3WASMCall,
		Arguments: [][]byte{
			[]byte(providerA.Module.String()), []byte(protocols.ABI.String()), providerARequest,
		},
		Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	providerACallResponse, err := EncodeGridPrimitiveV3Response(GridPrimitiveV3Response{
		Request: providerACallCID, OK: true, Values: [][]byte{providerAAppResult},
	})
	if err != nil {
		t.Fatal(err)
	}
	appCall, appCallCID, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
		Operation: GridPrimitiveV3WASMCall,
		Arguments: [][]byte{
			[]byte(application.Module.String()), []byte(protocols.ABI.String()), appRequest,
		},
		Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	appCallResponse, err := EncodeGridPrimitiveV3Response(GridPrimitiveV3Response{
		Request: appCallCID, OK: true, Values: [][]byte{appResult},
	})
	if err != nil {
		t.Fatal(err)
	}
	action := []byte("accepted carrier-b shipping promise for order-42")
	actionCID, err := gridwire.RawCID(action)
	if err != nil {
		t.Fatal(err)
	}
	blockPut, blockPutCID, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
		Operation: GridPrimitiveV3BlockPut, Arguments: [][]byte{action}, Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	blockPutResponse, err := EncodeGridPrimitiveV3Response(GridPrimitiveV3Response{
		Request: blockPutCID, OK: true, Values: [][]byte{[]byte(actionCID.String())},
	})
	if err != nil {
		t.Fatal(err)
	}
	kernelSourceBytes, err := libgridSourceFS.ReadFile("libgrid/kernel-wasm-v1.gridasm")
	if err != nil {
		t.Fatal(err)
	}
	kernelSource, err := PutGridModuleSource(ctx, store, kernelSourceBytes)
	if err != nil {
		t.Fatal(err)
	}
	kernel, err := BuildTargetStepV1Module(ctx, store, TargetStepV1BuildRequest{
		Kind: TargetStepV1Kernel, Source: kernelSource.Source,
		Mappings: []TargetStepV1Mapping{
			{Request: providerAStart, Response: providerACall, Source: kernelSource.Source, Symbol: "dispatch", Line: 7},
			{Request: providerACallResponse, Response: providerAResult, Source: kernelSource.Source, Symbol: "accept", Line: 14},
			{Request: start, Response: appCall, Source: kernelSource.Source, Symbol: "dispatch", Line: 7},
			{Request: appCallResponse, Response: blockPut, Source: kernelSource.Source, Symbol: "accept", Line: 14},
			{Request: blockPutResponse, Response: suspension, Source: kernelSource.Source, Symbol: "suspend", Line: 20},
			{Request: suspension, Response: complete, Source: kernelSource.Source, Symbol: "resume", Line: 25},
			{Request: denied, Response: denial, Source: kernelSource.Source, Symbol: "accept", Line: 15},
		},
	}, assembler)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargetStepV1BuildReceipt(ctx, store, kernel.Receipt); err != nil {
		t.Fatal(err)
	}
	return targetStepV1Fixture{
		root: root, store: store, assembler: assembler, protocols: protocols,
		providerA: providerA, application: application, kernel: kernel,
		providerAStart: providerAStart, providerAResult: providerAResult,
		applicationRequest: appRequest, applicationResult: appResult, start: start, denied: denied,
		suspension: suspension, complete: complete, action: action, actionCID: actionCID,
		suspensionPolicy: suspensionProtocol, limits: limits,
	}
}

func executeTargetStepV1Primitive(
	t *testing.T,
	host *GridPrimitiveV3Host,
	operation GridPrimitiveV3Operation,
	arguments [][]byte,
	limits TargetStepV1Limits,
) GridPrimitiveV3Response {
	t.Helper()
	request, _, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
		Operation: operation, Arguments: arguments, Limits: limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := host.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	response, err := DecodeGridPrimitiveV3Response(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func targetStepV1TestLimits() TargetStepV1Limits {
	return TargetStepV1Limits{
		MaxInputBytes: uint64(targetStepV1WireCapacity), MaxOutputBytes: uint64(targetStepV1WireCapacity),
		MaxInstructions: 10_000_000, Timeout: 2 * time.Second,
	}
}

func targetStepV1TestMessage(t testing.TB, protocol cid.Cid, text string) []byte {
	t.Helper()
	slot, err := gridwire.Encode(text)
	if err != nil {
		t.Fatal(err)
	}
	message, err := gridwire.BuildEnvelope(protocol, slot)
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func putTargetStepV1TestProtocol(t testing.TB, ctx context.Context, store Store, text string) cid.Cid {
	t.Helper()
	block := []byte(text + "\n")
	blockCID, err := gridwire.RawCID(block)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, blockCID, block); err != nil {
		t.Fatal(err)
	}
	return blockCID
}

func assembleTargetStepV1TestWAT(t testing.TB, assembler WATAssembler, source string) []byte {
	t.Helper()
	module, err := assembler.Assemble(context.Background(), []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return module
}

func putTargetStepV1TestModule(t testing.TB, ctx context.Context, store Store, module []byte) cid.Cid {
	t.Helper()
	moduleCID, err := putTargetStepV1Raw(ctx, store, module)
	if err != nil {
		t.Fatal(err)
	}
	return moduleCID
}

func targetStepV1FailureWAT(memory, run string) string {
	return targetStepV1FailureWATModule("", memory, run)
}

// targetStepV1FailureWATModule retains the complete core and optional
// Canonical ABI export surface while varying one failure under test. The
// component functions are inert because these vectors exercise core calls.
func targetStepV1FailureWATModule(imports, memory, run string) string {
	return fmt.Sprintf(`(module
  %s
  (memory (export "memory") %s)
  (func (export "grid_request_pointer") (result i32) (i32.const 0))
  (func (export "grid_response_pointer") (result i32) (i32.const 65536))
  (func (export "grid_wire_capacity") (result i32) (i32.const 65536))
  (func (export "grid_instruction_cost") (result i64) (i64.const 1))
  (func (export "grid_run_request") (param i32) (result i32) %s)
  (func (export "promisegrid:grid-message/target-step-v1@1.0.0#run") (param i32 i32) (result i32) (i32.const 262132))
  (func (export "cabi_post_promisegrid:grid-message/target-step-v1@1.0.0#run") (param i32))
  (func (export "cabi_realloc") (param i32 i32 i32 i32) (result i32) (i32.const 65536))
  (func (export "_initialize")))`, imports, memory, run)
}

func writeTargetStepV1Evidence(t *testing.T, fixture targetStepV1Fixture, receipt TargetStepV1ExecutionReceipt) {
	t.Helper()
	requestCID, err := gridwire.GridCID(fixture.applicationRequest)
	if err != nil {
		t.Fatal(err)
	}
	resultCID, err := gridwire.GridCID(fixture.applicationResult)
	if err != nil {
		t.Fatal(err)
	}
	record := struct {
		Format              string `json:"format"`
		ProviderAArtifact   string `json:"provider_a_artifact"`
		ProviderAModule     string `json:"provider_a_module"`
		ApplicationArtifact string `json:"application_artifact"`
		KernelArtifact      string `json:"kernel_artifact"`
		ApplicationModule   string `json:"application_module"`
		KernelModule        string `json:"kernel_module"`
		ABI                 string `json:"abi"`
		Primitive           string `json:"primitive"`
		ExecutionReceipt    string `json:"execution_receipt"`
		ApplicationRequest  string `json:"application_request"`
		ApplicationResult   string `json:"application_result"`
		Store               string `json:"store"`
	}{
		Format: "grid-native-wasm-evidence/v1", ProviderAArtifact: fixture.providerA.Artifact.String(),
		ProviderAModule: fixture.providerA.Module.String(), ApplicationArtifact: fixture.application.Artifact.String(),
		KernelArtifact: fixture.kernel.Artifact.String(), ApplicationModule: fixture.application.Module.String(),
		KernelModule: fixture.kernel.Module.String(), ABI: fixture.protocols.ABI.String(),
		Primitive: fixture.protocols.Primitive.String(), ExecutionReceipt: receipt.CID.String(),
		ApplicationRequest: requestCID.String(), ApplicationResult: resultCID.String(),
		Store: filepath.Join(fixture.root, "store"),
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join(fixture.root, "grid-native-wasm.json")
	if existing, err := os.ReadFile(path); err == nil {
		if !bytes.Equal(existing, data) {
			t.Fatalf("refusing to overwrite different retained evidence %s", path)
		}
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		closeErr := file.Close()
		t.Fatal(errors.Join(err, closeErr))
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func newTargetStepV1MemoryStore() Store {
	return &targetStepV1MapStore{blocks: make(map[string][]byte)}
}

type targetStepV1MapStore struct {
	mutex  sync.Mutex
	blocks map[string][]byte
}

func (store *targetStepV1MapStore) Get(_ context.Context, blockCID cid.Cid) ([]byte, error) {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	data, found := store.blocks[blockCID.KeyString()]
	if !found {
		return nil, os.ErrNotExist
	}
	return bytes.Clone(data), nil
}

func (store *targetStepV1MapStore) Put(_ context.Context, blockCID cid.Cid, data []byte) error {
	recomputed, err := blockCID.Prefix().Sum(data)
	if err != nil || !recomputed.Equals(blockCID) {
		return fmt.Errorf("block bytes do not match CID")
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if existing, found := store.blocks[blockCID.KeyString()]; found && !bytes.Equal(existing, data) {
		return fmt.Errorf("CID names different bytes")
	}
	store.blocks[blockCID.KeyString()] = bytes.Clone(data)
	return nil
}
