package gridmachine

import (
	"context"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/internal/gridwire"
)

const (
	// GridAssemblerSourceCIDV1 pins the canonical v1 assembler source bytes.
	GridAssemblerSourceCIDV1 = "bafkreihcrx3bkqveq3gnnmbszi7m6zetwpmhr4abgu7bluc5icylfaws3y"
	// GridAssemblerDescriptorCIDV1 pins the executable v1 assembler image.
	GridAssemblerDescriptorCIDV1 = "bagtsaera64umo3c2gjm4uc47atofrpi3yf2hzrmlgoc56xue43btzlit4nea"
)

// BootstrapGridAssembler assembles the canonical-source assembler with the Go
// bootstrap assembler. The resulting v1 program uses only ordinary portable
// v1 microcode and can subsequently assemble itself.
func BootstrapGridAssembler(ctx context.Context, store Store) (Image, error) {
	builtins, err := BootstrapV1(ctx, store)
	if err != nil {
		return Image{}, err
	}
	assembly, err := gridAssemblerAssembly(builtins)
	if err != nil {
		return Image{}, err
	}
	image, err := Assemble(ctx, store, assembly)
	if err != nil {
		return Image{}, err
	}
	if image.Descriptor.String() != GridAssemblerDescriptorCIDV1 {
		return Image{}, fmt.Errorf("grid assembler descriptor changed: got %s, pinned %s", image.Descriptor, GridAssemblerDescriptorCIDV1)
	}
	return image, nil
}

// GridAssemblerSource returns the exact canonical source of the bootstrapped
// assembler. Its imports are pCID identities rather than privileged host
// functions.
func GridAssemblerSource(ctx context.Context, store Store) ([]byte, Image, error) {
	image, err := BootstrapGridAssembler(ctx, store)
	if err != nil {
		return nil, Image{}, err
	}
	source, err := Disassemble(ctx, store, image.Descriptor)
	if err != nil {
		return nil, Image{}, err
	}
	sourceCID, err := gridwire.RawCID(source)
	if err != nil {
		return nil, Image{}, err
	}
	if sourceCID.String() != GridAssemblerSourceCIDV1 {
		return nil, Image{}, fmt.Errorf("grid assembler source changed: got %s, pinned %s", sourceCID, GridAssemblerSourceCIDV1)
	}
	return source, image, nil
}

type assemblerBuilder struct {
	modules      map[string]cid.Cid
	instructions []Instruction
	labels       []Label
	serial       int
	err          error
}

func (builder *assemblerBuilder) emit(name string, operands ...Value) {
	if builder.err != nil {
		return
	}
	module, ok := builder.modules[name]
	if !ok {
		builder.err = fmt.Errorf("assembler bootstrap module %q is absent", name)
		return
	}
	builder.instructions = append(builder.instructions, Instruction{Opcode: module, Operands: operands})
}

func (builder *assemblerBuilder) label(name string) {
	if builder.err == nil {
		builder.labels = append(builder.labels, Label{Name: name, Index: len(builder.instructions)})
	}
}

func (builder *assemblerBuilder) fresh(prefix string) string {
	builder.serial++
	return fmt.Sprintf("%s-%d", prefix, builder.serial)
}

func (builder *assemblerBuilder) constant(value Value) { builder.emit("constant", value) }
func (builder *assemblerBuilder) get(key string)       { builder.emit("global-get", Text(key)) }
func (builder *assemblerBuilder) put(key string)       { builder.emit("global-put", Text(key)) }
func (builder *assemblerBuilder) jump(label string)    { builder.emit("jump", Text(label)) }
func (builder *assemblerBuilder) branch(label string)  { builder.emit("branch-if", Text(label)) }

func (builder *assemblerBuilder) trap() { builder.get("invalid-source") }

// assertTrue consumes a boolean already on the stack.
func (builder *assemblerBuilder) assertTrue() {
	ok := builder.fresh("assert")
	builder.branch(ok)
	builder.trap()
	builder.label(ok)
}

// assertEqual consumes the actual value already on the stack.
func (builder *assemblerBuilder) assertEqual(want Value) {
	builder.constant(want)
	builder.emit("equal")
	builder.assertTrue()
}

func (builder *assemblerBuilder) lineAtConstant(index int64) {
	builder.get("lines")
	builder.constant(Int(index))
	builder.emit("list-get")
}

func (builder *assemblerBuilder) lineAtIndex() {
	builder.get("lines")
	builder.get("i")
	builder.emit("list-get")
}

func (builder *assemblerBuilder) increment(key string) {
	builder.get(key)
	builder.constant(Int(1))
	builder.emit("int-add")
	builder.put(key)
}

// appendTop consumes an item already on the stack and appends it to a global
// list without granting dynamic global names.
func (builder *assemblerBuilder) appendTop(key string) {
	builder.get(key)
	builder.emit("swap")
	builder.emit("list-append")
	builder.put(key)
}

func (builder *assemblerBuilder) emptyList(key string) {
	builder.emit("list-new")
	builder.put(key)
}

func (builder *assemblerBuilder) setConstant(key string, value Value) {
	builder.constant(value)
	builder.put(key)
}

func (builder *assemblerBuilder) parseFixedCID(line int64, prefix, key string) {
	builder.lineAtConstant(line)
	builder.constant(Text(prefix))
	builder.emit("text-strip-prefix")
	builder.constant(Text("\""))
	builder.emit("text-strip-suffix")
	builder.emit("cid-parse")
	builder.put(key)
}

func links(values ...cid.Cid) Value {
	items := make([]Value, len(values))
	for index, value := range values {
		items[index] = Link(value)
	}
	return List(items...)
}

func protocolLinks(protocols Protocols) Value {
	return links(
		protocols.Profile, protocols.Descriptor, protocols.Instruction,
		protocols.Control, protocols.Opcode, protocols.State,
		protocols.Execution, protocols.Effect, protocols.Environment,
	)
}

func (builder *assemblerBuilder) setTarget(target machineTarget) {
	builder.setConstant("target-profile", Link(target.Protocols.Profile))
	builder.setConstant("target-descriptor", Link(target.Protocols.Descriptor))
	builder.setConstant("target-instruction", Link(target.Protocols.Instruction))
	builder.setConstant("target-control", Link(target.Protocols.Control))
	builder.setConstant("target-protocols", protocolLinks(target.Protocols))
}

func gridAssemblerAssembly(builtins BuiltinsV1) (Assembly, error) {
	targets, err := machineTargets()
	if err != nil {
		return Assembly{}, err
	}
	builder := &assemblerBuilder{modules: builtins.Modules}

	// Decode the source and select the exact two-entry target table.
	builder.get("source")
	builder.emit("text-decode-utf8")
	builder.emit("text-lines")
	builder.put("lines")
	builder.get("lines")
	builder.emit("list-len")
	builder.put("line-count")
	builder.lineAtConstant(0)
	builder.constant(Text(targets[0].Header))
	builder.emit("equal")
	builder.branch("target-v0")
	builder.lineAtConstant(0)
	builder.constant(Text(targets[1].Header))
	builder.emit("equal")
	builder.branch("target-v1")
	builder.trap()
	builder.label("target-v0")
	builder.setTarget(targets[0])
	builder.jump("parse-fixed")
	builder.label("target-v1")
	builder.setTarget(targets[1])
	builder.jump("parse-fixed")

	// Canonical fixed header.
	builder.label("parse-fixed")
	builder.lineAtConstant(1)
	builder.assertEqual(Text(""))
	builder.parseFixedCID(2, ".profile cid\"", "profile")
	builder.get("profile")
	builder.get("target-profile")
	builder.emit("equal")
	builder.assertTrue()
	builder.parseFixedCID(3, ".environment cid\"", "environment")
	builder.parseFixedCID(4, ".static cid\"", "static")
	builder.lineAtConstant(5)
	builder.constant(Text(".entry @"))
	builder.emit("text-strip-prefix")
	builder.emit("decimal-parse")
	builder.put("entry-index")
	builder.emptyList("capabilities")
	builder.emptyList("modules")
	builder.setConstant("i", Int(6))

	// Repeated canonical capabilities and imports.
	builder.label("header-loop")
	builder.lineAtIndex()
	builder.constant(Text(".capability cid\""))
	builder.emit("text-prefix")
	builder.branch("header-capability")
	builder.lineAtIndex()
	builder.constant(Text(".import op"))
	builder.emit("text-prefix")
	builder.branch("header-import")
	builder.lineAtIndex()
	builder.assertEqual(Text(""))
	builder.increment("i")
	builder.lineAtIndex()
	builder.assertEqual(Text(".text"))
	builder.increment("i")
	builder.lineAtIndex()
	builder.assertEqual(Text(""))
	builder.increment("i")
	builder.get("line-count")
	builder.constant(Int(1))
	builder.emit("int-sub")
	builder.put("text-end")
	// The source lists are already strictly sorted and unique in canonical text.
	for _, key := range []string{"capabilities", "modules"} {
		builder.get(key)
		builder.get(key)
		builder.emit("list-sort")
		builder.emit("list-unique")
		builder.emit("equal")
		builder.assertTrue()
	}
	builder.jump("text-check")

	builder.label("header-capability")
	builder.lineAtIndex()
	builder.constant(Text(".capability cid\""))
	builder.emit("text-strip-prefix")
	builder.constant(Text("\""))
	builder.emit("text-strip-suffix")
	builder.emit("cid-parse")
	builder.appendTop("capabilities")
	builder.increment("i")
	builder.jump("header-loop")

	builder.label("header-import")
	builder.lineAtIndex()
	builder.constant(Text(".import op"))
	builder.emit("text-strip-prefix")
	builder.constant(Text("\""))
	builder.emit("text-strip-suffix")
	builder.constant(Text(" = cid\""))
	builder.emit("text-split")
	builder.put("import-parts")
	builder.get("import-parts")
	builder.emit("list-len")
	builder.assertEqual(Int(2))
	builder.get("import-parts")
	builder.constant(Int(0))
	builder.emit("list-get")
	builder.emit("decimal-parse")
	builder.get("modules")
	builder.emit("list-len")
	builder.emit("equal")
	builder.assertTrue()
	builder.get("import-parts")
	builder.constant(Int(1))
	builder.emit("list-get")
	builder.emit("cid-parse")
	builder.appendTop("modules")
	builder.increment("i")
	builder.jump("header-loop")

	// Parse labels and instructions into profile-independent values.
	builder.label("text-check")
	builder.get("i")
	builder.get("text-end")
	builder.emit("compare")
	builder.constant(Int(-1))
	builder.emit("equal")
	builder.branch("text-body")
	builder.jump("build-start")
	builder.label("text-body")
	builder.lineAtIndex()
	builder.constant(Text(".label text("))
	builder.emit("text-prefix")
	builder.branch("text-label")

	// Instruction: four spaces, canonical opN alias, optional canonical values.
	builder.lineAtIndex()
	builder.constant(Text("    "))
	builder.emit("text-strip-prefix")
	builder.put("instruction-text")
	builder.get("instruction-text")
	builder.constant(Text(" "))
	builder.emit("text-find")
	builder.put("separator")
	builder.get("separator")
	builder.constant(Int(-1))
	builder.emit("equal")
	builder.branch("instruction-no-operands")
	builder.get("instruction-text")
	builder.constant(Int(0))
	builder.get("separator")
	builder.emit("text-slice")
	builder.put("alias")
	builder.get("instruction-text")
	builder.get("separator")
	builder.constant(Int(1))
	builder.emit("int-add")
	builder.get("instruction-text")
	builder.emit("text-len")
	builder.emit("text-slice")
	builder.emit("values-source-parse")
	builder.put("operands")
	builder.jump("instruction-parsed")
	builder.label("instruction-no-operands")
	builder.get("instruction-text")
	builder.put("alias")
	builder.emptyList("operands")
	builder.label("instruction-parsed")
	builder.get("modules")
	builder.get("alias")
	builder.constant(Text("op"))
	builder.emit("text-strip-prefix")
	builder.emit("decimal-parse")
	builder.emit("list-get")
	builder.put("instruction-opcode")
	builder.emit("list-new")
	builder.get("instruction-opcode")
	builder.emit("list-append")
	builder.get("operands")
	builder.emit("list-append")
	builder.appendTop("instructions")
	builder.increment("i")
	builder.jump("text-check")

	builder.label("text-label")
	builder.lineAtIndex()
	builder.constant(Text(".label text("))
	builder.emit("text-strip-prefix")
	builder.constant(Text(")"))
	builder.emit("text-strip-suffix")
	builder.emit("json-unquote")
	builder.put("label-name")
	builder.emit("list-new")
	builder.get("label-name")
	builder.emit("list-append")
	builder.get("instructions")
	builder.emit("list-len")
	builder.emit("list-append")
	builder.appendTop("labels")
	builder.increment("i")
	builder.jump("text-check")

	// Create parser collections lazily at the first build instruction. Empty
	// globals deliberately trap malformed sources before this point.
	builder.label("build-start")
	// instructions and labels must exist even when their first append was absent.
	// Initialize them before reparsing text by relying on the source minimum.
	// The assignments below are reached after parsing; initialize-at-entry
	// instructions are inserted above via fixed globals.

	// Construct predecessor-linked instruction blocks.
	builder.emptyList("blocks")
	builder.emptyList("events")
	builder.setConstant("previous", Null())
	builder.setConstant("j", Int(0))
	builder.label("event-check")
	builder.get("j")
	builder.get("instructions")
	builder.emit("list-len")
	builder.emit("compare")
	builder.constant(Int(-1))
	builder.emit("equal")
	builder.branch("event-body")
	builder.jump("control-start")
	builder.label("event-body")
	builder.get("instructions")
	builder.get("j")
	builder.emit("list-get")
	builder.put("current-instruction")
	builder.get("current-instruction")
	builder.constant(Int(0))
	builder.emit("list-get")
	builder.put("current-opcode")
	builder.get("current-instruction")
	builder.constant(Int(1))
	builder.emit("list-get")
	builder.put("current-operands")
	builder.emptyList("encoded-operands")
	builder.setConstant("k", Int(0))
	builder.label("operand-check")
	builder.get("k")
	builder.get("current-operands")
	builder.emit("list-len")
	builder.emit("compare")
	builder.constant(Int(-1))
	builder.emit("equal")
	builder.branch("operand-body")
	builder.jump("operand-done")
	builder.label("operand-body")
	builder.get("current-operands")
	builder.get("k")
	builder.emit("list-get")
	builder.emit("value-encode")
	builder.appendTop("encoded-operands")
	builder.increment("k")
	builder.jump("operand-check")
	builder.label("operand-done")
	builder.get("encoded-operands")
	builder.emit("cbor-array")
	builder.put("operand-bytes")
	builder.get("previous")
	builder.emit("cbor-encode")
	builder.put("previous-bytes")
	builder.get("current-opcode")
	builder.emit("cbor-encode")
	builder.put("opcode-bytes")
	builder.emit("list-new")
	builder.get("previous-bytes")
	builder.emit("list-append")
	builder.get("opcode-bytes")
	builder.emit("list-append")
	builder.get("operand-bytes")
	builder.emit("list-append")
	builder.put("event-slots")
	builder.get("target-instruction")
	builder.get("event-slots")
	builder.emit("grid-envelope")
	builder.put("event-block")
	builder.get("event-block")
	builder.constant(Int(0))
	builder.emit("list-get")
	builder.put("event-cid")
	builder.get("event-cid")
	builder.appendTop("events")
	builder.get("event-block")
	builder.appendTop("blocks")
	builder.get("event-cid")
	builder.put("previous")
	builder.increment("j")
	builder.jump("event-check")

	// Construct the sorted CID-valued control table.
	builder.label("control-start")
	builder.get("labels")
	builder.emit("list-sort")
	builder.put("sorted-labels")
	builder.get("sorted-labels")
	builder.emit("list-unique")
	builder.put("unique-labels")
	builder.get("sorted-labels")
	builder.emit("list-len")
	builder.get("unique-labels")
	builder.emit("list-len")
	builder.emit("equal")
	builder.assertTrue()
	builder.emptyList("control-records")
	builder.setConstant("j", Int(0))
	builder.label("control-check")
	builder.get("j")
	builder.get("unique-labels")
	builder.emit("list-len")
	builder.emit("compare")
	builder.constant(Int(-1))
	builder.emit("equal")
	builder.branch("control-body")
	builder.jump("control-done")
	builder.label("control-body")
	builder.get("unique-labels")
	builder.get("j")
	builder.emit("list-get")
	builder.put("current-label")
	builder.emit("list-new")
	builder.get("current-label")
	builder.constant(Int(0))
	builder.emit("list-get")
	builder.emit("list-append")
	builder.get("events")
	builder.get("current-label")
	builder.constant(Int(1))
	builder.emit("list-get")
	builder.emit("list-get")
	builder.emit("list-append")
	builder.appendTop("control-records")
	builder.increment("j")
	builder.jump("control-check")
	builder.label("control-done")
	builder.get("target-profile")
	builder.emit("cbor-encode")
	builder.put("profile-bytes")
	builder.get("control-records")
	builder.emit("cbor-encode")
	builder.put("control-record-bytes")
	builder.emit("list-new")
	builder.get("profile-bytes")
	builder.emit("list-append")
	builder.get("control-record-bytes")
	builder.emit("list-append")
	builder.put("control-slots")
	builder.get("target-control")
	builder.get("control-slots")
	builder.emit("grid-envelope")
	builder.put("control-block")
	builder.get("control-block")
	builder.appendTop("blocks")
	builder.get("control-block")
	builder.constant(Int(0))
	builder.emit("list-get")
	builder.put("control-cid")

	// Resolve image entry and head, then construct the descriptor slots.
	builder.get("events")
	builder.get("entry-index")
	builder.emit("list-get")
	builder.put("entry-cid")
	builder.get("events")
	builder.get("events")
	builder.emit("list-len")
	builder.constant(Int(1))
	builder.emit("int-sub")
	builder.emit("list-get")
	builder.put("head-cid")
	for _, field := range []string{"target-profile", "environment", "head-cid", "entry-cid", "static", "control-cid"} {
		builder.get(field)
		builder.emit("cbor-encode")
		builder.put(field + "-bytes")
	}
	builder.get("modules")
	builder.emit("cbor-encode")
	builder.put("modules-bytes")
	builder.get("capabilities")
	builder.emit("cbor-encode")
	builder.put("capabilities-bytes")
	builder.emit("list-new")
	for _, field := range []string{
		"target-profile-bytes", "environment-bytes", "head-cid-bytes", "entry-cid-bytes",
		"static-bytes", "control-cid-bytes", "modules-bytes", "capabilities-bytes",
	} {
		builder.get(field)
		builder.emit("list-append")
	}
	builder.put("descriptor-slots")
	builder.get("target-descriptor")
	builder.get("descriptor-slots")
	builder.emit("grid-envelope")
	builder.put("descriptor-block")
	builder.get("descriptor-block")
	builder.appendTop("blocks")
	builder.get("descriptor-block")
	builder.constant(Int(0))
	builder.emit("list-get")
	builder.put("descriptor-cid")

	// Sort the generated block set and compute its disjoint dependency set.
	builder.get("blocks")
	builder.emit("list-sort")
	builder.put("blocks")
	builder.get("target-protocols")
	builder.get("modules")
	builder.emit("list-concat")
	builder.get("capabilities")
	builder.emit("list-concat")
	builder.get("environment")
	builder.emit("list-append")
	builder.get("static")
	builder.emit("list-append")
	builder.emit("list-sort")
	builder.emit("list-unique")
	builder.put("required")

	// [image, blocks, required] is the host-independent assembler ABI.
	builder.emit("list-new")
	builder.get("descriptor-cid")
	builder.emit("list-append")
	builder.get("head-cid")
	builder.emit("list-append")
	builder.get("entry-cid")
	builder.emit("list-append")
	builder.get("control-cid")
	builder.emit("list-append")
	builder.get("events")
	builder.emit("list-append")
	builder.put("image")
	builder.emit("list-new")
	builder.get("image")
	builder.emit("list-append")
	builder.get("blocks")
	builder.emit("list-append")
	builder.get("required")
	builder.emit("list-append")
	builder.put("result")
	builder.get("result")

	if builder.err != nil {
		return Assembly{}, builder.err
	}
	// These collections must exist before the text loop. Prefixing their
	// initialization keeps every jump target and event CID deterministic.
	prefix := &assemblerBuilder{modules: builtins.Modules}
	prefix.emptyList("instructions")
	prefix.emptyList("labels")
	instructions := append(prefix.instructions, builder.instructions...)
	labels := make([]Label, len(builder.labels))
	for index, label := range builder.labels {
		labels[index] = Label{Name: label.Name, Index: label.Index + len(prefix.instructions)}
	}
	return Assembly{
		Profile: builtins.Protocols.Profile, Environment: builtins.Protocols.Environment,
		StaticData: builtins.StaticData, Instructions: instructions, Labels: labels,
	}, nil
}
