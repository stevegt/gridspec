package gridir

import (
	"context"
	"fmt"
	"sync"

	"github.com/ipfs/go-cid"

	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

type orderPassSpec struct {
	Order    OrderBuiltins
	Terminal TerminalBuiltins
}

var nativeOrderPasses sync.Map

// Bootstrap materializes the Grid IR protocols, current v1 machine profile,
// terminal arithmetic dialect, and the pure order-calculation demonstration.
func Bootstrap(ctx context.Context, store Store) (Builtins, error) {
	protocols, err := ensureProtocols(ctx, store)
	if err != nil {
		return Builtins{}, err
	}
	machine, err := gridmachine.BootstrapV1(ctx, store)
	if err != nil {
		return Builtins{}, err
	}
	i64Type, err := PutTypeDefinition(ctx, store, TypeDefinition{Profile: protocols.Profile, Name: "i64"})
	if err != nil {
		return Builtins{}, err
	}
	constant, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Profile: protocols.Profile, Name: "terminal.constant", Results: []cid.Cid{i64Type},
		Attributes: []AttributeDefinition{{Name: "value", Kind: gridmachine.ValueInt, Required: true}}, Effect: EffectPure,
	})
	if err != nil {
		return Builtins{}, err
	}
	multiply, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Profile: protocols.Profile, Name: "terminal.int-mul", Operands: []cid.Cid{i64Type, i64Type}, Results: []cid.Cid{i64Type}, Effect: EffectPure,
	})
	if err != nil {
		return Builtins{}, err
	}
	add, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Profile: protocols.Profile, Name: "terminal.int-add", Operands: []cid.Cid{i64Type, i64Type}, Results: []cid.Cid{i64Type}, Effect: EffectPure,
	})
	if err != nil {
		return Builtins{}, err
	}
	yield, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Profile: protocols.Profile, Name: "terminal.yield", Operands: []cid.Cid{i64Type}, Terminator: true, Effect: EffectControl,
	})
	if err != nil {
		return Builtins{}, err
	}
	terminalDialect, err := PutDialect(ctx, store, Dialect{
		Profile: protocols.Profile, Name: "terminal-v1", Types: []cid.Cid{i64Type},
		Operations: []cid.Cid{constant, multiply, add, yield},
	})
	if err != nil {
		return Builtins{}, err
	}
	terminal := TerminalBuiltins{Dialect: terminalDialect, I64: i64Type, Constant: constant, Multiply: multiply, Add: add, Yield: yield}

	amount, err := PutTypeDefinition(ctx, store, TypeDefinition{Profile: protocols.Profile, Name: "amount"})
	if err != nil {
		return Builtins{}, err
	}
	lineTotal, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Profile: protocols.Profile, Name: "order.line-total", Results: []cid.Cid{amount},
		Attributes: []AttributeDefinition{
			{Name: "quantity", Kind: gridmachine.ValueInt, Required: true},
			{Name: "unit-price", Kind: gridmachine.ValueInt, Required: true},
		}, Effect: EffectPure,
	})
	if err != nil {
		return Builtins{}, err
	}
	total, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Profile: protocols.Profile, Name: "order.total", Operands: []cid.Cid{amount, amount}, Results: []cid.Cid{amount}, Effect: EffectPure,
	})
	if err != nil {
		return Builtins{}, err
	}
	orderYield, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Profile: protocols.Profile, Name: "order.yield", Operands: []cid.Cid{amount}, Terminator: true, Effect: EffectControl,
	})
	if err != nil {
		return Builtins{}, err
	}
	orderDialect, err := PutDialect(ctx, store, Dialect{
		Profile: protocols.Profile, Name: "order-v0", Types: []cid.Cid{amount}, Operations: []cid.Cid{lineTotal, total, orderYield},
	})
	if err != nil {
		return Builtins{}, err
	}
	lineTotalPattern, err := PutRewritePattern(ctx, store, RewritePattern{
		Profile: protocols.Profile,
		Match:   lineTotal,
		Replacements: []RewriteOperation{
			{
				Definition: constant,
				Attributes: []RewriteAttribute{{Name: "value", Kind: RewriteAttributeSource, Source: "quantity"}},
			},
			{
				Definition: constant,
				Attributes: []RewriteAttribute{{Name: "value", Kind: RewriteAttributeSource, Source: "unit-price"}},
			},
			{
				Definition: multiply,
				Operands: []RewriteReference{
					{Kind: RewriteReplacementResult, Owner: 0},
					{Kind: RewriteReplacementResult, Owner: 1},
				},
			},
		},
		Exports: []RewriteReference{{Kind: RewriteReplacementResult, Owner: 2}},
	})
	if err != nil {
		return Builtins{}, err
	}
	totalPattern, err := PutRewritePattern(ctx, store, RewritePattern{
		Profile: protocols.Profile,
		Match:   total,
		Replacements: []RewriteOperation{{
			Definition: add,
			Operands: []RewriteReference{
				{Kind: RewriteSourceOperand, Owner: 0},
				{Kind: RewriteSourceOperand, Owner: 1},
			},
		}},
		Exports: []RewriteReference{{Kind: RewriteReplacementResult, Owner: 0}},
	})
	if err != nil {
		return Builtins{}, err
	}
	yieldPattern, err := PutRewritePattern(ctx, store, RewritePattern{
		Profile: protocols.Profile,
		Match:   orderYield,
		Replacements: []RewriteOperation{{
			Definition: yield,
			Operands:   []RewriteReference{{Kind: RewriteSourceOperand, Owner: 0}},
		}},
	})
	if err != nil {
		return Builtins{}, err
	}
	patterns := []cid.Cid{lineTotalPattern, totalPattern, yieldPattern}
	patterns, err = canonicalCIDs(patterns)
	if err != nil {
		return Builtins{}, err
	}
	rewriteSet, err := PutRewriteSet(ctx, store, RewriteSet{
		Profile: protocols.Profile, InputDialects: []cid.Cid{orderDialect},
		OutputDialect: terminalDialect, Patterns: patterns,
	})
	if err != nil {
		return Builtins{}, err
	}
	pass, err := PutPass(ctx, store, Pass{
		Profile: protocols.Profile, Name: "order-v0-to-terminal-v1", InputDialects: []cid.Cid{orderDialect},
		OutputDialect: terminalDialect, RewriteSet: rewriteSet,
	})
	if err != nil {
		return Builtins{}, err
	}
	constantOpcode, err := machineModule(machine, "constant")
	if err != nil {
		return Builtins{}, err
	}
	multiplyOpcode, err := machineModule(machine, "int-mul")
	if err != nil {
		return Builtins{}, err
	}
	addOpcode, err := machineModule(machine, "int-add")
	if err != nil {
		return Builtins{}, err
	}
	target, err := PutConversionTarget(ctx, store, ConversionTarget{
		Profile: protocols.Profile, TerminalDialect: terminalDialect, IllegalDialects: []cid.Cid{orderDialect},
		Bindings: []Binding{
			{Definition: constant, Kind: EmissionConstant, Opcode: constantOpcode},
			{Definition: multiply, Kind: EmissionBinary, Opcode: multiplyOpcode},
			{Definition: add, Kind: EmissionBinary, Opcode: addOpcode},
			{Definition: yield, Kind: EmissionYield},
		},
	})
	if err != nil {
		return Builtins{}, err
	}
	pipeline, err := PutPipeline(ctx, store, Pipeline{
		Profile: protocols.Profile, Passes: []cid.Cid{pass}, Target: target, MaxSteps: 1_000,
	})
	if err != nil {
		return Builtins{}, err
	}
	order := OrderBuiltins{
		Dialect: orderDialect, Amount: amount, LineTotal: lineTotal, Total: total, Yield: orderYield,
		Patterns: patterns, RewriteSet: rewriteSet, Pass: pass, Target: target, Pipeline: pipeline,
	}
	nativeOrderPasses.Store(pass.KeyString(), orderPassSpec{Order: order, Terminal: terminal})
	return Builtins{Protocols: protocols, Machine: machine, Terminal: terminal, Order: order}, nil
}

func machineModule(machine gridmachine.BuiltinsV1, name string) (cid.Cid, error) {
	value, ok := machine.Module(name)
	if !ok {
		return cid.Undef, fmt.Errorf("v1 machine module %q is absent", name)
	}
	return value, nil
}
