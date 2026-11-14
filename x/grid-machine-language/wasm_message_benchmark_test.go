package gridmachine

import (
	"context"
	"fmt"
	"testing"
)

// BenchmarkTargetStepV1Validation measures checked CAS retrieval plus module
// compilation, import inspection, fixed-memory inspection, instantiation, and
// instruction-cost validation. It intentionally measures the complete cold
// validation boundary rather than only wazero's binary decoder.
func BenchmarkTargetStepV1Validation(b *testing.B) {
	fixture := buildTargetStepV1Fixture(b)
	host := benchmarkTargetStepV1Host(b, fixture)
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		if _, code := host.validateWASM(context.Background(), fixture.application.Module, fixture.protocols.ABI); code != "" {
			b.Fatalf("validation failed: %s", code)
		}
	}
}

// BenchmarkTargetStepV1Instantiation includes validation because the v3
// primitive deliberately refuses to instantiate bytes that have not just
// passed the selected ABI checks. Each measured instance is then disposed.
func BenchmarkTargetStepV1Instantiation(b *testing.B) {
	fixture := buildTargetStepV1Fixture(b)
	host := benchmarkTargetStepV1Host(b, fixture)
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		handle, code := host.instantiateWASM(context.Background(), fixture.application.Module, fixture.protocols.ABI)
		if code != "" {
			b.Fatalf("instantiate failed: %s", code)
		}
		if code := host.disposeWASM(context.Background(), handle); code != "" {
			b.Fatalf("dispose failed: %s", code)
		}
	}
}

// BenchmarkTargetStepV1WarmInvocation keeps one already validated instance
// alive to isolate pointer calls, memory copies, execution, and result checks.
// Durable workflow execution does not rely on this optimization.
func BenchmarkTargetStepV1WarmInvocation(b *testing.B) {
	fixture := buildTargetStepV1Fixture(b)
	host := benchmarkTargetStepV1Host(b, fixture)
	handle, code := host.instantiateWASM(context.Background(), fixture.application.Module, fixture.protocols.ABI)
	if code != "" {
		b.Fatalf("instantiate failed: %s", code)
	}
	b.Cleanup(func() {
		if code := host.disposeWASM(context.Background(), handle); code != "" && code != "stale-handle" {
			b.Errorf("dispose benchmark instance: %s", code)
		}
	})
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		if _, code := host.invokeWASM(context.Background(), handle, fixture.applicationRequest, fixture.limits); code != "" {
			b.Fatalf("warm invocation failed: %s", code)
		}
	}
	b.ReportMetric(float64(len(fixture.applicationRequest)+len(fixture.applicationResult)), "copied_bytes/op")
}

// BenchmarkTargetStepV1ApplicationKernelExchange measures one complete
// two-provider kernel dispatch: fresh kernel call, generic application call,
// fresh kernel result call, receipt creation, and zero retained instances.
func BenchmarkTargetStepV1ApplicationKernelExchange(b *testing.B) {
	fixture := buildTargetStepV1Fixture(b)
	host := benchmarkTargetStepV1Host(b, fixture)
	session := TargetStepV1Session{
		Store: fixture.store, Host: host, KernelArtifact: fixture.kernel.Artifact,
		SuspensionProtocol: fixture.suspensionPolicy, Limits: fixture.limits,
		MaxKernelInvocations: 8,
	}
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		result, err := session.Run(context.Background(), fixture.providerAStart)
		if err != nil {
			b.Fatal(err)
		}
		if result.Suspended {
			b.Fatal("provider A benchmark unexpectedly suspended")
		}
	}
}

// BenchmarkGridPrimitiveV3KernelHostExchange measures one already encoded
// Grid-blind SHA-256 request and its canonical response. This is the smallest
// representative kernel-to-native-host message exchange in the v3 ABI.
func BenchmarkGridPrimitiveV3KernelHostExchange(b *testing.B) {
	fixture := buildTargetStepV1Fixture(b)
	host := benchmarkTargetStepV1Host(b, fixture)
	request, _, err := EncodeGridPrimitiveV3Request(GridPrimitiveV3Request{
		Operation: GridPrimitiveV3SHA256, Arguments: [][]byte{[]byte("benchmark payload")},
		Limits: fixture.limits,
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		if _, err := host.Execute(context.Background(), request); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTargetStepV1Copying reports explicit request-plus-response byte
// counts for several payload sizes while exercising the actual module memory
// boundary. The module and all messages are built before timing starts.
func BenchmarkTargetStepV1Copying(b *testing.B) {
	fixture := buildTargetStepV1Fixture(b)
	ctx := context.Background()
	protocol := putTargetStepV1TestProtocol(b, ctx, fixture.store, "grid-native-wasm/copy-benchmark/v1")
	source, err := LoadTargetStepV1ModuleArtifact(ctx, fixture.store, fixture.application.Artifact)
	if err != nil {
		b.Fatal(err)
	}
	type benchmarkMapping struct {
		name     string
		request  []byte
		response []byte
	}
	mappings := make([]benchmarkMapping, 0, 3)
	buildMappings := make([]TargetStepV1Mapping, 0, 3)
	for _, size := range []int{64, 4096, 32768} {
		request := targetStepV1TestMessage(b, protocol, string(make([]byte, size)))
		response := targetStepV1TestMessage(b, protocol, string(make([]byte, size/2)))
		mappings = append(mappings, benchmarkMapping{
			name: fmt.Sprintf("%d_bytes", size), request: request, response: response,
		})
		buildMappings = append(buildMappings, TargetStepV1Mapping{
			Request: request, Response: response, Source: source.Source,
			Symbol: fmt.Sprintf("copy-%d", size), Line: uint64(size),
		})
	}
	module, err := BuildTargetStepV1Module(ctx, fixture.store, TargetStepV1BuildRequest{
		Kind: TargetStepV1Application, Source: source.Source, Mappings: buildMappings,
	}, fixture.assembler)
	if err != nil {
		b.Fatal(err)
	}
	for _, mapping := range mappings {
		mapping := mapping
		b.Run(mapping.name, func(b *testing.B) {
			host := benchmarkTargetStepV1Host(b, fixture)
			handle, code := host.instantiateWASM(ctx, module.Module, fixture.protocols.ABI)
			if code != "" {
				b.Fatalf("instantiate failed: %s", code)
			}
			b.Cleanup(func() {
				if code := host.disposeWASM(context.Background(), handle); code != "" && code != "stale-handle" {
					b.Errorf("dispose benchmark instance: %s", code)
				}
			})
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, code := host.invokeWASM(ctx, handle, mapping.request, fixture.limits); code != "" {
					b.Fatalf("copying invocation failed: %s", code)
				}
			}
			b.ReportMetric(float64(len(mapping.request)+len(mapping.response)), "copied_bytes/op")
		})
	}
}

// BenchmarkTargetStepV1RetainedInstanceMemory reports the exact fixed linear
// memory exposed by one live instance. Engine metadata and compiled-code cache
// memory are runtime-dependent and are deliberately not mislabeled here.
func BenchmarkTargetStepV1RetainedInstanceMemory(b *testing.B) {
	fixture := buildTargetStepV1Fixture(b)
	host := benchmarkTargetStepV1Host(b, fixture)
	handle, code := host.instantiateWASM(context.Background(), fixture.application.Module, fixture.protocols.ABI)
	if code != "" {
		b.Fatalf("instantiate failed: %s", code)
	}
	b.Cleanup(func() {
		if code := host.disposeWASM(context.Background(), handle); code != "" && code != "stale-handle" {
			b.Errorf("dispose benchmark instance: %s", code)
		}
	})
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		if stats := host.Stats(); stats.ActiveInstances != 1 {
			b.Fatalf("active instances = %d, want 1", stats.ActiveInstances)
		}
	}
	b.ReportMetric(float64(targetStepV1MemoryPages*65536), "linear_memory_bytes")
}

// benchmarkTargetStepV1Host gives every benchmark an isolated engine while
// preserving the shared disk CAS fixture and reporting cleanup failures.
func benchmarkTargetStepV1Host(b *testing.B, fixture targetStepV1Fixture) *GridPrimitiveV3Host {
	b.Helper()
	host, err := NewGridPrimitiveV3Host(context.Background(), fixture.store, nil, []byte("benchmark"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := host.Close(context.Background()); err != nil {
			b.Errorf("close benchmark host: %v", err)
		}
	})
	return host
}
