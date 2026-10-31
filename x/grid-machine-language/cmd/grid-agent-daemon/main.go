package main

import (
	"context"
	"crypto/ed25519"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/ipfs/go-cid"

	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "grid-agent-daemon:", err)
		os.Exit(1)
	}
}

func run() error {
	var storePath, keyPath, programText, runText, roleText, listenAddress, readyPath string
	var crashAfterAccept bool
	flag.StringVar(&storePath, "store", "", "agent store directory")
	flag.StringVar(&keyPath, "key", "", "raw Ed25519 private-key file")
	flag.StringVar(&programText, "program", "", "ISA program descriptor CID")
	flag.StringVar(&runText, "run", "", "run-context CID")
	flag.StringVar(&roleText, "role", "", "role CID")
	flag.StringVar(&listenAddress, "listen", "127.0.0.1:0", "TCP listen address")
	flag.StringVar(&readyPath, "ready-file", "", "optional file receiving the bound address")
	flag.BoolVar(&crashAfterAccept, "test-crash-after-accept", false, "exit after the first accepted transition (test only)")
	flag.Parse()

	store, err := gridmachine.OpenDirectoryStore(storePath)
	if err != nil {
		return err
	}
	private, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	if len(private) != ed25519.PrivateKeySize {
		return fmt.Errorf("key file must contain exactly %d bytes", ed25519.PrivateKeySize)
	}
	program, err := requiredCID(programText, "program")
	if err != nil {
		return err
	}
	runCID, err := requiredCID(runText, "run")
	if err != nil {
		return err
	}
	role, err := requiredCID(roleText, "role")
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", listenAddress)
	if err != nil {
		return err
	}
	defer listener.Close()
	if readyPath != "" {
		if err := os.WriteFile(readyPath, []byte(listener.Addr().String()+"\n"), 0o600); err != nil {
			return err
		}
	}
	fmt.Fprintln(os.Stdout, listener.Addr())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	daemon := &gridmachine.AgentDaemon{
		Runner:  gridmachine.AgentRunner{Store: store, PrivateKey: ed25519.PrivateKey(private)},
		Program: program, Run: runCID, Role: role,
	}
	if crashAfterAccept {
		daemon.AfterAccept = func(gridmachine.AgentRunResult) error {
			os.Exit(86)
			return nil
		}
	}
	return daemon.Serve(ctx, listener)
}

func requiredCID(text, name string) (cid.Cid, error) {
	if strings.TrimSpace(text) == "" {
		return cid.Undef, fmt.Errorf("%s CID is required", name)
	}
	value, err := cid.Parse(text)
	if err != nil {
		return cid.Undef, fmt.Errorf("invalid %s CID: %w", name, err)
	}
	return value, nil
}
