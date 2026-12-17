//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
)

const toolSummaryExtension = `export default function (pi) {
  const line = (text) => ({ render: (width) => [text + " w=" + width] });
  pi.registerToolSummary("bash", {
    elapsed: { separator: " · ", color: "muted" },
    render(args, result, _theme, context) {
      context.state.runs = (context.state.runs ?? 0) + 1;
      const text = result ? result.content.map((block) => block.text).join("|") : "none";
      return line("$ " + args.command + " result=" + text + " runs=" + context.state.runs);
    },
  });
  pi.registerToolSummary("throwing", { render() { throw new Error("summary failed"); } });
}
`

// A Node extension's tool summary runs in its process through the renderer proxy: the host learns the tool and the elapsed style
// from the register frame, the summary keeps one state per card, receives the result once there is one, and a summary that throws
// draws nothing, which leaves the card's full presentation in place.
func TestNodeToolSummaryRunsInTheExtensionProcess(t *testing.T) {
	nodeCellRequireNode(t)
	entry := filepath.Join(t.TempDir(), "summaries.mjs")
	if err := os.WriteFile(entry, []byte(toolSummaryExtension), 0o644); err != nil {
		t.Fatal(err)
	}
	host := NewHost(t.TempDir())
	t.Cleanup(func() { host.Shutdown("test done") })
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	loaded, errs := host.LoadAll(ctx, []ExtConfig{{Name: "summaries", Source: entry, Enabled: true}})
	if len(errs) != 0 || len(loaded) != 1 {
		t.Fatalf("load: %v", errs)
	}
	bash, ok := loaded[0].ToolSummaries["bash"]
	if !ok || bash.Render == nil || bash.Elapsed == nil || *bash.Elapsed != (extension.ToolSummaryElapsed{Separator: " · ", Color: "muted"}) {
		t.Fatalf("bash summary = %+v, want a renderer with the declared elapsed style", bash)
	}

	args := json.RawMessage(`{"command":"sleep 40"}`)
	renderContext := extension.ToolRenderContext{Args: args, ToolCallID: "call-1", Card: "summary-card", IsPartial: true, Invalidate: func() {}}
	row := bash.Render(args, nil, nil, renderContext).(*toolRenderProxy)
	frames := make(chan struct{}, 8)
	row.NotifyFrames(func() { frames <- struct{}{} })
	waitForLines(t, row, 40, "$ sleep 40 result=none runs=1 w=40")
	select {
	case <-frames:
	case <-time.After(5 * time.Second):
		t.Fatal("the proxy did not tell the card of its new frame")
	}

	result := agent.AgentToolResult{Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "done"}}}
	renderContext.IsPartial, renderContext.LastComponent = false, row
	if again := bash.Render(args, &result, nil, renderContext); again != row {
		t.Fatal("the summary with its last component returned a new proxy")
	}
	waitForLines(t, row, 40, "$ sleep 40 result=done runs=2 w=40")

	throwing := loaded[0].ToolSummaries["throwing"]
	failed := throwing.Render(args, nil, nil, extension.ToolRenderContext{Args: args, Card: "throwing-card", Invalidate: func() {}}).(*toolRenderProxy)
	deadline := time.Now().Add(10 * time.Second)
	for {
		failed.Render(40)
		failed.mu.Lock()
		done := failed.failed
		failed.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the throwing summary never reported its failure")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if lines := failed.Render(40); len(lines) != 0 {
		t.Fatalf("a throwing summary drew %q, want no rows", lines)
	}
}
