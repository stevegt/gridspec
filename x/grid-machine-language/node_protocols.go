package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

const (
	gridModuleProtocolPath    = "protocols/gridasm-module-v1.md"
	gridPrimitiveProtocolPath = "protocols/grid-primitive-v1.md"
	gridPeerProtocolPath      = "protocols/grid-peer-v1.md"
	gridNodeArtifactPath      = "protocols/grid-node-artifact-v1.md"
	gridNodeSourceMapPath     = "protocols/grid-node-source-map-v1.md"
	gridNodeBuildReceiptPath  = "protocols/grid-node-build-receipt-v1.md"
	gridNodeCompilerPath      = "protocols/grid-node-compiler-v1.md"
)

var nodeProtocolPaths = []string{
	gridModuleProtocolPath,
	gridPrimitiveProtocolPath,
	gridPeerProtocolPath,
	gridNodeArtifactPath,
	gridNodeSourceMapPath,
	gridNodeBuildReceiptPath,
	gridNodeCompilerPath,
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
	return protocols, nil
}

func nodeProtocolCIDSlice(value NodeProtocols) []cid.Cid {
	return []cid.Cid{
		value.Module, value.Primitive, value.Peer, value.Artifact,
		value.SourceMap, value.Receipt, value.Compiler,
	}
}
