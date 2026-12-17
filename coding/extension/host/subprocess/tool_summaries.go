package subprocess

// pig fork (F001): the host side of pi.registerToolSummary for extensions in other processes. Pi has no equivalent.

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

// SetToolSummariesChangedFunc schedules a refresh of the affected cards after a process restart.
func (h *Host) SetToolSummariesChangedFunc(fn func([]string)) {
	h.toolSummariesChanged.Store(&fn)
}

// Even an unchanged declaration needs a new proxy because the old one draws through a closed connection.
func restartedSummaryNames(previous, built *extension.Extension) []string {
	before, after := previous.RegisteredToolSummaries(), built.RegisteredToolSummaries()
	names := slices.Collect(maps.Keys(before))
	for name := range after {
		if _, existed := before[name]; !existed {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (h *Host) notifyToolSummariesChanged(names []string) {
	if fn := h.toolSummariesChanged.Load(); len(names) > 0 && fn != nil && *fn != nil {
		(*fn)(names)
	}
}

// addToolSummaries gives ext the summaries the extension declared. Each draws through a renderer proxy in the "summary" phase, so a
// card never waits for the extension: it shows its full card until the first answer, and again when the renderer throws.
func (h *Host) addToolSummaries(me *managedExt, ext *extension.Extension, decls []ToolSummaryDecl) {
	for _, decl := range decls {
		if decl.Tool == "" {
			continue
		}
		if ext.ToolSummaries == nil {
			ext.ToolSummaries = make(map[string]extension.ToolSummary, len(decls))
		}
		ext.ToolSummaries[decl.Tool] = extension.ToolSummary{Render: h.makeToolSummaryRender(me, decl.Tool), Elapsed: decl.Elapsed}
	}
}

func (h *Host) makeToolSummaryRender(me *managedExt, toolName string) extension.ToolSummaryRenderFunc {
	return func(args json.RawMessage, result *extension.AgentToolResult, _ extension.Theme, context extension.ToolRenderContext) extension.Component {
		payload := RenderToolPayload{Args: args}
		if result != nil {
			payload.Result = renderToolResultPayload(*result)
		}
		return h.toolRenderProxyFor(me, toolName, "summary", context, payload)
	}
}
