package gridmachine

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

//go:embed testdata/node-conformance-v1.json
var nodeConformanceBytes []byte

//go:embed testdata/node-conformance-v2.json
var nodeConformanceV2Bytes []byte

const (
	gridModuleProtocolPath    = "protocols/gridasm-module-v1.md"
	gridPrimitiveProtocolPath = "protocols/grid-primitive-v1.md"
	gridPeerProtocolPath      = "protocols/grid-peer-v1.md"
	gridNodeArtifactPath      = "protocols/grid-node-artifact-v1.md"
	gridNodeSourceMapPath     = "protocols/grid-node-source-map-v1.md"
	gridNodeBuildReceiptPath  = "protocols/grid-node-build-receipt-v1.md"
	gridNodeCompilerPath      = "protocols/grid-node-compiler-v1.md"
	gridNodeMessagePath       = "protocols/grid-node-message-v1.md"
)

const (
	gridModuleV2ProtocolPath       = "protocols/gridasm-module-v2.md"
	gridPrimitiveV2ProtocolPath    = "protocols/grid-primitive-v2.md"
	gridNodePlanProtocolPath       = "protocols/grid-node-compilation-plan-v1.md"
	gridNodeBundleProtocolPath     = "protocols/grid-node-file-bundle-v1.md"
	gridNodeArtifactV2Path         = "protocols/grid-node-artifact-v2.md"
	gridNodeSourceMapV2Path        = "protocols/grid-node-source-map-v2.md"
	gridNodeBuildReceiptV2Path     = "protocols/grid-node-build-receipt-v2.md"
	gridNodeCompilerV2ProtocolPath = "protocols/grid-node-compiler-v2.md"
	gridNodeGoBackendV2Path        = "protocols/grid-node-backend-go-v2.md"
	gridNodeLinuxAMD64TargetPath   = "protocols/grid-node-target-linux-amd64-v1.md"
	gridNodeWASIP1TargetPath       = "protocols/grid-node-target-wasip1-v1.md"
	gridNodeStreamRPCPath          = "protocols/grid-node-stream-rpc-v1.md"
)

var nodeProtocolPaths = []string{
	gridModuleProtocolPath,
	gridPrimitiveProtocolPath,
	gridPeerProtocolPath,
	gridNodeArtifactPath,
	gridNodeSourceMapPath,
	gridNodeBuildReceiptPath,
	gridNodeCompilerPath,
	gridNodeMessagePath,
}

// NodeProtocols identifies the source, wire, and derived-artifact families
// used by autonomous generated nodes. These are parallel to, not replacements
// for, the existing reducer-only target protocols.
type NodeProtocols struct {
	Module    cid.Cid
	Primitive cid.Cid
	Peer      cid.Cid
	Artifact  cid.Cid
	SourceMap cid.Cid
	Receipt   cid.Cid
	Compiler  cid.Cid
	Message   cid.Cid
}

// NodeV2Protocols identifies the immutable inputs and outputs of whole-node
// compilation. Version 2 is deliberately parallel to version 1 so published
// protocol CIDs and existing compatibility artifacts never change meaning.
type NodeV2Protocols struct {
	Module      cid.Cid
	Primitive   cid.Cid
	Plan        cid.Cid
	Bundle      cid.Cid
	Artifact    cid.Cid
	SourceMap   cid.Cid
	Receipt     cid.Cid
	Compiler    cid.Cid
	Conformance cid.Cid
	GoBackend   cid.Cid
	LinuxAMD64  cid.Cid
	WASIP1      cid.Cid
	StreamRPC   cid.Cid
}

// NodeConformanceCID identifies the exact autonomous-node checks claimed by
// a node build receipt.
func NodeConformanceCID() (cid.Cid, error) {
	return gridwire.RawCID(nodeConformanceBytes)
}

// NodeV2ProtocolCIDs derives whole-node protocol identities from their exact
// embedded documents and the exact version 2 conformance vector.
func NodeV2ProtocolCIDs() (NodeV2Protocols, error) {
	paths := []string{
		gridModuleV2ProtocolPath, gridPrimitiveV2ProtocolPath,
		gridNodePlanProtocolPath, gridNodeBundleProtocolPath,
		gridNodeArtifactV2Path, gridNodeSourceMapV2Path,
		gridNodeBuildReceiptV2Path, gridNodeCompilerV2ProtocolPath,
		gridNodeGoBackendV2Path, gridNodeLinuxAMD64TargetPath,
		gridNodeWASIP1TargetPath, gridNodeStreamRPCPath,
	}
	values := make([]cid.Cid, len(paths))
	for index, path := range paths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return NodeV2Protocols{}, err
		}
		values[index], err = gridwire.RawCID(data)
		if err != nil {
			return NodeV2Protocols{}, err
		}
	}
	conformance, err := gridwire.RawCID(nodeConformanceV2Bytes)
	if err != nil {
		return NodeV2Protocols{}, err
	}
	return NodeV2Protocols{
		Module: values[0], Primitive: values[1], Plan: values[2],
		Bundle: values[3], Artifact: values[4], SourceMap: values[5],
		Receipt: values[6], Compiler: values[7], Conformance: conformance,
		GoBackend: values[8], LinuxAMD64: values[9], WASIP1: values[10],
		StreamRPC: values[11],
	}, nil
}

// BootstrapNodeV2Protocols publishes the complete version 2 protocol set and
// conformance vector into the caller's CAS before any derived object refers to
// them.
func BootstrapNodeV2Protocols(ctx context.Context, store Store) (NodeV2Protocols, error) {
	if store == nil {
		return NodeV2Protocols{}, fmt.Errorf("store is required")
	}
	protocols, err := NodeV2ProtocolCIDs()
	if err != nil {
		return NodeV2Protocols{}, err
	}
	paths := []string{
		gridModuleV2ProtocolPath, gridPrimitiveV2ProtocolPath,
		gridNodePlanProtocolPath, gridNodeBundleProtocolPath,
		gridNodeArtifactV2Path, gridNodeSourceMapV2Path,
		gridNodeBuildReceiptV2Path, gridNodeCompilerV2ProtocolPath,
		gridNodeGoBackendV2Path, gridNodeLinuxAMD64TargetPath,
		gridNodeWASIP1TargetPath, gridNodeStreamRPCPath,
	}
	values := []cid.Cid{
		protocols.Module, protocols.Primitive, protocols.Plan,
		protocols.Bundle, protocols.Artifact, protocols.SourceMap,
		protocols.Receipt, protocols.Compiler,
		protocols.GoBackend, protocols.LinuxAMD64, protocols.WASIP1,
		protocols.StreamRPC,
	}
	for index, path := range paths {
		data, readErr := protocolFS.ReadFile(path)
		if readErr != nil {
			return NodeV2Protocols{}, readErr
		}
		if putErr := store.Put(ctx, values[index], data); putErr != nil {
			return NodeV2Protocols{}, fmt.Errorf("store %s: %w", path, putErr)
		}
	}
	if err := store.Put(ctx, protocols.Conformance, nodeConformanceV2Bytes); err != nil {
		return NodeV2Protocols{}, fmt.Errorf("store node v2 conformance vectors: %w", err)
	}
	return protocols, nil
}

// NodeProtocolCIDs derives exact identities from the embedded protocol texts.
func NodeProtocolCIDs() (NodeProtocols, error) {
	values := make([]cid.Cid, len(nodeProtocolPaths))
	for index, path := range nodeProtocolPaths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return NodeProtocols{}, err
		}
		values[index], err = gridwire.RawCID(data)
		if err != nil {
			return NodeProtocols{}, err
		}
	}
	return NodeProtocols{
		Module: values[0], Primitive: values[1], Peer: values[2],
		Artifact: values[3], SourceMap: values[4], Receipt: values[5],
		Compiler: values[6],
		Message:  values[7],
	}, nil
}

// BootstrapNodeProtocols stores the exact documents used by autonomous node
// builds and peer frames.
func BootstrapNodeProtocols(ctx context.Context, store Store) (NodeProtocols, error) {
	if store == nil {
		return NodeProtocols{}, fmt.Errorf("store is required")
	}
	protocols, err := NodeProtocolCIDs()
	if err != nil {
		return NodeProtocols{}, err
	}
	values := nodeProtocolCIDSlice(protocols)
	for index, path := range nodeProtocolPaths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return NodeProtocols{}, err
		}
		if err := store.Put(ctx, values[index], data); err != nil {
			return NodeProtocols{}, fmt.Errorf("store %s: %w", path, err)
		}
	}
	conformance, err := NodeConformanceCID()
	if err != nil {
		return NodeProtocols{}, err
	}
	if err := store.Put(ctx, conformance, nodeConformanceBytes); err != nil {
		return NodeProtocols{}, fmt.Errorf("store node conformance vectors: %w", err)
	}
	return protocols, nil
}

func nodeProtocolCIDSlice(value NodeProtocols) []cid.Cid {
	return []cid.Cid{
		value.Module, value.Primitive, value.Peer, value.Artifact,
		value.SourceMap, value.Receipt, value.Compiler,
		value.Message,
	}
}
