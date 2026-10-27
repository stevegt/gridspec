package gridmachine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/promisegrid/gridspec/cas"
	"github.com/promisegrid/gridspec/gridwire"
)

const isaVectorPath = "testdata/conformance-v2.json"

type isaVectorManifest struct {
	Version             string            `json:"version"`
	Protocols           map[string]string `json:"protocols"`
	ISA                 string            `json:"isa"`
	Program             string            `json:"program"`
	Head                string            `json:"head"`
	Entry               string            `json:"entry"`
	Control             string            `json:"control"`
	Source              string            `json:"source"`
	SourceCID           string            `json:"source_cid"`
	ProgramClosureCount int               `json:"program_closure_count"`
	ProgramClosureHash  string            `json:"program_closure_sha256"`
	DefaultLimits       isaLimitVector    `json:"default_limits"`
	Facts               map[string]int    `json:"facts"`
	Actions             []string          `json:"actions"`
	ReplyStatuses       []string          `json:"reply_statuses"`
	NegativeCodes       map[string]string `json:"negative_codes"`
}

type isaLimitVector struct {
	CID              string `json:"cid"`
	MaxOpcodeFuel    uint64 `json:"max_opcode_fuel"`
	MaxOpcodeSteps   uint64 `json:"max_opcode_steps"`
	MaxSegmentSteps  uint64 `json:"max_segment_steps"`
	MaxInputBytes    uint64 `json:"max_input_bytes"`
	MaxStateBytes    uint64 `json:"max_state_bytes"`
	MaxReturnedBytes uint64 `json:"max_returned_bytes"`
}

func TestISAConformanceVectorGolden(t *testing.T) {
	manifest := buildISAConformanceVector(t)
	got, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("GRID_MACHINE_WRITE_VECTOR_V2") != "" {
		if err := os.WriteFile("/tmp/grid-machine-conformance-v2.json", got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(isaVectorPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the deterministic v2 vector; regenerate deliberately with GRID_MACHINE_WRITE_VECTOR_V2=1", isaVectorPath)
	}
}

func buildISAConformanceVector(t *testing.T) isaVectorManifest {
	t.Helper()
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("testdata/order-fulfillment-v2.gridasm")
	if err != nil {
		t.Fatal(err)
	}
	sourceCID, err := gridwire.RawCID(source)
	if err != nil {
		t.Fatal(err)
	}
	closure, err := ISAProgramClosureCIDs(ctx, store, workflow.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	var size [8]byte
	for _, blockCID := range closure {
		data, err := store.Get(ctx, blockCID)
		if err != nil {
			t.Fatal(err)
		}
		binary.BigEndian.PutUint64(size[:], uint64(len(blockCID.Bytes())))
		hash.Write(size[:])
		hash.Write(blockCID.Bytes())
		binary.BigEndian.PutUint64(size[:], uint64(len(data)))
		hash.Write(size[:])
		hash.Write(data)
	}
	limits, err := PutExecutionLimits(ctx, store, DefaultISALimits())
	if err != nil {
		t.Fatal(err)
	}
	protocols := workflow.Builtins.Protocols
	defaultLimits := limits.ISALimits
	return isaVectorManifest{
		Version: "grid-machine-conformance/v2",
		Protocols: map[string]string{
			"capability": protocols.Capability.String(), "control": protocols.Control.String(),
			"continuation": protocols.Continuation.String(), "document": protocols.Document.String(),
			"handoff": protocols.Handoff.String(), "instruction": protocols.Instruction.String(),
			"limits": protocols.Limits.String(), "opcode": protocols.Opcode.String(),
			"program": protocols.Program.String(), "role": protocols.Role.String(),
			"run": protocols.Run.String(), "side_effect": protocols.SideEffect.String(),
			"signature": protocols.Signature.String(), "transition": protocols.Transition.String(),
		},
		ISA: workflow.Builtins.ISA.String(), Program: workflow.Image.Descriptor.String(),
		Head: workflow.Image.Head.String(), Entry: workflow.Image.Entry.String(), Control: workflow.Image.Control.String(),
		Source: "order-fulfillment-v2.gridasm", SourceCID: sourceCID.String(),
		ProgramClosureCount: len(closure), ProgramClosureHash: hex.EncodeToString(hash.Sum(nil)),
		DefaultLimits: isaLimitVector{
			CID: limits.CID.String(), MaxOpcodeFuel: defaultLimits.MaxOpcodeFuel,
			MaxOpcodeSteps: defaultLimits.MaxOpcodeSteps, MaxSegmentSteps: defaultLimits.MaxSegmentSteps,
			MaxInputBytes: defaultLimits.MaxInputBytes, MaxStateBytes: defaultLimits.MaxStateBytes,
			MaxReturnedBytes: defaultLimits.MaxOutputBytes,
		},
		Facts: map[string]int{
			"instructions": len(workflow.Image.Instructions), "roles": len(workflow.Roles),
			"side_effect_protocols": len(workflow.SideEffects),
		},
		Actions:       []string{"continue", "request", "handoff", "halt"},
		ReplyStatuses: []string{"success", "refused", "failed", "unknown"},
		NegativeCodes: map[string]string{
			"bad_capability_scope":  string(ErrorInvalidObservation),
			"duplicate_declaration": string(ErrorInvalidProgram),
			"inexact_car":           "exact-closure-mismatch",
			"local_limit_exhausted": string(ErrorInvalidBudget),
			"missing_block":         string(ErrorMissingBlock),
			"mixed_isa":             string(ErrorUnsupportedProfile),
			"replayed_message":      string(ErrorInvalidObservation),
			"unsigned_request":      string(ErrorInvalidObservation),
			"wrong_role":            string(ErrorInvalidProgram),
		},
	}
}
