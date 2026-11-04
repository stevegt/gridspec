package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/cas"
	gridmachine "github.com/promisegrid/gridspec/x/grid-machine-language"
)

type targetSelection struct {
	backend cid.Cid
	target  cid.Cid
	name    string
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("grid-target: ")
	output := flag.String("out", "", "append-only export root")
	role := flag.String("role", "all", "order role name or all")
	target := flag.String("target", "assigned", "assigned, browser-js, go, rust, native-c, wasm32, wasm32-c, or avr")
	wat2wasm := flag.String("wat2wasm", "wat2wasm", "pinned wat2wasm 1.0.32 command used for wasm32")
	wat2wasmImage := flag.String("wat2wasm-image", "", "optional pinned container image used instead of local wat2wasm")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: grid-target -out DIR [-role ROLE] [-target TARGET]\n\n")
		fmt.Fprintln(flag.CommandLine.Output(), "Exports retained role implementations of the checked-in order workflow.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *output == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx := context.Background()
	store := cas.NewMemory()
	workflow, err := gridmachine.BootstrapOrderWorkflow(ctx, store)
	if err != nil {
		log.Fatal(err)
	}
	targets, err := gridmachine.TargetCIDs()
	if err != nil {
		log.Fatal(err)
	}
	assigned := map[string]targetSelection{
		"buyer":        {backend: targets.BrowserJS, target: targets.BrowserES2022, name: "browser-js"},
		"accounting":   {backend: targets.GoSource, target: targets.GoPortable, name: "go"},
		"manufacturer": {backend: targets.WAT, target: targets.WASM32, name: "wasm32"},
		"inspector":    {backend: targets.FreestandingC, target: targets.AVR, name: "avr"},
		"carrier-a":    {backend: targets.RustSource, target: targets.NativeRust, name: "rust"},
		"carrier-b":    {backend: targets.FreestandingC, target: targets.NativeC11, name: "native-c"},
	}
	roleOrder := []string{"buyer", "accounting", "manufacturer", "inspector", "carrier-a", "carrier-b"}
	selectedRoles := roleOrder
	if *role != "all" {
		if _, found := workflow.Roles[*role]; !found {
			log.Fatalf("unknown order role %q", *role)
		}
		selectedRoles = []string{*role}
	} else if *target != "assigned" {
		log.Fatal("-target may differ from assigned only when one -role is selected")
	}
	for _, roleName := range selectedRoles {
		selection := assigned[roleName]
		if *target != "assigned" {
			selection, err = namedTarget(*target, targets)
			if err != nil {
				log.Fatal(err)
			}
		}
		exported, err := gridmachine.ExportRoleArtifact(ctx, store, gridmachine.TargetBuildRequest{
			Program: workflow.Image.Descriptor, Role: workflow.Roles[roleName].CID,
			Backend: selection.backend, Target: selection.target,
		}, gridmachine.TargetExportOptions{
			Directory: *output, RoleName: roleName, TargetName: selection.name,
		})
		if err != nil {
			log.Fatal(err)
		}
		path := exported.SourcePath
		if selection.backend.Equals(targets.WAT) {
			var assembler gridmachine.WATAssembler = gridmachine.CommandWATAssembler{Command: *wat2wasm}
			if *wat2wasmImage != "" {
				assembler = gridmachine.DockerWATAssembler{Image: *wat2wasmImage}
			}
			module, err := gridmachine.ExportRoleWASMModule(ctx, store, exported.Build, assembler, gridmachine.TargetExportOptions{
				Directory: *output, RoleName: roleName, TargetName: selection.name,
			})
			if err != nil {
				log.Fatal(err)
			}
			path = module.ModulePath
		}
		fmt.Printf("%s\t%s\t%s\n", roleName, selection.name, path)
	}
}

func namedTarget(name string, targets gridmachine.TargetBuiltins) (targetSelection, error) {
	switch name {
	case "browser-js":
		return targetSelection{backend: targets.BrowserJS, target: targets.BrowserES2022, name: name}, nil
	case "go":
		return targetSelection{backend: targets.GoSource, target: targets.GoPortable, name: name}, nil
	case "rust":
		return targetSelection{backend: targets.RustSource, target: targets.NativeRust, name: name}, nil
	case "native-c":
		return targetSelection{backend: targets.FreestandingC, target: targets.NativeC11, name: name}, nil
	case "wasm32":
		return targetSelection{backend: targets.WAT, target: targets.WASM32, name: name}, nil
	case "wasm32-c":
		return targetSelection{backend: targets.FreestandingC, target: targets.WASM32, name: name}, nil
	case "avr":
		return targetSelection{backend: targets.FreestandingC, target: targets.AVR, name: name}, nil
	default:
		return targetSelection{}, fmt.Errorf("unknown target %q", name)
	}
}
