package codingagent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/tui"
	"github.com/Pi-in-Go/PiG/tui/widthx"
)

// summaryReplay is a session with prose around a checklist → read → edit → write → bash sequence, one call per assistant message,
// as the Nucleus porting agent measured it.
func summaryReplay(t *testing.T) *InteractiveMode {
	t.Helper()
	calls := []ai.ToolCall{
		{ID: "c1", Name: "checklist", Arguments: ai.JsonObject{"title": "Update the plan"}},
		{ID: "c2", Name: "read", Arguments: ai.JsonObject{"path": "src/config.go"}},
		{ID: "c3", Name: "edit", Arguments: ai.JsonObject{"path": "src/config.go", "edits": []any{map[string]any{"oldText": "a", "newText": "b"}}}},
		{ID: "c4", Name: "write", Arguments: ai.JsonObject{"path": "src/config_test.go", "content": "package src\n"}},
		{ID: "c5", Name: "bash", Arguments: ai.JsonObject{"command": "go test ./..."}},
	}
	messages := []agent.AgentMessage{userMsg("question")}
	for i, call := range calls {
		var content []ai.AssistantContentBlock
		if i == 0 {
			content = append(content, ai.TextContent{Text: "PROSE-BEFORE"})
		}
		messages = append(messages, assistantMsg("", append(content, call)...), agent.AgentMessage{ToolResult: &agent.ToolResultMessage{
			Role: agent.RoleToolResult, ToolCallID: call.ID, ToolName: call.Name, Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "RESULT-" + call.Name}},
		}})
	}
	messages = append(messages, assistantMsg("", ai.TextContent{Text: "PROSE-AFTER"}))
	return resumeThinkingMode(t, false, messages...)
}

// summaryRunner holds the tools of the replay and, with summaries, an extension that draws each collapsed call as `<tool> <args>`.
func summaryRunner(t *testing.T, withSummaries bool) *inproc.Runner {
	tools := map[string]extension.RegisteredTool{"checklist": {Definition: extension.ToolDefinition{Name: "checklist"}}}
	for _, name := range []string{"read", "edit", "write", "bash"} {
		tools[name] = extension.RegisteredTool{Definition: withBuiltInRenderers(name, baseToolDefinition(name))}
	}
	// Another extension draws the checklist calls; expanding one must show its renderer.
	other := func(toolName string, next func() *extension.ToolRenderers) *extension.ToolRenderers {
		if toolName != "checklist" {
			return next()
		}
		return &extension.ToolRenderers{RenderCall: func(args json.RawMessage, _ extension.Theme, _ extension.ToolRenderContext) extension.Component {
			return tui.NewText("OTHER-RENDERER " + string(args))
		}}
	}
	extensions := []extension.Extension{{Name: "tools", Tools: tools, ToolRenderers: []extension.ToolRendererResolver{other}}}
	if withSummaries {
		summaries := map[string]extension.ToolSummary{}
		for name := range tools {
			summaries[name] = extension.ToolSummary{Render: func(args json.RawMessage, _ *extension.AgentToolResult, _ extension.Theme, _ extension.ToolRenderContext) extension.Component {
				return tui.NewText("SUMMARY " + name + " " + string(args))
			}}
		}
		extensions = append(extensions, extension.Extension{Name: "summaries", ToolSummaries: summaries})
	}
	return inproc.NewRunner(extensions, t.TempDir())
}

// groupRows returns the rows strictly between the two prose rows.
func groupRows(t *testing.T, m *InteractiveMode) []string {
	t.Helper()
	rows := strings.Split(renderedChat(m), "\n")
	start := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, "PROSE-BEFORE") })
	end := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, "PROSE-AFTER") })
	if start < 0 || end < start {
		t.Fatalf("prose rows missing from %q", rows)
	}
	group := rows[start+1 : end]
	for i := range group {
		group[i] = strings.TrimRight(widthx.StripAnsi(group[i]), " ")
	}
	return group
}

// A restored run of five calls takes one row each between the blank rows that separate it from the prose, expands one card at a
// time to the card PiG draws without summaries, and Ctrl+O expands all of them to exactly that transcript.
func TestToolSummariesCompactARestoredRunOfCalls(t *testing.T) {
	plain := summaryReplay(t)
	plain.newRunner = summaryRunner(t, false)
	plain.rebuildChatFromSession()
	baseline := groupRows(t, plain)

	m := summaryReplay(t)
	m.newRunner = summaryRunner(t, true)
	m.rebuildChatFromSession()
	group := groupRows(t, m)
	if len(group) != 7 || group[0] != "" || group[6] != "" {
		t.Fatalf("compact group = %q, want a blank row, five summary rows and a blank row", group)
	}
	for i, name := range []string{"checklist", "read", "edit", "write", "bash"} {
		if !strings.HasPrefix(group[i+1], "SUMMARY "+name+" {") {
			t.Fatalf("row %d = %q, want the %s summary", i+1, group[i+1], name)
		}
	}
	t.Logf("rows from the first to the last text row of the group: %d without summaries, %d with", len(baseline)-2, len(group)-2)

	// A click on the write row expands that card only, to the card drawn without summaries, and a click on that card collapses it.
	width := 80
	click := func(text string) {
		t.Helper()
		chat := m.chatContainer.Render(width)
		row := slices.IndexFunc(chat, func(line string) bool { return strings.Contains(stripANSITest(line), text) })
		if result := m.chatContainer.HandleMouse(tui.TuiMouseEvent{Type: tui.MouseClick, Button: tui.MouseButtonLeft, X: 3, Y: row, Width: width, Height: len(chat)}); result == nil || !result.Handled {
			t.Fatalf("a click on the row showing %q was not handled: %+v", text, result)
		}
	}
	click("SUMMARY write")
	plain.toolOrder[3].SetExpanded(true)
	before, card := toolCardRows(t, plain, 3)
	want := slices.Concat([]string{"", "SUMMARY checklist", "SUMMARY read", "SUMMARY edit"}, groupRows(t, plain)[before:before+card], []string{"", "SUMMARY bash", ""})
	if got := groupRows(t, m); !slices.EqualFunc(got, want, strings.HasPrefix) {
		t.Fatalf("group with the write card expanded = %q, want %q", got, want)
	}
	plain.toolOrder[3].SetExpanded(false)
	click("write src/config_test.go")
	if got := groupRows(t, m); !slices.Equal(got, group) {
		t.Fatalf("group collapsed again = %q, want %q", got, group)
	}

	plain.setAllToolsExpanded(true)
	m.setAllToolsExpanded(true)
	if got, want := renderedChat(m), renderedChat(plain); got != want || !strings.Contains(got, "OTHER-RENDERER") {
		t.Fatalf("Ctrl+O transcript with summaries:\n%s\nwant the transcript without them, with the other extension's renderer:\n%s", got, want)
	}
	m.setAllToolsExpanded(false)
	if got := groupRows(t, m); !slices.Equal(got, group) {
		t.Fatalf("group after Ctrl+O twice = %q, want %q", got, group)
	}
}

// toolCardRows returns where the i-th tool card of a transcript without summaries starts within groupRows, and how many rows it takes.
func toolCardRows(t *testing.T, m *InteractiveMode, i int) (start, rows int) {
	t.Helper()
	for _, card := range m.toolOrder[:i] {
		start += len(card.Render(80))
	}
	return start, len(m.toolOrder[i].Render(80))
}

// A summary registered by no extension leaves the card as it is, and one whose renderer panics shows the full card.
func TestToolSummaryFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		summary *extension.ToolSummary
	}{
		{"none", nil},
		{"panics", &extension.ToolSummary{Render: func(json.RawMessage, *extension.AgentToolResult, extension.Theme, extension.ToolRenderContext) extension.Component {
			panic("summary failed")
		}}},
		{"draw panics", &extension.ToolSummary{Render: func(json.RawMessage, *extension.AgentToolResult, extension.Theme, extension.ToolRenderContext) extension.Component {
			return linesComponent{render: func(int) []string { panic("draw failed") }}
		}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extensions := []extension.Extension{{Name: "tools", Tools: map[string]extension.RegisteredTool{"read": {Definition: withBuiltInRenderers("read", baseToolDefinition("read"))}}}}
			if tc.summary != nil {
				extensions[0].ToolSummaries = map[string]extension.ToolSummary{"read": *tc.summary}
			}
			call := ai.ToolCall{ID: "c1", Name: "read", Arguments: ai.JsonObject{"path": "a.go"}}
			m := resumeThinkingMode(t, false, userMsg("question"), assistantMsg("", call))
			m.newRunner = inproc.NewRunner(extensions, t.TempDir())
			m.rebuildChatFromSession()
			if got := renderedChat(m); !strings.Contains(got, "read a.go") {
				t.Fatalf("card = %q, want the full read card", got)
			}
		})
	}
}

func TestToolSummaryClickUsesLastPaintedRowUntilNextFrame(t *testing.T) {
	m := resumeThinkingMode(t, false)
	summary := extension.ToolSummary{Render: func(_ json.RawMessage, result *extension.AgentToolResult, _ extension.Theme, _ extension.ToolRenderContext) extension.Component {
		if result == nil {
			return nil
		}
		return tui.NewText("finished")
	}}
	m.newRunner = inproc.NewRunner([]extension.Extension{{Name: "summary", ToolSummaries: map[string]extension.ToolSummary{"read": summary}}}, t.TempDir())
	m.handleAgentEvent(agent.ToolExecutionStartEvent{ToolCallID: "read", ToolName: "read", Args: json.RawMessage(`{"path":"before.go"}`)})
	card := m.toolByID["read"]
	width := m.tuiInst.Width()
	drawn := card.Render(width)
	y := slices.IndexFunc(drawn, func(line string) bool { return strings.Contains(line, "before.go") })
	if y < 0 {
		t.Fatalf("missing fallback header: %q", drawn)
	}
	m.handleAgentEvent(agent.ToolExecutionEndEvent{ToolCallID: "read", ToolName: "read", Result: agent.AgentToolResult{Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "contents"}}}})
	click := tui.TuiMouseEvent{Type: tui.MouseClick, Button: tui.MouseButtonLeft, X: 3, Y: y, Width: width, Height: len(drawn)}
	if reply := card.HandleMouse(click); reply == nil || !reply.Handled || card.Collapsed {
		t.Fatalf("click on painted header at %d did not expand the result", y)
	}
}

func TestToolSummaryRestartRebindsSettledCards(t *testing.T) {
	m := summaryReplay(t)
	m.newRunner = summaryRunner(t, false)
	m.rebuildChatFromSession()
	plain := renderedChat(m)
	m.newRunner = summaryRunner(t, true)
	m.rebindToolSummaries("read")
	if got := renderedChat(m); !strings.Contains(got, "SUMMARY read") || strings.Contains(got, "SUMMARY edit") {
		t.Fatalf("refresh did not target just the read card: %q", got)
	}
	m.newRunner = summaryRunner(t, false)
	m.rebindToolSummaries("read")
	if got := renderedChat(m); got != plain {
		t.Fatalf("read card retained the old summary: %q", got)
	}
}

// The summary receives the call's result once it has one, and the live call's running time is drawn by the card from the
// execution start, not by the summary.
func TestToolSummaryReceivesTheResultAndTheHostTime(t *testing.T) {
	var results []*extension.AgentToolResult
	summary := extension.ToolSummary{
		Elapsed: &extension.ToolSummaryElapsed{Separator: " · "},
		Render: func(_ json.RawMessage, result *extension.AgentToolResult, _ extension.Theme, context extension.ToolRenderContext) extension.Component {
			results = append(results, result)
			if context.IsError {
				return tui.NewText("$ sleep 40 FAILED")
			}
			return tui.NewText("$ sleep 40")
		},
	}
	m := resumeThinkingMode(t, false)
	m.newRunner = inproc.NewRunner([]extension.Extension{{
		Name:          "tools",
		Tools:         map[string]extension.RegisteredTool{"bash": {Definition: withBuiltInRenderers("bash", baseToolDefinition("bash"))}},
		ToolSummaries: map[string]extension.ToolSummary{"bash": summary},
	}}, t.TempDir())
	m.handleAgentEvent(agent.ToolExecutionStartEvent{ToolCallID: "b1", ToolName: "bash", Args: json.RawMessage(`{"command":"sleep 40"}`)})
	card := m.toolByID["b1"]
	if got := stripANSITest(strings.Join(card.Render(80), "\n")); !strings.Contains(got, "$ sleep 40 · 0.") {
		t.Fatalf("running row = %q, want the time since execution started", got)
	}
	m.handleAgentEvent(agent.ToolExecutionEndEvent{ToolCallID: "b1", ToolName: "bash", Result: agent.AgentToolResult{Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "boom"}}}, IsError: true, DurationMs: new(int64(12000))})
	if got := stripANSITest(strings.Join(card.Render(80), "\n")); !strings.Contains(got, "$ sleep 40 FAILED · 12.0s") {
		t.Fatalf("settled row = %q, want the failure the summary shows and the recorded duration", got)
	}
	if results[0] != nil || results[len(results)-1] == nil || results[len(results)-1].Text() != "boom" {
		t.Fatalf("summary results = %v, want none while running and the final result after", results)
	}
}
