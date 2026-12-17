package factoryload_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/factoryload"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/tui"
)

// pig fork (F001): a summary registered while loading reaches the runner, in extension load order, and a registration after loading
// is refused, since cards read the summaries without a lock.
func TestFactoryRegistersToolSummariesWhileLoadingOnly(t *testing.T) {
	render := func(text string) extension.ToolSummaryRenderFunc {
		return func(json.RawMessage, *extension.AgentToolResult, extension.Theme, extension.ToolRenderContext) extension.Component {
			return tui.NewText(text)
		}
	}
	runtime := extension.CreateExtensionRuntime()
	var api extension.API
	load := func(name, text string) extension.Extension {
		loaded, err := factoryload.LoadExtensionFromFactory(func(pi extension.API) error {
			api = pi
			pi.RegisterToolSummary("bash", extension.ToolSummary{Render: render(text)})
			return nil
		}, t.TempDir(), extension.CreateEventBus(), runtime, name)
		if err != nil {
			t.Fatal(err)
		}
		return loaded
	}
	first, second := load("first.go", "first"), load("second.go", "second")
	summary, ok := inproc.NewRunner([]extension.Extension{first, second}, t.TempDir(), runtime).ToolSummary("bash")
	if !ok {
		t.Fatal("a summary registered while loading did not reach the runner")
	}
	if got := summary.Render(nil, nil, nil, extension.ToolRenderContext{}).Render(20); len(got) == 0 || strings.TrimRight(got[0], " ") != "first" {
		t.Fatalf("summary rows = %q, want the first extension's", got)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a registration after loading was accepted")
		}
	}()
	api.RegisterToolSummary("bash", extension.ToolSummary{Render: render("late")})
}
