package gridmachine

import (
	"context"
	"testing"

	"github.com/promisegrid/gridspec/cas"
)

func TestMaintainedLibgridAndServicesCompileFromGridasm(t *testing.T) {
	sources, err := BootstrapLibgridSources(context.Background(), cas.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	if sources.Node.Name != "libgrid.node" || len(sources.Services) != 5 {
		t.Fatalf("sources = %#v", sources)
	}
	inspection, err := CompileServiceBehavior(sources.Services["service.inspection"])
	if err != nil {
		t.Fatal(err)
	}
	rule, found := inspection.Rule("inspect")
	if !found || len(rule.Statuses) != 2 || rule.Statuses[0] != SideEffectFailed || rule.Statuses[1] != SideEffectSuccess {
		t.Fatalf("inspection rule = %#v", rule)
	}
	carrier, err := CompileServiceBehavior(sources.Services["service.carrier-b"])
	if err != nil {
		t.Fatal(err)
	}
	quote, found := carrier.Rule("carrier-b-quote")
	if !found || quote.Payload.Kind != ValueInt || quote.Payload.Int != 15 {
		t.Fatalf("carrier B quote = %#v", quote)
	}
	delivery, found := carrier.Rule("carrier-b-deliver")
	if !found || delivery.Statuses[0] != SideEffectUnknown {
		t.Fatalf("carrier B delivery = %#v", delivery)
	}
}
