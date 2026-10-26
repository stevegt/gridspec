package gridir

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/ipfs/go-cid"

	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

// RenderText returns a stable diagnostic view. It is not authoritative source
// and is not used to compute module identity.
func RenderText(ctx context.Context, store Store, moduleCID cid.Cid) ([]byte, error) {
	verified, err := verifyModule(ctx, store, moduleCID)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	fmt.Fprintf(&output, "module cid(%q) {\n", moduleCID.String())
	for _, block := range verified.blocks {
		fmt.Fprintf(&output, "  ^b%d", block.ordinal)
		if len(block.block.Arguments) > 0 {
			output.WriteByte('(')
			for index, argument := range block.block.Arguments {
				if index > 0 {
					output.WriteString(", ")
				}
				fmt.Fprintf(&output, "%%a%d.%d: !%s", block.ordinal, index, shortCID(argument))
			}
			output.WriteByte(')')
		}
		output.WriteString(":\n")
		for _, operation := range verified.operations {
			if operation.block != block.ordinal {
				continue
			}
			definition := verified.environment.operations[operation.op.Definition.KeyString()]
			output.WriteString("    ")
			for resultIndex := range operation.op.Results {
				if resultIndex > 0 {
					output.WriteString(", ")
				}
				fmt.Fprintf(&output, "%%v%d.%d", operation.ordinal, resultIndex)
			}
			if len(operation.op.Results) > 0 {
				output.WriteString(" = ")
			}
			fmt.Fprintf(&output, "%s<%s>(", definition.Name, shortCID(operation.op.Definition))
			for index, operand := range operation.op.Operands {
				if index > 0 {
					output.WriteString(", ")
				}
				output.WriteString(formatReference(operand))
			}
			output.WriteByte(')')
			if len(operation.op.Attributes) > 0 {
				output.WriteString(" {")
				for index, attribute := range operation.op.Attributes {
					if index > 0 {
						output.WriteString(", ")
					}
					fmt.Fprintf(&output, "%s = %s", attribute.Name, formatValue(attribute.Value))
				}
				output.WriteByte('}')
			}
			if len(operation.op.Results) > 0 {
				output.WriteString(" : ")
				for index, result := range operation.op.Results {
					if index > 0 {
						output.WriteString(", ")
					}
					output.WriteString("!" + shortCID(result))
				}
			}
			output.WriteByte('\n')
		}
	}
	output.WriteString("}\n")
	return output.Bytes(), nil
}

// RenderDOT returns a simplified derived graph with one node per operation.
func RenderDOT(ctx context.Context, store Store, moduleCID cid.Cid) ([]byte, error) {
	verified, err := verifyModule(ctx, store, moduleCID)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	output.WriteString("digraph gridir {\n  rankdir=LR;\n")
	for _, operation := range verified.operations {
		definition := verified.environment.operations[operation.op.Definition.KeyString()]
		shape := "box"
		if definition.Terminator {
			shape = "diamond"
		} else if definition.Effect == EffectState {
			shape = "ellipse"
		} else if definition.Effect == EffectExternal {
			shape = "hexagon"
		}
		fmt.Fprintf(&output, "  o%d [label=%q, shape=%s];\n", operation.ordinal, definition.Name, shape)
	}
	for _, operation := range verified.operations {
		for index, operand := range operation.op.Operands {
			if operand.Kind == ReferenceResult {
				fmt.Fprintf(&output, "  o%d -> o%d [label=%q];\n", operand.Owner, operation.ordinal, fmt.Sprintf("arg%d", index))
			}
		}
		for index, successor := range operation.op.Successors {
			target := firstOperationInBlock(verified.operations, successor.Block)
			if target != nil {
				fmt.Fprintf(&output, "  o%d -> o%d [style=dashed, label=%q];\n", operation.ordinal, *target, fmt.Sprintf("next%d", index))
			}
		}
	}
	output.WriteString("}\n")
	return output.Bytes(), nil
}

func firstOperationInBlock(operations []flatOperation, block uint64) *uint64 {
	for _, operation := range operations {
		if operation.block == block {
			value := operation.ordinal
			return &value
		}
	}
	return nil
}

func formatReference(value ValueRef) string {
	if value.Kind == ReferenceArgument {
		return fmt.Sprintf("%%a%d.%d", value.Owner, value.Index)
	}
	return fmt.Sprintf("%%v%d.%d", value.Owner, value.Index)
}

func formatValue(value gridmachine.Value) string {
	switch value.Kind {
	case gridmachine.ValueNull:
		return "null"
	case gridmachine.ValueBool:
		return strconv.FormatBool(value.Bool)
	case gridmachine.ValueInt:
		return fmt.Sprintf("i64(%d)", value.Int)
	case gridmachine.ValueText:
		return "text(" + strconv.Quote(value.Text) + ")"
	case gridmachine.ValueBytes:
		return fmt.Sprintf("bytes(%x)", value.Bytes)
	case gridmachine.ValueCID:
		return "cid(" + strconv.Quote(value.CID.String()) + ")"
	case gridmachine.ValueList:
		items := make([]string, len(value.List))
		for index, item := range value.List {
			items[index] = formatValue(item)
		}
		return "list(" + strings.Join(items, ", ") + ")"
	default:
		return "<?>"
	}
}

func shortCID(value cid.Cid) string {
	text := value.String()
	if len(text) > 12 {
		return text[:12]
	}
	return text
}
