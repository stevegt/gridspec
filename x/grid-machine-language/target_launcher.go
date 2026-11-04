package gridmachine

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ipfs/go-cid"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/promisegrid/gridspec/x/grid-machine-language/targetwire"
)

//go:embed target_launchers/go-runner.go.txt
var goTargetRunnerSource []byte

//go:embed target_launchers/browser-runner.mjs
var browserTargetRunnerSource []byte

//go:embed target_launchers/c-runner.c
var cTargetRunnerSource []byte

//go:embed target_launchers/rust-runner.rs
var rustTargetRunnerSource []byte

type TargetLauncherOptions struct {
	Directory      string
	RepositoryRoot string
	Go             string
	Chrome         string
	CC             string
	Clang          string
	WASMLD         string
	AVRGCC         string
	SimAVR         string
	RustC          string
}

// BuildTargetReducer verifies one artifact's exact source and prepares a
// launcher that executes that generated implementation. It never removes or
// overwrites a launcher input or output.
func BuildTargetReducer(ctx context.Context, store Store, artifactCID cid.Cid, options TargetLauncherOptions) (TargetReducer, error) {
	if store == nil || !artifactCID.Defined() || options.Directory == "" {
		return nil, fmt.Errorf("store, artifact, and launcher directory are required")
	}
	artifact, err := ResolveRoleTargetArtifact(ctx, store, artifactCID)
	if err != nil {
		return nil, err
	}
	builtins, err := TargetCIDs()
	if err != nil {
		return nil, err
	}
	moduleArtifact, err := resolveWASMModuleForABI(ctx, store, artifactCID, builtins.Step)
	if err != nil {
		return nil, err
	}
	if moduleArtifact != nil {
		moduleBytes, err := readExact(ctx, store, moduleArtifact.Module)
		if err != nil {
			return nil, err
		}
		return instantiateWASMTargetReducer(ctx, moduleBytes)
	}
	source, err := readExact(ctx, store, artifact.Source)
	if err != nil {
		return nil, err
	}
	directory := filepath.Join(options.Directory, artifact.CID.String())
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, err
	}
	switch {
	case artifact.Backend.Equals(builtins.GoSource) && artifact.Target.Equals(builtins.GoPortable):
		return buildGoTargetReducer(ctx, source, directory, options)
	case artifact.Backend.Equals(builtins.RustSource) && artifact.Target.Equals(builtins.NativeRust):
		return buildRustTargetReducer(ctx, source, directory, options)
	case artifact.Backend.Equals(builtins.BrowserJS) && artifact.Target.Equals(builtins.BrowserES2022):
		return buildBrowserTargetReducer(source, directory, options)
	case artifact.Backend.Equals(builtins.FreestandingC):
		return buildCTargetReducer(ctx, source, artifact.Target, builtins, directory, options)
	default:
		return nil, fmt.Errorf("artifact uses an unsupported launcher backend or target")
	}
}

func buildRustTargetReducer(ctx context.Context, source []byte, directory string, options TargetLauncherOptions) (TargetReducer, error) {
	rustc, err := launcherCommand(options.RustC, "rustc")
	if err != nil {
		return nil, err
	}
	if err := writeExactLauncherFile(filepath.Join(directory, "role.rs"), source); err != nil {
		return nil, err
	}
	if err := writeExactLauncherFile(filepath.Join(directory, "runner.rs"), rustTargetRunnerSource); err != nil {
		return nil, err
	}
	executable := filepath.Join(directory, "grid-target-runner")
	if _, err := os.Stat(executable); err == nil {
		return nil, fmt.Errorf("refusing to overwrite target launcher %s", executable)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	command := exec.CommandContext(
		ctx, rustc, "--edition=2021", "-C", "opt-level=2", "-C", "debuginfo=0",
		"--crate-name", "grid_target_runner", "runner.rs", "-o", executable,
	)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build generated Rust target: %w\n%s", err, output)
	}
	return &commandTargetReducer{command: executable, dir: directory}, nil
}

type commandTargetReducer struct {
	command string
	args    []string
	dir     string
}

func (reducer *commandTargetReducer) ReduceTarget(ctx context.Context, request targetwire.Request) (targetwire.Result, error) {
	encoded, err := targetwire.MarshalRequest(request)
	if err != nil {
		return targetwire.Result{}, err
	}
	output, err := reducer.runWire(ctx, encoded)
	if err != nil {
		return targetwire.Result{}, err
	}
	return targetwire.UnmarshalResult(output)
}

func (reducer *commandTargetReducer) runWire(ctx context.Context, request []byte) ([]byte, error) {
	command := exec.CommandContext(ctx, reducer.command, reducer.args...)
	command.Dir = reducer.dir
	command.Stdin = bytes.NewReader(request)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("target command %s: %w: %s", reducer.command, err, strings.TrimSpace(stderr.String()))
	}
	if stderr.Len() != 0 {
		return nil, fmt.Errorf("target command wrote stderr: %s", strings.TrimSpace(stderr.String()))
	}
	return append([]byte(nil), stdout.Bytes()...), nil
}

func buildGoTargetReducer(ctx context.Context, source []byte, directory string, options TargetLauncherOptions) (TargetReducer, error) {
	goCommand, err := launcherCommand(options.Go, "go")
	if err != nil {
		return nil, err
	}
	root := options.RepositoryRoot
	if root == "" {
		root, err = findGoModuleRoot()
		if err != nil {
			return nil, err
		}
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{
		filepath.Join("gridrole", "role.go"):      source,
		filepath.Join("cmd", "runner", "main.go"): goTargetRunnerSource,
		"go.mod": []byte("module gridtarget.local\n\ngo 1.25.7\n\nrequire github.com/promisegrid/gridspec v0.0.0\n\nreplace github.com/promisegrid/gridspec => " + strconv.Quote(root) + "\n"),
	}
	for name, data := range files {
		if err := writeExactLauncherFile(filepath.Join(directory, name), data); err != nil {
			return nil, err
		}
	}
	executable := filepath.Join(directory, "grid-target-runner")
	if _, err := os.Stat(executable); err == nil {
		return nil, fmt.Errorf("refusing to overwrite target launcher %s", executable)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	command := exec.CommandContext(ctx, goCommand, "build", "-buildvcs=false", "-trimpath", "-o", executable, "./cmd/runner")
	command.Dir = directory
	command.Env = append(os.Environ(), "GOWORK=off")
	if output, err := command.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build generated Go target: %w\n%s", err, output)
	}
	return &commandTargetReducer{command: executable, dir: directory}, nil
}

type browserTargetReducer struct {
	chrome    string
	directory string
	mutex     sync.Mutex
	serial    uint64
}

func buildBrowserTargetReducer(source []byte, directory string, options TargetLauncherOptions) (TargetReducer, error) {
	chrome, err := launcherCommand(options.Chrome, "google-chrome")
	if err != nil {
		return nil, err
	}
	if err := writeExactLauncherFile(filepath.Join(directory, "role.mjs"), source); err != nil {
		return nil, err
	}
	if err := writeExactLauncherFile(filepath.Join(directory, "browser-runner.mjs"), browserTargetRunnerSource); err != nil {
		return nil, err
	}
	return &browserTargetReducer{chrome: chrome, directory: directory}, nil
}

func (reducer *browserTargetReducer) ReduceTarget(ctx context.Context, request targetwire.Request) (targetwire.Result, error) {
	encoded, err := targetwire.MarshalRequest(request)
	if err != nil {
		return targetwire.Result{}, err
	}
	reducer.mutex.Lock()
	defer reducer.mutex.Unlock()
	reducer.serial++
	name := fmt.Sprintf("step-%06d", reducer.serial)
	htmlPath := filepath.Join(reducer.directory, name+".html")
	html := []byte("<!doctype html><meta charset=\"utf-8\">" +
		"<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; script-src 'self' 'unsafe-inline'; connect-src 'none'\">" +
		"<body>pending<script type=\"module\">\n" +
		"try {\n" +
		"const deny=name=>()=>{throw new Error(name+' is unavailable to a generated reducer')};\n" +
		"for(const name of ['fetch','XMLHttpRequest','WebSocket','EventSource','Worker','SharedWorker','RTCPeerConnection','Date'])" +
		"Object.defineProperty(globalThis,name,{value:deny(name),writable:false,configurable:false});\n" +
		"Object.defineProperty(Math,'random',{value:deny('Math.random'),writable:false,configurable:false});\n" +
		"Object.defineProperty(globalThis,'crypto',{value:undefined,writable:false,configurable:false});\n" +
		"Object.defineProperty(globalThis,'performance',{value:undefined,writable:false,configurable:false});\n" +
		"const {runTargetStep}=await import('./browser-runner.mjs');\n" +
		"const hex='" + hex.EncodeToString(encoded) + "';\n" +
		"const input=Uint8Array.from(hex.match(/../g) ?? [], value=>parseInt(value,16));\n" +
		"const output=runTargetStep(input);\n" +
		"document.body.textContent='GRID'+'RESULT:'+Array.from(output, value=>value.toString(16).padStart(2,'0')).join('');\n" +
		"} catch (error) { document.body.textContent='GRID'+'ERROR:'+String(error?.stack ?? error); }\n" +
		"</script>")
	if err := writeExactLauncherFile(htmlPath, html); err != nil {
		return targetwire.Result{}, err
	}
	profile := filepath.Join(reducer.directory, name+"-chrome")
	fileURL := (&url.URL{Scheme: "file", Path: htmlPath}).String()
	command := exec.CommandContext(
		ctx, reducer.chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--disable-crash-reporter",
		"--allow-file-access-from-files", "--virtual-time-budget=5000", "--dump-dom",
		"--user-data-dir="+profile, fileURL,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		return targetwire.Result{}, fmt.Errorf("run browser target: %w\n%s", err, output)
	}
	if marker := []byte("GRIDERROR:"); bytes.Contains(output, marker) {
		return targetwire.Result{}, fmt.Errorf("browser target failed: %s", output[bytes.Index(output, marker)+len(marker):])
	}
	marker := []byte("GRIDRESULT:")
	start := bytes.Index(output, marker)
	if start < 0 {
		return targetwire.Result{}, fmt.Errorf("browser target produced no result: %s", output)
	}
	start += len(marker)
	end := start
	for end < len(output) && ((output[end] >= '0' && output[end] <= '9') || (output[end] >= 'a' && output[end] <= 'f')) {
		end++
	}
	decoded := make([]byte, hex.DecodedLen(end-start))
	count, decodeErr := hex.Decode(decoded, output[start:end])
	if decodeErr != nil {
		return targetwire.Result{}, fmt.Errorf("decode browser target result: %w", decodeErr)
	}
	return targetwire.UnmarshalResult(decoded[:count])
}

func launcherCommand(configured, fallback string) (string, error) {
	if configured != "" {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("target launcher command %q is unavailable", configured)
		}
		return path, nil
	}
	path, err := exec.LookPath(fallback)
	if err != nil {
		return "", fmt.Errorf("target launcher requires %s", fallback)
	}
	return path, nil
}

func writeExactLauncherFile(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil {
		if !bytes.Equal(existing, data) {
			return fmt.Errorf("refusing to overwrite target launcher file %s", path)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func findGoModuleRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if info, statErr := os.Stat(filepath.Join(directory, "go.mod")); statErr == nil && info.Mode().IsRegular() {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", fmt.Errorf("cannot find repository go.mod")
		}
		directory = parent
	}
}

func buildCTargetReducer(ctx context.Context, source []byte, target cid.Cid, builtins TargetBuiltins, directory string, options TargetLauncherOptions) (TargetReducer, error) {
	if err := writeExactLauncherFile(filepath.Join(directory, "role.c"), source); err != nil {
		return nil, err
	}
	if err := writeExactLauncherFile(filepath.Join(directory, "runner.c"), cTargetRunnerSource); err != nil {
		return nil, err
	}
	switch {
	case target.Equals(builtins.NativeC11):
		return buildNativeCTargetReducer(ctx, directory, options)
	case target.Equals(builtins.WASM32):
		return buildWASMTargetReducer(ctx, directory, options)
	case target.Equals(builtins.AVR):
		return buildAVRTargetReducer(directory, options)
	default:
		return nil, fmt.Errorf("unsupported freestanding C target")
	}
}

func buildNativeCTargetReducer(ctx context.Context, directory string, options TargetLauncherOptions) (TargetReducer, error) {
	cc, err := launcherCommand(options.CC, "cc")
	if err != nil {
		return nil, err
	}
	executable := filepath.Join(directory, "grid-target-runner")
	if _, err := os.Stat(executable); err == nil {
		return nil, fmt.Errorf("refusing to overwrite target launcher %s", executable)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	command := exec.CommandContext(
		ctx, cc, "-std=c11", "-O2", "-Wall", "-Wextra", "-Werror", "-Wno-unused-function",
		"-ffunction-sections", "-fdata-sections", "-Wl,--gc-sections", "runner.c", "-o", executable,
	)
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build generated native C target: %w\n%s", err, output)
	}
	return &commandTargetReducer{command: executable, dir: directory}, nil
}

type wasmTargetReducer struct {
	runtime  wazero.Runtime
	module   api.Module
	request  api.Function
	response api.Function
	capacity api.Function
	run      api.Function
	mutex    sync.Mutex
}

func buildWASMTargetReducer(ctx context.Context, directory string, options TargetLauncherOptions) (TargetReducer, error) {
	clang, err := launcherCommand(options.Clang, "clang")
	if err != nil {
		return nil, err
	}
	linker := options.WASMLD
	if linker == "" {
		linker, err = findWASMLinkerCommand()
	} else {
		linker, err = launcherCommand(linker, linker)
	}
	if err != nil {
		return nil, err
	}
	object := filepath.Join(directory, "runner.o")
	modulePath := filepath.Join(directory, "grid-target-runner.wasm")
	for _, output := range []string{object, modulePath} {
		if _, statErr := os.Stat(output); statErr == nil {
			return nil, fmt.Errorf("refusing to overwrite target launcher %s", output)
		} else if !os.IsNotExist(statErr) {
			return nil, statErr
		}
	}
	compile := exec.CommandContext(
		ctx, clang, "--target=wasm32", "-std=c11", "-O2", "-nostdlib", "-ffreestanding",
		"-DGRID_RUNNER_WASM=1", "-Wall", "-Wextra", "-Werror", "-Wno-unused-function",
		"-ffunction-sections", "-fdata-sections", "-c", "runner.c", "-o", object,
	)
	compile.Dir = directory
	if output, err := compile.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("compile generated WebAssembly target: %w\n%s", err, output)
	}
	link := exec.CommandContext(
		ctx, linker, "--no-entry", "--gc-sections", "--initial-memory=262144", "--max-memory=262144",
		"--export=grid_request_pointer", "--export=grid_response_pointer", "--export=grid_wire_capacity",
		"--export=grid_run_request", object, "-o", modulePath,
	)
	link.Dir = directory
	if output, err := link.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("link generated WebAssembly target: %w\n%s", err, output)
	}
	moduleBytes, err := os.ReadFile(modulePath)
	if err != nil {
		return nil, err
	}
	return instantiateWASMTargetReducer(ctx, moduleBytes)
}

func instantiateWASMTargetReducer(ctx context.Context, moduleBytes []byte) (TargetReducer, error) {
	runtime := wazero.NewRuntime(ctx)
	compiled, err := runtime.CompileModule(ctx, moduleBytes)
	if err != nil {
		_ = runtime.Close(ctx)
		return nil, fmt.Errorf("compile no-WASI module: %w", err)
	}
	module, err := runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig())
	if err != nil {
		_ = compiled.Close(ctx)
		_ = runtime.Close(ctx)
		return nil, fmt.Errorf("instantiate no-WASI module: %w", err)
	}
	reducer := &wasmTargetReducer{
		runtime: runtime, module: module,
		request: module.ExportedFunction("grid_request_pointer"), response: module.ExportedFunction("grid_response_pointer"),
		capacity: module.ExportedFunction("grid_wire_capacity"), run: module.ExportedFunction("grid_run_request"),
	}
	if reducer.request == nil || reducer.response == nil || reducer.capacity == nil || reducer.run == nil || module.Memory() == nil {
		_ = runtime.Close(ctx)
		return nil, fmt.Errorf("no-WASI target lacks the required memory interface")
	}
	return reducer, nil
}

func (reducer *wasmTargetReducer) ReduceTarget(ctx context.Context, request targetwire.Request) (targetwire.Result, error) {
	encoded, err := targetwire.MarshalRequest(request)
	if err != nil {
		return targetwire.Result{}, err
	}
	reducer.mutex.Lock()
	defer reducer.mutex.Unlock()
	capacityResult, err := reducer.capacity.Call(ctx)
	if err != nil || len(capacityResult) != 1 {
		return targetwire.Result{}, fmt.Errorf("read WebAssembly target capacity: %w", err)
	}
	if uint64(len(encoded)) > capacityResult[0] {
		return targetwire.Result{}, fmt.Errorf("target request exceeds WebAssembly launcher capacity")
	}
	requestResult, err := reducer.request.Call(ctx)
	if err != nil || len(requestResult) != 1 {
		return targetwire.Result{}, fmt.Errorf("read WebAssembly request pointer: %w", err)
	}
	if !reducer.module.Memory().Write(uint32(requestResult[0]), encoded) {
		return targetwire.Result{}, fmt.Errorf("write WebAssembly target request")
	}
	runResult, err := reducer.run.Call(ctx, uint64(len(encoded)))
	if err != nil || len(runResult) != 1 || runResult[0] == 0 {
		return targetwire.Result{}, fmt.Errorf("execute WebAssembly target: %w", err)
	}
	responseResult, err := reducer.response.Call(ctx)
	if err != nil || len(responseResult) != 1 {
		return targetwire.Result{}, fmt.Errorf("read WebAssembly response pointer: %w", err)
	}
	response, ok := reducer.module.Memory().Read(uint32(responseResult[0]), uint32(runResult[0]))
	if !ok {
		return targetwire.Result{}, fmt.Errorf("read WebAssembly target response")
	}
	return targetwire.UnmarshalResult(append([]byte(nil), response...))
}

type avrTargetReducer struct {
	directory string
	avrGCC    string
	simAVR    string
	mutex     sync.Mutex
	serial    uint64
}

type synchronizedBuffer struct {
	mutex sync.Mutex
	bytes.Buffer
}

func (buffer *synchronizedBuffer) Write(data []byte) (int, error) {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	return buffer.Buffer.Write(data)
}

func (buffer *synchronizedBuffer) snapshot() []byte {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	return append([]byte(nil), buffer.Buffer.Bytes()...)
}

func buildAVRTargetReducer(directory string, options TargetLauncherOptions) (TargetReducer, error) {
	avrGCC, err := launcherCommand(options.AVRGCC, "avr-gcc")
	if err != nil {
		return nil, err
	}
	simAVR, err := launcherCommand(options.SimAVR, "simavr")
	if err != nil {
		return nil, err
	}
	return &avrTargetReducer{directory: directory, avrGCC: avrGCC, simAVR: simAVR}, nil
}

func (reducer *avrTargetReducer) ReduceTarget(ctx context.Context, request targetwire.Request) (targetwire.Result, error) {
	encoded, err := targetwire.MarshalRequest(request)
	if err != nil {
		return targetwire.Result{}, err
	}
	reducer.mutex.Lock()
	defer reducer.mutex.Unlock()
	reducer.serial++
	stepDirectory := filepath.Join(reducer.directory, fmt.Sprintf("step-%06d", reducer.serial))
	if err := os.MkdirAll(stepDirectory, 0o755); err != nil {
		return targetwire.Result{}, err
	}
	roleSource, err := os.ReadFile(filepath.Join(reducer.directory, "role.c"))
	if err != nil {
		return targetwire.Result{}, err
	}
	for name, data := range map[string][]byte{"role.c": roleSource, "runner.c": cTargetRunnerSource} {
		if err := writeExactLauncherFile(filepath.Join(stepDirectory, name), data); err != nil {
			return targetwire.Result{}, err
		}
	}
	var include strings.Builder
	include.WriteString("static const uint8_t grid_embedded_request[] PROGMEM = {")
	for index, value := range encoded {
		if index%16 == 0 {
			include.WriteString("\n  ")
		}
		_, _ = fmt.Fprintf(&include, "0x%02x,", value)
	}
	include.WriteString("\n};\n#define GRID_EMBEDDED_REQUEST_LENGTH (sizeof(grid_embedded_request))\n")
	if err := writeExactLauncherFile(filepath.Join(stepDirectory, "avr-request.inc"), []byte(include.String())); err != nil {
		return targetwire.Result{}, err
	}
	firmware := filepath.Join(stepDirectory, "grid-target-runner.elf")
	compile := exec.CommandContext(
		ctx, reducer.avrGCC, "-mmcu=atmega328p", "-DF_CPU=16000000UL", "-DGRID_RUNNER_AVR=1",
		"-DGRID_STATE_CAPACITY=8", "-DGRID_STACK_CAPACITY=4", "-DGRID_STRING_CAPACITY=288",
		"-std=c11", "-O2", "-ffreestanding", "-ffunction-sections", "-fdata-sections",
		"-Wall", "-Wextra", "-Werror", "-Wno-unused-function", "-Wl,--gc-sections", "runner.c", "-o", firmware,
	)
	compile.Dir = stepDirectory
	if output, err := compile.CombinedOutput(); err != nil {
		return targetwire.Result{}, fmt.Errorf("build generated AVR target: %w\n%s", err, output)
	}
	runContext, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	run := exec.CommandContext(runContext, reducer.simAVR, "-m", "atmega328p", "-f", "16000000", firmware)
	output := new(synchronizedBuffer)
	run.Stdout, run.Stderr = output, output
	if err := run.Start(); err != nil {
		return targetwire.Result{}, fmt.Errorf("start generated AVR target: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- run.Wait() }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if result, decodeErr := decodeAVRTargetOutput(output.snapshot()); decodeErr == nil {
			_ = run.Process.Kill()
			<-done
			return result, nil
		}
		select {
		case runErr := <-done:
			bytes := output.snapshot()
			result, decodeErr := decodeAVRTargetOutput(bytes)
			if decodeErr == nil {
				return result, nil
			}
			return targetwire.Result{}, fmt.Errorf("run generated AVR target: %w: %v\n%s", runErr, decodeErr, bytes)
		case <-runContext.Done():
			runErr := <-done
			bytes := output.snapshot()
			result, decodeErr := decodeAVRTargetOutput(bytes)
			if decodeErr == nil {
				return result, nil
			}
			return targetwire.Result{}, fmt.Errorf("run generated AVR target: %w: %v\n%s", runErr, decodeErr, bytes)
		case <-ticker.C:
		}
	}
}

func decodeAVRTargetOutput(output []byte) (targetwire.Result, error) {
	marker := []byte("GRIDHEX:")
	var responseHex []byte
	for offset := 0; ; {
		found := bytes.Index(output[offset:], marker)
		if found < 0 {
			break
		}
		start := offset + found + len(marker)
		end := start
		for end < len(output) && ((output[end] >= '0' && output[end] <= '9') || (output[end] >= 'a' && output[end] <= 'f')) {
			end++
		}
		if end > start {
			responseHex = append(responseHex, output[start:end]...)
		}
		offset = end
	}
	if len(responseHex) == 0 {
		return targetwire.Result{}, fmt.Errorf("AVR target produced no result")
	}
	decoded := make([]byte, hex.DecodedLen(len(responseHex)))
	count, err := hex.Decode(decoded, responseHex)
	if err != nil {
		return targetwire.Result{}, fmt.Errorf("decode AVR target response %q: %w", responseHex, err)
	}
	return targetwire.UnmarshalResult(decoded[:count])
}

func findWASMLinkerCommand() (string, error) {
	if path, err := exec.LookPath("wasm-ld"); err == nil {
		return path, nil
	}
	rustc, err := exec.LookPath("rustc")
	if err == nil {
		output, commandErr := exec.Command(rustc, "--print", "target-libdir").Output()
		if commandErr == nil {
			path := filepath.Clean(filepath.Join(strings.TrimSpace(string(output)), "..", "bin", "gcc-ld", "wasm-ld"))
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("target launcher requires wasm-ld")
}
