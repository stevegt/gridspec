package gridir

import (
	"context"
	"embed"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

//go:embed protocols/*.md
var protocolFS embed.FS

var protocolPaths = []string{
	"protocols/gridir-profile-v0.md",
	"protocols/module-v0.md",
	"protocols/type-definition-v0.md",
	"protocols/operation-definition-v0.md",
	"protocols/dialect-v0.md",
	"protocols/pass-v0.md",
	"protocols/pipeline-v0.md",
	"protocols/conversion-target-v0.md",
	"protocols/source-map-v0.md",
	"protocols/transformation-receipt-v0.md",
	"protocols/rewrite-pattern-v0.md",
	"protocols/rewrite-set-v0.md",
}

func ProtocolCIDs() (Protocols, error) {
	values, _, err := deriveProtocols()
	return values, err
}

func deriveProtocols() (Protocols, map[string][]byte, error) {
	documents := make(map[string][]byte, len(protocolPaths))
	values := make([]cid.Cid, len(protocolPaths))
	for index, path := range protocolPaths {
		data, err := protocolFS.ReadFile(path)
		if err != nil {
			return Protocols{}, nil, err
		}
		blockCID, err := gridwire.RawCID(data)
		if err != nil {
			return Protocols{}, nil, err
		}
		documents[path] = data
		values[index] = blockCID
	}
	return Protocols{
		Profile: values[0], Module: values[1], TypeDefinition: values[2],
		OperationDefinition: values[3], Dialect: values[4], Pass: values[5],
		Pipeline: values[6], Target: values[7], SourceMap: values[8], Receipt: values[9],
		RewritePattern: values[10], RewriteSet: values[11],
	}, documents, nil
}

func ensureProtocols(ctx context.Context, store Store) (Protocols, error) {
	if store == nil {
		return Protocols{}, fmt.Errorf("store is required")
	}
	protocols, documents, err := deriveProtocols()
	if err != nil {
		return Protocols{}, err
	}
	values := protocolCIDSlice(protocols)
	for index, path := range protocolPaths {
		if err := store.Put(ctx, values[index], documents[path]); err != nil {
			return Protocols{}, fmt.Errorf("store %s: %w", path, err)
		}
	}
	return protocols, nil
}

func protocolCIDSlice(value Protocols) []cid.Cid {
	return []cid.Cid{
		value.Profile, value.Module, value.TypeDefinition, value.OperationDefinition,
		value.Dialect, value.Pass, value.Pipeline, value.Target, value.SourceMap, value.Receipt,
		value.RewritePattern, value.RewriteSet,
	}
}
