package gridir

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/cas"
	"github.com/promisegrid/gridspec/internal/gridwire"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

func TestOrderIRLowersDeterministicallyAndExecutes(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	source := []byte("line 1: 2 * 15\nline 2: 3 * 4\nline 3: add\nline 4: yield\n")
	sourceCID := putRaw(t, ctx, store, source)
	compilerCID := putRaw(t, ctx, store, []byte("specdot gridir/v0 reference compiler"))
	nativeCompilerCID := putRaw(t, ctx, store, []byte("specdot gridir/v0 native order accelerator"))
	inputCID, err := PutModule(ctx, store, orderModule(builtins, sourceCID))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyModule(ctx, store, inputCID); err != nil {
		t.Fatal(err)
	}
	legality, err := Classify(ctx, store, inputCID, builtins.Order.Target, builtins.Order.LineTotal)
	if err != nil || legality != Illegal {
		t.Fatalf("input legality = %q, %v; want illegal", legality, err)
	}
	textView, err := RenderText(ctx, store, inputCID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(textView, []byte("order.line-total")) || !bytes.Contains(textView, []byte("order.total")) {
		t.Fatalf("text view omitted order operations:\n%s", textView)
	}
	dotView, err := RenderDOT(ctx, store, inputCID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(dotView, []byte("shape=diamond")) || !bytes.Contains(dotView, []byte("arg0")) {
		t.Fatalf("DOT view omitted terminator or data edge:\n%s", dotView)
	}

	request := LowerRequest{Input: inputCID, Pipeline: builtins.Order.Pipeline, Target: builtins.Order.Target, Compiler: compilerCID}
	before := store.CIDs()
	first, err := Lower(ctx, store, request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Lower(ctx, store, request)
	if err != nil {
		t.Fatal(err)
	}
	assertLoweringResultsEqual(t, first, second)
	nativeRequest := request
	nativeRequest.Engine = EngineNative
	nativeRequest.Compiler = nativeCompilerCID
	native, err := Lower(ctx, store, nativeRequest)
	if err != nil {
		t.Fatal(err)
	}
	assertExecutableLoweringsEqual(t, first, native)
	if native.Receipt.Equals(first.Receipt) {
		t.Fatal("distinct compiler artifacts produced the same provenance receipt")
	}
	if !sameCIDs(before, store.CIDs()) {
		t.Fatal("Lower mutated its base store")
	}
	for _, block := range first.Blocks {
		if _, err := store.Get(ctx, block.CID); err == nil {
			t.Fatalf("generated IR block %s was published before materialization", block.CID)
		}
	}
	if len(first.Blocks) != 3 || len(first.Assembly.Blocks) == 0 {
		t.Fatalf("unexpected detached result shape: %d IR blocks, %d machine blocks", len(first.Blocks), len(first.Assembly.Blocks))
	}
	if err := first.Materialize(ctx, store); err != nil {
		t.Fatal(err)
	}
	output, err := LoadModule(ctx, store, first.Output)
	if err != nil {
		t.Fatal(err)
	}
	if len(output.Dialects) != 1 || !output.Dialects[0].Equals(builtins.Terminal.Dialect) || len(output.Root.Blocks[0].Operations) != 8 {
		t.Fatalf("unexpected terminal module: %#v", output)
	}
	for _, operation := range output.Root.Blocks[0].Operations {
		legality, err := Classify(ctx, store, first.Output, builtins.Order.Target, operation.Definition)
		if err != nil || legality != Legal {
			t.Fatalf("terminal operation legality = %q, %v", legality, err)
		}
	}
	sourceMap, err := LoadSourceMap(ctx, store, first.SourceMap)
	if err != nil {
		t.Fatal(err)
	}
	if len(sourceMap.Operations) != 8 || len(sourceMap.Events) != len(first.Assembly.Image.Events) {
		t.Fatalf("unexpected source map shape: %#v", sourceMap)
	}
	if sourceMap.Operations[0].Input != 0 || sourceMap.Operations[1].Input != 0 || sourceMap.Operations[2].Input != 0 {
		t.Fatal("one-to-many line-total source mapping was not preserved")
	}
	receipt, err := LoadReceipt(ctx, store, first.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Compiler.Equals(compilerCID) || !receipt.Descriptor.Equals(first.Assembly.Image.Descriptor) {
		t.Fatalf("unexpected receipt: %#v", receipt)
	}
	run, err := gridmachine.Run(ctx, store, gridmachine.RunRequest{Descriptor: first.Assembly.Image.Descriptor, Fuel: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	if run.Outcome.Kind != gridmachine.OutcomeHalt || len(run.State.Stack) != 1 ||
		run.State.Stack[0].Kind != gridmachine.ValueInt || run.State.Stack[0].Int != 42 {
		t.Fatalf("unexpected execution: %#v %#v", run.Outcome, run.State)
	}
	assemblyText, err := gridmachine.Disassemble(ctx, store, first.Assembly.Image.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(assemblyText, []byte("#!gridasm/v1\n")) || !bytes.Contains(assemblyText, []byte(".label text(\"body\")")) {
		t.Fatalf("unexpected assembly:\n%s", assemblyText)
	}
	assertCIDString(t, "input module", inputCID, "bagtsaerahttf7d2da4thrqq7h5oj32qq6mcpcqmfqacbqnllknxzdu5wrdwq")
	assertCIDString(t, "output module", first.Output, "bagtsaerackpdtbqwvku6wwfwelyozozmwkskz7yusradmdyrztwfugoa5bba")
	assertCIDString(t, "source map", first.SourceMap, "bagtsaera5nutcbpmmi34ne4x7zblgdpt7ljkt6xy2tqio6d2eur6yqmgffqa")
	assertCIDString(t, "receipt", first.Receipt, "bagtsaerao2wnw4tdcaxorzcwhay3q7kugvqbs23qwspmtfmwb2y4wa2eesiq")
	assertCIDString(t, "program descriptor", first.Assembly.Image.Descriptor, "bagtsaerafcr5lqy3q4irsjzk5nohytfoqpnediwv4tz3lvaa6i2qcyfpigmq")
}

func TestModuleVerificationAndFullLegalityFailClosed(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	sourceCID := putRaw(t, ctx, store, []byte("bad program\n"))
	forward := orderModule(builtins, sourceCID)
	forward.Root.Blocks[0].Operations[2].Operands[0] = ValueRef{Kind: ReferenceResult, Owner: 3}
	forwardCID, err := PutModule(ctx, store, forward)
	if err != nil {
		t.Fatal(err)
	}
	assertErrorCode(t, VerifyModule(ctx, store, forwardCID), ErrorInvalidModule)

	foreignType, err := PutTypeDefinition(ctx, store, TypeDefinition{Name: "foreign-value"})
	if err != nil {
		t.Fatal(err)
	}
	foreignYield, err := PutOperationDefinition(ctx, store, OperationDefinition{
		Name: "foreign.yield", Operands: []cid.Cid{foreignType}, Terminator: true, Effect: EffectControl,
	})
	if err != nil {
		t.Fatal(err)
	}
	foreignDialect, err := PutDialect(ctx, store, Dialect{Name: "foreign", Types: []cid.Cid{foreignType}, Operations: []cid.Cid{foreignYield}})
	if err != nil {
		t.Fatal(err)
	}
	foreignModule, err := PutModule(ctx, store, Module{
		Dialects: []cid.Cid{foreignDialect}, Root: Region{Blocks: []Block{{
			Arguments: []cid.Cid{foreignType}, Operations: []Operation{{
				Definition: foreignYield, Operands: []ValueRef{{Kind: ReferenceArgument, Owner: 0}},
			}},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyModule(ctx, store, foreignModule); err != nil {
		t.Fatal(err)
	}
	legality, err := Classify(ctx, store, foreignModule, builtins.Order.Target, foreignYield)
	if err != nil || legality != Unknown {
		t.Fatalf("foreign legality = %q, %v; want unknown", legality, err)
	}
}

func TestVerifierRejectsDescriptorAndOperationErrors(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	sourceCID := putRaw(t, ctx, store, []byte("line 1: 2 * 15\nline 2: 3 * 4\nline 3: add\nline 4: yield\n"))

	t.Run("canonical round trip", func(t *testing.T) {
		original, err := PutModule(ctx, store, orderModule(builtins, sourceCID))
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadModule(ctx, store, original)
		if err != nil {
			t.Fatal(err)
		}
		roundTrip, err := PutModule(ctx, store, loaded)
		if err != nil {
			t.Fatal(err)
		}
		if !roundTrip.Equals(original) {
			t.Fatalf("round-trip CID = %s, want %s", roundTrip, original)
		}
	})

	t.Run("wrong attribute kind", func(t *testing.T) {
		module := orderModule(builtins, sourceCID)
		module.Root.Blocks[0].Operations[0].Attributes[0].Value = gridmachine.Text("two")
		moduleCID, err := PutModule(ctx, store, module)
		if err != nil {
			t.Fatal(err)
		}
		assertErrorCode(t, VerifyModule(ctx, store, moduleCID), ErrorInvalidModule)
	})

	t.Run("missing terminator", func(t *testing.T) {
		module := orderModule(builtins, sourceCID)
		module.Root.Blocks[0].Operations = module.Root.Blocks[0].Operations[:3]
		moduleCID, err := PutModule(ctx, store, module)
		if err != nil {
			t.Fatal(err)
		}
		assertErrorCode(t, VerifyModule(ctx, store, moduleCID), ErrorInvalidModule)
	})

	t.Run("duplicate definition identity", func(t *testing.T) {
		_, err := PutDialect(ctx, store, Dialect{
			Name: "duplicates", Types: []cid.Cid{builtins.Order.Amount},
			Operations: []cid.Cid{builtins.Order.Total, builtins.Order.Total},
		})
		assertErrorCode(t, err, ErrorInvalidDescriptor)
	})

	t.Run("duplicate operation name", func(t *testing.T) {
		first, err := PutOperationDefinition(ctx, store, OperationDefinition{Name: "same", Terminator: true, Effect: EffectControl})
		if err != nil {
			t.Fatal(err)
		}
		second, err := PutOperationDefinition(ctx, store, OperationDefinition{Name: "same", Regions: 1, Terminator: true, Effect: EffectControl})
		if err != nil {
			t.Fatal(err)
		}
		dialect, err := PutDialect(ctx, store, Dialect{Name: "duplicate-names", Operations: []cid.Cid{first, second}})
		if err != nil {
			t.Fatal(err)
		}
		moduleCID, err := PutModule(ctx, store, Module{
			Dialects: []cid.Cid{dialect}, Root: Region{Blocks: []Block{{Operations: []Operation{{Definition: first}}}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertErrorCode(t, VerifyModule(ctx, store, moduleCID), ErrorInvalidDescriptor)
	})
}

func TestPortableRewriteDescriptorsRoundTripCanonically(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	for _, patternCID := range builtins.Order.Patterns {
		pattern, err := LoadRewritePattern(ctx, store, patternCID)
		if err != nil {
			t.Fatal(err)
		}
		roundTrip, err := PutRewritePattern(ctx, store, pattern)
		if err != nil {
			t.Fatal(err)
		}
		if !roundTrip.Equals(patternCID) {
			t.Fatalf("rewrite pattern round trip = %s, want %s", roundTrip, patternCID)
		}
	}
	rewriteSet, err := LoadRewriteSet(ctx, store, builtins.Order.RewriteSet)
	if err != nil {
		t.Fatal(err)
	}
	rewriteSetRoundTrip, err := PutRewriteSet(ctx, store, rewriteSet)
	if err != nil {
		t.Fatal(err)
	}
	if !rewriteSetRoundTrip.Equals(builtins.Order.RewriteSet) {
		t.Fatalf("rewrite set round trip = %s, want %s", rewriteSetRoundTrip, builtins.Order.RewriteSet)
	}
	pass, err := LoadPass(ctx, store, builtins.Order.Pass)
	if err != nil {
		t.Fatal(err)
	}
	passRoundTrip, err := PutPass(ctx, store, pass)
	if err != nil {
		t.Fatal(err)
	}
	if !passRoundTrip.Equals(builtins.Order.Pass) {
		t.Fatalf("pass round trip = %s, want %s", passRoundTrip, builtins.Order.Pass)
	}

	_, lineTotal := patternForMatch(t, ctx, store, builtins.Order.Patterns, builtins.Order.LineTotal)
	lineTotal.Guards = []RewriteGuard{
		{Attribute: "unit-price", Predicate: GuardNotEqual, Value: gridmachine.Int(0)},
		{Attribute: "quantity", Predicate: GuardEqual, Value: gridmachine.Int(2)},
	}
	guardedCID, err := PutRewritePattern(ctx, store, lineTotal)
	if err != nil {
		t.Fatal(err)
	}
	guarded, err := LoadRewritePattern(ctx, store, guardedCID)
	if err != nil {
		t.Fatal(err)
	}
	guardedRoundTrip, err := PutRewritePattern(ctx, store, guarded)
	if err != nil {
		t.Fatal(err)
	}
	if !guardedRoundTrip.Equals(guardedCID) {
		t.Fatalf("guarded pattern round trip = %s, want %s", guardedRoundTrip, guardedCID)
	}
}

func TestLoweringRejectsUnregisteredNativeAndRewriteExhaustion(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	sourceCID := putRaw(t, ctx, store, []byte("line 1: 2 * 15\nline 2: 3 * 4\nline 3: add\nline 4: yield\n"))
	compilerCID := putRaw(t, ctx, store, []byte("compiler"))
	inputCID, err := PutModule(ctx, store, orderModule(builtins, sourceCID))
	if err != nil {
		t.Fatal(err)
	}
	unknownPass, err := PutPass(ctx, store, Pass{
		Name: "unknown-order-pass", InputDialects: []cid.Cid{builtins.Order.Dialect},
		OutputDialect: builtins.Terminal.Dialect, RewriteSet: builtins.Order.RewriteSet,
	})
	if err != nil {
		t.Fatal(err)
	}
	unknownPipeline, err := PutPipeline(ctx, store, Pipeline{
		Passes: []cid.Cid{unknownPass}, Target: builtins.Order.Target, MaxSteps: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	portable, err := Lower(ctx, store, LowerRequest{
		Input: inputCID, Pipeline: unknownPipeline, Target: builtins.Order.Target, Compiler: compilerCID,
	})
	if err != nil || !portable.Output.Defined() {
		t.Fatalf("portable data-defined pass failed: %#v, %v", portable, err)
	}
	_, err = Lower(ctx, store, LowerRequest{
		Input: inputCID, Pipeline: unknownPipeline, Target: builtins.Order.Target,
		Compiler: compilerCID, Engine: EngineNative,
	})
	assertErrorCode(t, err, ErrorUnsupportedPass)
	exhaustedPipeline, err := PutPipeline(ctx, store, Pipeline{
		Passes: []cid.Cid{builtins.Order.Pass}, Target: builtins.Order.Target, MaxSteps: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Lower(ctx, store, LowerRequest{Input: inputCID, Pipeline: exhaustedPipeline, Target: builtins.Order.Target, Compiler: compilerCID})
	assertErrorCode(t, err, ErrorRewriteLimit)
	_, err = Lower(ctx, store, LowerRequest{
		Input: inputCID, Pipeline: exhaustedPipeline, Target: builtins.Order.Target,
		Compiler: compilerCID, Engine: EngineNative,
	})
	assertErrorCode(t, err, ErrorRewriteLimit)
}

func TestPortableRewriteSelectionAndFailures(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	sourceCID := putRaw(t, ctx, store, []byte("line 1: 2 * 15\nline 2: 3 * 4\nline 3: add\nline 4: yield\n"))
	compilerCID := putRaw(t, ctx, store, []byte("portable rewrite failure compiler"))
	inputCID, err := PutModule(ctx, store, orderModule(builtins, sourceCID))
	if err != nil {
		t.Fatal(err)
	}
	reference, err := Lower(ctx, store, LowerRequest{
		Input: inputCID, Pipeline: builtins.Order.Pipeline, Target: builtins.Order.Target, Compiler: compilerCID,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("mutually exclusive guards", func(t *testing.T) {
		originalCID, original := patternForMatch(t, ctx, store, builtins.Order.Patterns, builtins.Order.LineTotal)
		equalTwo := original
		equalTwo.Guards = []RewriteGuard{{Attribute: "quantity", Predicate: GuardEqual, Value: gridmachine.Int(2)}}
		equalTwo.Replacements = cloneRewriteOperations(original.Replacements)
		equalTwo.Replacements[0].Attributes[0] = RewriteAttribute{
			Name: "value", Kind: RewriteAttributeLiteral, Value: gridmachine.Int(2),
		}
		equalTwoCID, err := PutRewritePattern(ctx, store, equalTwo)
		if err != nil {
			t.Fatal(err)
		}
		notTwo := original
		notTwo.Guards = []RewriteGuard{{Attribute: "quantity", Predicate: GuardNotEqual, Value: gridmachine.Int(2)}}
		notTwoCID, err := PutRewritePattern(ctx, store, notTwo)
		if err != nil {
			t.Fatal(err)
		}
		patterns := cidsExcept(builtins.Order.Patterns, originalCID)
		patterns = append(patterns, equalTwoCID, notTwoCID)
		pipeline := testPipelineForPatterns(t, ctx, store, builtins, patterns)
		result, err := Lower(ctx, store, LowerRequest{
			Input: inputCID, Pipeline: pipeline, Target: builtins.Order.Target, Compiler: compilerCID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !result.Output.Equals(reference.Output) || !result.SourceMap.Equals(reference.SourceMap) ||
			!result.Assembly.Image.Descriptor.Equals(reference.Assembly.Image.Descriptor) {
			t.Fatalf("guard-selected lowering changed executable output: %#v", result)
		}
	})

	t.Run("missing rule", func(t *testing.T) {
		patterns := patternsExceptMatch(t, ctx, store, builtins.Order.Patterns, builtins.Order.Total)
		pipeline := testPipelineForPatterns(t, ctx, store, builtins, patterns)
		_, err := Lower(ctx, store, LowerRequest{
			Input: inputCID, Pipeline: pipeline, Target: builtins.Order.Target, Compiler: compilerCID,
		})
		assertErrorCode(t, err, ErrorMissingRewrite)
	})

	t.Run("ambiguous guards", func(t *testing.T) {
		patternCID, pattern := patternForMatch(t, ctx, store, builtins.Order.Patterns, builtins.Order.LineTotal)
		guarded := pattern
		guarded.Guards = []RewriteGuard{{Attribute: "quantity", Predicate: GuardEqual, Value: gridmachine.Int(2)}}
		guardedCID, err := PutRewritePattern(ctx, store, guarded)
		if err != nil {
			t.Fatal(err)
		}
		patterns := append(append([]cid.Cid(nil), builtins.Order.Patterns...), guardedCID)
		if guardedCID.Equals(patternCID) {
			t.Fatal("guarded pattern did not receive a distinct identity")
		}
		pipeline := testPipelineForPatterns(t, ctx, store, builtins, patterns)
		_, err = Lower(ctx, store, LowerRequest{
			Input: inputCID, Pipeline: pipeline, Target: builtins.Order.Target, Compiler: compilerCID,
		})
		assertErrorCode(t, err, ErrorAmbiguousRewrite)
	})

	t.Run("attribute type mismatch", func(t *testing.T) {
		originalCID, pattern := patternForMatch(t, ctx, store, builtins.Order.Patterns, builtins.Order.LineTotal)
		pattern.Replacements[0].Attributes[0] = RewriteAttribute{
			Name: "value", Kind: RewriteAttributeLiteral, Value: gridmachine.Text("not an integer"),
		}
		invalidCID, err := PutRewritePattern(ctx, store, pattern)
		if err != nil {
			t.Fatal(err)
		}
		patterns := replaceCID(builtins.Order.Patterns, originalCID, invalidCID)
		pipeline := testPipelineForPatterns(t, ctx, store, builtins, patterns)
		_, err = Lower(ctx, store, LowerRequest{
			Input: inputCID, Pipeline: pipeline, Target: builtins.Order.Target, Compiler: compilerCID,
		})
		assertErrorCode(t, err, ErrorInvalidDescriptor)
	})

	t.Run("forward replacement reference", func(t *testing.T) {
		originalCID, pattern := patternForMatch(t, ctx, store, builtins.Order.Patterns, builtins.Order.Total)
		pattern.Replacements[0].Operands[0] = RewriteReference{Kind: RewriteReplacementResult, Owner: 0}
		invalidCID, err := PutRewritePattern(ctx, store, pattern)
		if err != nil {
			t.Fatal(err)
		}
		patterns := replaceCID(builtins.Order.Patterns, originalCID, invalidCID)
		pipeline := testPipelineForPatterns(t, ctx, store, builtins, patterns)
		_, err = Lower(ctx, store, LowerRequest{
			Input: inputCID, Pipeline: pipeline, Target: builtins.Order.Target, Compiler: compilerCID,
		})
		assertErrorCode(t, err, ErrorInvalidDescriptor)
	})
}

func TestLoweringResultRequiresExactClosure(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	sourceCID := putRaw(t, ctx, store, []byte("line 1: 2 * 15\nline 2: 3 * 4\nline 3: add\nline 4: yield\n"))
	compilerCID := putRaw(t, ctx, store, []byte("compiler"))
	inputCID, err := PutModule(ctx, store, orderModule(builtins, sourceCID))
	if err != nil {
		t.Fatal(err)
	}
	result, err := Lower(ctx, store, LowerRequest{
		Input: inputCID, Pipeline: builtins.Order.Pipeline, Target: builtins.Order.Target, Compiler: compilerCID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !containsCID(result.Required, builtins.Order.RewriteSet) {
		t.Fatal("lowering closure omitted the rewrite set")
	}
	for _, patternCID := range builtins.Order.Patterns {
		if !containsCID(result.Required, patternCID) {
			t.Fatalf("lowering closure omitted rewrite pattern %s", patternCID)
		}
	}
	missingRewriteSet := result
	missingRewriteSet.Required = cidsExcept(result.Required, builtins.Order.RewriteSet)
	assertErrorCode(t, missingRewriteSet.Materialize(ctx, store), ErrorMissingBlock)
	extraBytes := []byte("unreachable IR dependency")
	extraCID := putRaw(t, ctx, store, extraBytes)
	extra := result
	extra.Required = append(append([]cid.Cid(nil), result.Required...), extraCID)
	sort.Slice(extra.Required, func(left, right int) bool {
		return bytes.Compare(extra.Required[left].Bytes(), extra.Required[right].Bytes()) < 0
	})
	assertErrorCode(t, extra.Materialize(ctx, store), ErrorInvalidResult)
	tampered := result
	tampered.Blocks = append([]gridmachine.AssemblyBlock(nil), result.Blocks...)
	tampered.Blocks[0].Data = append([]byte(nil), tampered.Blocks[0].Data...)
	tampered.Blocks[0].Data[0] ^= 0xff
	assertErrorCode(t, tampered.Materialize(ctx, store), ErrorInvalidResult)
}

func orderModule(builtins Builtins, source cid.Cid) Module {
	location := func(start, end uint64) *SourceLocation {
		return &SourceLocation{Source: source, Start: start, End: end}
	}
	return Module{Dialects: []cid.Cid{builtins.Order.Dialect}, Root: Region{Blocks: []Block{{Operations: []Operation{
		{
			Definition: builtins.Order.LineTotal, Results: []cid.Cid{builtins.Order.Amount},
			Attributes: []Attribute{{Name: "quantity", Value: gridmachine.Int(2)}, {Name: "unit-price", Value: gridmachine.Int(15)}},
			Location:   location(0, 14),
		},
		{
			Definition: builtins.Order.LineTotal, Results: []cid.Cid{builtins.Order.Amount},
			Attributes: []Attribute{{Name: "quantity", Value: gridmachine.Int(3)}, {Name: "unit-price", Value: gridmachine.Int(4)}},
			Location:   location(15, 28),
		},
		{
			Definition: builtins.Order.Total,
			Operands:   []ValueRef{{Kind: ReferenceResult, Owner: 0}, {Kind: ReferenceResult, Owner: 1}},
			Results:    []cid.Cid{builtins.Order.Amount}, Location: location(29, 40),
		},
		{
			Definition: builtins.Order.Yield, Operands: []ValueRef{{Kind: ReferenceResult, Owner: 2}}, Location: location(41, 54),
		},
	}}}}}
}

func putRaw(t *testing.T, ctx context.Context, store Store, data []byte) cid.Cid {
	t.Helper()
	blockCID, err := gridwire.RawCID(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, blockCID, data); err != nil {
		t.Fatal(err)
	}
	return blockCID
}

func assertErrorCode(t *testing.T, err error, code ErrorCode) {
	t.Helper()
	var irErr *Error
	if !errors.As(err, &irErr) || irErr.Code != code {
		t.Fatalf("error = %v, want Grid IR code %q", err, code)
	}
}

func assertLoweringResultsEqual(t *testing.T, left, right LoweringResult) {
	t.Helper()
	assertExecutableLoweringsEqual(t, left, right)
	if !left.Output.Equals(right.Output) || !left.SourceMap.Equals(right.SourceMap) || !left.Receipt.Equals(right.Receipt) ||
		!left.Assembly.Image.Descriptor.Equals(right.Assembly.Image.Descriptor) || len(left.Blocks) != len(right.Blocks) ||
		len(left.Required) != len(right.Required) || len(left.Assembly.Blocks) != len(right.Assembly.Blocks) {
		t.Fatalf("lowering results differ\nleft: %#v\nright: %#v", left, right)
	}
	for index := range left.Blocks {
		if !left.Blocks[index].CID.Equals(right.Blocks[index].CID) || !bytes.Equal(left.Blocks[index].Data, right.Blocks[index].Data) {
			t.Fatalf("IR block %d differs", index)
		}
	}
	if !sameCIDs(left.Required, right.Required) {
		t.Fatal("required closures differ")
	}
}

func assertExecutableLoweringsEqual(t *testing.T, left, right LoweringResult) {
	t.Helper()
	if !left.Input.Equals(right.Input) || !left.Output.Equals(right.Output) ||
		!left.Pipeline.Equals(right.Pipeline) || !left.Target.Equals(right.Target) ||
		!left.SourceMap.Equals(right.SourceMap) ||
		!left.Assembly.Image.Descriptor.Equals(right.Assembly.Image.Descriptor) ||
		len(left.Assembly.Blocks) != len(right.Assembly.Blocks) ||
		!sameCIDs(left.Assembly.Required, right.Assembly.Required) {
		t.Fatalf("executable lowering results differ\nleft: %#v\nright: %#v", left, right)
	}
	for index := range left.Assembly.Blocks {
		if !left.Assembly.Blocks[index].CID.Equals(right.Assembly.Blocks[index].CID) ||
			!bytes.Equal(left.Assembly.Blocks[index].Data, right.Assembly.Blocks[index].Data) {
			t.Fatalf("machine block %d differs", index)
		}
	}
}

func patternForMatch(t *testing.T, ctx context.Context, store Store, patterns []cid.Cid, match cid.Cid) (cid.Cid, RewritePattern) {
	t.Helper()
	for _, patternCID := range patterns {
		pattern, err := LoadRewritePattern(ctx, store, patternCID)
		if err != nil {
			t.Fatal(err)
		}
		if pattern.Match.Equals(match) {
			return patternCID, pattern
		}
	}
	t.Fatalf("no pattern matches %s", match)
	return cid.Undef, RewritePattern{}
}

func patternsExceptMatch(t *testing.T, ctx context.Context, store Store, patterns []cid.Cid, match cid.Cid) []cid.Cid {
	t.Helper()
	result := make([]cid.Cid, 0, len(patterns))
	for _, patternCID := range patterns {
		pattern, err := LoadRewritePattern(ctx, store, patternCID)
		if err != nil {
			t.Fatal(err)
		}
		if !pattern.Match.Equals(match) {
			result = append(result, patternCID)
		}
	}
	return result
}

func replaceCID(values []cid.Cid, old, replacement cid.Cid) []cid.Cid {
	result := append([]cid.Cid(nil), values...)
	for index, value := range result {
		if value.Equals(old) {
			result[index] = replacement
		}
	}
	return result
}

func cidsExcept(values []cid.Cid, excluded cid.Cid) []cid.Cid {
	result := make([]cid.Cid, 0, len(values))
	for _, value := range values {
		if !value.Equals(excluded) {
			result = append(result, value)
		}
	}
	return result
}

func cloneRewriteOperations(values []RewriteOperation) []RewriteOperation {
	result := make([]RewriteOperation, len(values))
	for index, value := range values {
		result[index] = value
		result[index].Operands = append([]RewriteReference(nil), value.Operands...)
		result[index].Attributes = append([]RewriteAttribute(nil), value.Attributes...)
	}
	return result
}

func testPipelineForPatterns(t *testing.T, ctx context.Context, store Store, builtins Builtins, patterns []cid.Cid) cid.Cid {
	t.Helper()
	rewriteSet, err := PutRewriteSet(ctx, store, RewriteSet{
		InputDialects: []cid.Cid{builtins.Order.Dialect}, OutputDialect: builtins.Terminal.Dialect, Patterns: patterns,
	})
	if err != nil {
		t.Fatal(err)
	}
	pass, err := PutPass(ctx, store, Pass{
		Name: "test-portable-rewrite", InputDialects: []cid.Cid{builtins.Order.Dialect},
		OutputDialect: builtins.Terminal.Dialect, RewriteSet: rewriteSet,
	})
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := PutPipeline(ctx, store, Pipeline{Passes: []cid.Cid{pass}, Target: builtins.Order.Target, MaxSteps: 1_000})
	if err != nil {
		t.Fatal(err)
	}
	return pipeline
}

func TestProtocolAndObjectCIDsAreFrozen(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins, err := Bootstrap(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	values := append(protocolCIDSlice(builtins.Protocols), []cid.Cid{
		builtins.Terminal.I64, builtins.Terminal.Constant, builtins.Terminal.Multiply, builtins.Terminal.Add, builtins.Terminal.Yield, builtins.Terminal.Dialect,
		builtins.Order.Amount, builtins.Order.LineTotal, builtins.Order.Total, builtins.Order.Yield, builtins.Order.Dialect,
		builtins.Order.Patterns[0], builtins.Order.Patterns[1], builtins.Order.Patterns[2], builtins.Order.RewriteSet,
		builtins.Order.Pass, builtins.Order.Target, builtins.Order.Pipeline,
	}...)
	want := []string{
		"bafkreie2uvusaj34flcyqyuv3hrb6cplig5mqlgq2vyqwwsbxesbhjj4ke",
		"bafkreicp7njxlq5adh2ikvzl7r6umdwsp6trho5bcgrrgqc77j6wfa54du",
		"bafkreign3woy4eas3mg47engsa2fjervmj44rszfom4jqsvvndxvhblicm",
		"bafkreie6r4a5cb4sm3dyy5r6jb36jxlln3lkmmod34piigwghl7dwckvty",
		"bafkreiby5tbkxqhskyaljigsdellqzyxzjgkxiadhcm53ao7mq5w6ls4aq",
		"bafkreif7x3i3hx6feuus3tvg6qe5mbouvqfnye657vmub7lnvr5i4shtou",
		"bafkreihvxigljbwnqdkymxpctl7jm7lci75p75xyebecrymfxjcxsgs5ym",
		"bafkreigehx22e2x6cowufj6xksxjzuqp6mifecpohnkisegdzb7bm6k6zq",
		"bafkreifwu3ofptolr3juj3sg2hxqd5moadk5td7og6ube7lucbceugv3ae",
		"bafkreibplrlgfvg4omlltlrstbee2qohfet4uqokesctal76rtgbm62rma",
		"bafkreigrjopdwja6tjlrdnp3eypscqvvjgnmac2dw74eswd63z7locdmli",
		"bafkreie6sl4q2czwx2hf3dp6r264o3pmywicucnfevghtn65ocpbh2e2tu",
		"bagtsaera6efmxix6rhr3ib6h6q5nugvcuvldco34yreqvwkjtddnfbuefw3q",
		"bagtsaerav6erwtbcm7knngsifn2n2vxzyk3un6qcm5n5rccz3imi3oatbyjq",
		"bagtsaerar7q5atwkf42t274od7t3kegwoclridw5svv4enaqwaz65yrznwxq",
		"bagtsaera5uue5ofliovgyamom6f2r2dehzkudssdfaslsz35s3cap2vmp2nq",
		"bagtsaerajlqdtz2pqu63edu6qiteifz4k25of4bkdjpnn56ezvt5h3hiyc5a",
		"bagtsaeralxqdu4vlahlyeldmkww62bd6gvwwk3iokwbo2spnpfojinrief5q",
		"bagtsaeradflswn26kssexmngrfp4q75g2vz3zps3izawetzwcu6q3kpyzr5a",
		"bagtsaerahqwg54asepvy7qu6c7t37evomoc53anlbxwyis4jfn5a654krdjq",
		"bagtsaeralsdkd535rr4kxui4owoc4lpjbuddyb3evoq2b4fgos4cnq7ncfuq",
		"bagtsaera7jtgbctirtgpxlpjofdo2wajzuqukq3m7wf557hkie3susprl47a",
		"bagtsaerazrcheywuv4xp4e4pzmks7ri2eakdkddlhvrxtud54sk46zewjlpq",
		"bagtsaerabobbghm5dfgknefutcv5modzdjmbc4ksri2rp7oudni3j5l67mcq",
		"bagtsaera3f4i3532b4zq2dtopguj322ashyn5m3ookqv5fkn624cdj3mz23q",
		"bagtsaera3giqhigu7dcmpdd3n5i4xfires6hi2zbq3fbzh4zsznv4tkh63sa",
		"bagtsaera3j3tzs6mw2cazkdki7cpkexucor6rpzhrpc7wiml6lbrja6h6b3q",
		"bagtsaeraomfnz3beizwkawiztq6dd74qn3z26sm4pr5qplj2s5ygwdoftypa",
		"bagtsaeranuhvv6bigjkhyxzavgpw4sxugk4wm2gbcf3xfegxn3dyz2ad6tja",
		"bagtsaeraxjxabpkiecbe4yfil7dwmy5w3xyk422p243z4672p4r62z774ozq",
	}
	for index, value := range values {
		assertCIDString(t, "frozen identity", value, want[index])
	}
}

func assertCIDString(t *testing.T, name string, got cid.Cid, want string) {
	t.Helper()
	if got.String() != want {
		t.Fatalf("%s CID = %s, want %s", name, got, want)
	}
}
