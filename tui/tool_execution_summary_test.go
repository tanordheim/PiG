package tui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// summaryCard is a card drawn by a registered definition, with a summary row naming the tool and its arguments.
func summaryCard(name string, calls *int) *ToolExecutionComponent {
	card := NewToolExecutionComponent(name, name+"-id", json.RawMessage(`{"path":"a.go"}`), ToolExecutionOptions{}, nil, nil, "")
	card.SetDefinition(definitionRenderers(name, calls), json.RawMessage(`{"path":"a.go"}`))
	card.SetCompactSummary(&ToolCompactSummary{Render: func(input ToolRenderInput) (Component, bool) {
		return NewPaddedText("SUM "+name+" "+string(input.Args), 0, 0, nil), true
	}})
	return card
}

func definitionRenderers(name string, calls *int) *ToolDefinitionRenderers {
	return &ToolDefinitionRenderers{
		Call: func(ToolRenderInput) (Component, bool) {
			if calls != nil {
				*calls++
			}
			return NewPaddedText("CALL "+name, 0, 0, nil), true
		},
		Result: func(input ToolRenderInput) (Component, bool) {
			return NewPaddedText("RESULT "+name, 0, 0, nil), true
		},
	}
}

func TestCompactSummaryStandsInForTheCollapsedCardOnly(t *testing.T) {
	calls := 0
	card := summaryCard("edit", &calls)
	plain := NewToolExecutionComponent("edit", "edit-id", json.RawMessage(`{"path":"a.go"}`), ToolExecutionOptions{}, nil, nil, "")
	plain.SetDefinition(definitionRenderers("edit", nil), json.RawMessage(`{"path":"a.go"}`))

	if got, want := plainLines(card.Render(40)), []string{"", `SUM edit {"path":"a.go"}`}; !slices.Equal(got, want) {
		t.Fatalf("collapsed card = %q, want %q", got, want)
	}
	before := calls
	card.SetArgsComplete()
	card.Render(40)
	if calls == before {
		t.Fatal("the call renderer did not run for a state change while the summary row was shown")
	}

	for _, card := range []*ToolExecutionComponent{card, plain} {
		card.SetResult("done", false, 0)
		card.Toggle()
	}
	if got, want := plainLines(card.Render(40)), plainLines(plain.Render(40)); !slices.Equal(got, want) {
		t.Fatalf("expanded card = %q, want the card without a summary %q", got, want)
	}
	// A late result or summary change never replaces the expanded card with the row.
	card.SetResult("done again", false, 0)
	card.InvalidateSummary()
	if got := plainLines(card.Render(40)); !slices.Contains(got, " RESULT edit") {
		t.Fatalf("expanded card after a late update = %q, want the full card", got)
	}
	card.Toggle()
	if got, want := plainLines(card.Render(40)), []string{"", `SUM edit {"path":"a.go"}`}; !slices.Equal(got, want) {
		t.Fatalf("collapsed again = %q, want %q", got, want)
	}
}

// A run of summary rows reads as a list: one blank row separates it from the prose before it, the prose after it brings its own,
// and an expanded card in the middle keeps the blank rows around it.
func TestCompactSummaryRunSpacing(t *testing.T) {
	chat := NewContainer()
	chat.Add(NewPaddedText("before", 0, 0, nil))
	var cards []*ToolExecutionComponent
	for i, name := range []string{"checklist", "read", "edit", "write", "bash"} {
		card := summaryCard(name, nil)
		card.SetResult("done", false, 0)
		if i > 0 {
			var between *AssistantMessageComponent
			if i == 3 {
				// A message that only calls tools draws nothing between two cards.
				between = NewAssistantMessageComponent(nil, false, nil, "", nil, nil, "", "")
				chat.Add(between)
			}
			card.SetCompactPredecessor(cards[i-1], between)
		}
		cards = append(cards, card)
		chat.Add(card)
	}
	chat.Add(NewSpacer(1))
	chat.Add(NewPaddedText("after", 0, 0, nil))

	rows := func() []string {
		var out []string
		for _, line := range plainLines(chat.Render(60)) {
			out = append(out, strings.TrimPrefix(strings.TrimSuffix(line, `{"path":"a.go"}`), "SUM "))
		}
		return out
	}
	compact := []string{"before", "", "checklist ", "read ", "edit ", "write ", "bash ", "", "after"}
	if got := rows(); !slices.Equal(got, compact) {
		t.Fatalf("compact run = %q, want %q", got, compact)
	}

	cards[2].Toggle()
	expanded := []string{"before", "", "checklist ", "read ", "", "", " CALL edit", " RESULT edit", "", "", "write ", "bash ", "", "after"}
	if got := rows(); !slices.Equal(got, expanded) {
		t.Fatalf("run with the middle card expanded = %q, want %q", got, expanded)
	}
	cards[2].Toggle()
	if got := rows(); !slices.Equal(got, compact) {
		t.Fatalf("run collapsed again = %q, want %q", got, compact)
	}
}

func TestCompactSummaryFallsBackToTheFullCard(t *testing.T) {
	late := &lateRows{}
	for _, tc := range []struct {
		name   string
		render func(ToolRenderInput) (Component, bool)
	}{
		{"renderer failed", func(ToolRenderInput) (Component, bool) { return nil, false }},
		{"no answer yet", func(ToolRenderInput) (Component, bool) { return late, true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := NewToolExecutionComponent("read", "id", nil, ToolExecutionOptions{}, nil, nil, "")
			card.SetDefinition(definitionRenderers("read", nil), nil)
			card.SetCompactSummary(&ToolCompactSummary{Render: tc.render})
			if got := plainLines(card.Render(40)); !slices.Contains(got, " CALL read") {
				t.Fatalf("card = %q, want the full card", got)
			}
		})
	}

	// The extension answers later, after the transcript settled: the row replaces the full card.
	card := NewToolExecutionComponent("read", "id", nil, ToolExecutionOptions{}, nil, nil, "")
	card.SetDefinition(definitionRenderers("read", nil), nil)
	card.SetCompactSummary(&ToolCompactSummary{Render: func(ToolRenderInput) (Component, bool) { return late, true }})
	card.SetResult("done", false, 0)
	chat := NewContainer()
	chat.Add(card)
	chat.Render(40)
	chat.Render(40)
	late.rows, late.dirty = []string{"SUM read"}, true
	if got, want := plainLines(chat.Render(40)), []string{"", "SUM read"}; !slices.Equal(got, want) {
		t.Fatalf("transcript after the answer = %q, want %q", got, want)
	}

	// A frame that reaches the summary of an expanded card, which does not draw it, does not keep the card dirty.
	card.Toggle()
	card.Render(40)
	card.NeedsRedraw()
	late.dirty = true
	if card.IsDirty() {
		t.Fatal("an expanded card reports its undrawn summary's frame")
	}
}

// lateRows is a summary component that draws nothing until its extension answers, like a subprocess renderer's proxy.
type lateRows struct {
	rows  []string
	dirty bool
}

func (l *lateRows) Render(int) []string { l.dirty = false; return l.rows }
func (*lateRows) Invalidate()           {}
func (l *lateRows) IsDirty() bool       { return l.dirty }

func TestCompactSummaryRunsOnlyForStateChanges(t *testing.T) {
	runs := 0
	card := NewToolExecutionComponent("bash", "id", nil, ToolExecutionOptions{}, nil, nil, "")
	card.SetDefinition(definitionRenderers("bash", nil), nil)
	card.SetCompactSummary(&ToolCompactSummary{Render: func(ToolRenderInput) (Component, bool) {
		runs++
		return NewPaddedText("SUM", 0, 0, nil), true
	}})
	for _, step := range []struct {
		name   string
		change func()
		want   int
	}{
		{"first frame", func() {}, 1},
		{"a renderer's ticker", card.Invalidate, 1},
		{"streamed output", func() { card.SetStreaming("out") }, 2},
		{"the summary's invalidate", card.InvalidateSummary, 3},
	} {
		step.change()
		card.Render(40)
		if runs != step.want {
			t.Fatalf("after %s the summary ran %d times, want %d", step.name, runs, step.want)
		}
	}
}

func TestCompactSummaryElapsed(t *testing.T) {
	recorded := int64(4200)
	for _, tc := range []struct {
		name  string
		color string
		set   func(*ToolExecutionComponent)
		want  string
		live  bool
	}{
		{"running", "muted", func(c *ToolExecutionComponent) {
			c.MarkExecutionStarted()
			c.StartedAt = time.Now().Add(-12 * time.Second)
		}, "$ sleep 40 · 12.0s", true},
		{"waiting for permission", "", func(c *ToolExecutionComponent) {
			c.MarkExecutionStarted()
			c.ExecutionClock = func() (time.Duration, bool) { return 0, false }
		}, "$ sleep 40", true},
		{"execution excludes permission wait", "", func(c *ToolExecutionComponent) {
			c.MarkExecutionStarted()
			c.StartedAt = time.Now().Add(-15 * time.Second)
			c.ExecutionClock = func() (time.Duration, bool) { return 3 * time.Second, true }
		}, "$ sleep 40 · 3.0s", true},
		{"blocked before execution", "", func(c *ToolExecutionComponent) {
			c.MarkExecutionStarted()
			c.ExecutionClock = func() (time.Duration, bool) { return 0, false }
			c.SetResult("blocked", true, 5*time.Second)
		}, "$ sleep 40", false},
		{"running in a color the theme does not know", "no-such-color", func(c *ToolExecutionComponent) {
			c.MarkExecutionStarted()
			c.StartedAt = time.Now().Add(-12 * time.Second)
		}, "$ sleep 40 · 12.0s", true},
		{"settled with a recorded duration", "", func(c *ToolExecutionComponent) {
			c.MarkExecutionStarted()
			c.DurationMs = &recorded
			c.SetResult("", false, 3*time.Second)
		}, "$ sleep 40 · 4.2s", false},
		{"cancelled", "", func(c *ToolExecutionComponent) {
			c.MarkExecutionStarted()
			c.FinalizeAborted(3 * time.Second)
		}, "$ sleep 40 · 3.0s", false},
		{"restored with a recorded duration", "", func(c *ToolExecutionComponent) {
			c.DurationMs = &recorded
			c.SetResult("", false, 0)
		}, "$ sleep 40 · 4.2s", false},
		{"restored without one", "", func(c *ToolExecutionComponent) { c.SetResult("", false, 0) }, "$ sleep 40", false},
		{"restored without a result", "", func(*ToolExecutionComponent) {}, "$ sleep 40", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := NewToolExecutionComponent("bash", "id", nil, ToolExecutionOptions{}, nil, nil, "")
			card.SetDefinition(definitionRenderers("bash", nil), nil)
			card.SetCompactSummary(&ToolCompactSummary{Elapsed: true, ElapsedSeparator: " · ", ElapsedColor: tc.color, Render: func(ToolRenderInput) (Component, bool) {
				return NewPaddedText("$ sleep 40", 0, 0, nil), true
			}})
			tc.set(card)
			if got := plainLines(card.Render(40)); !slices.Equal(got, []string{"", tc.want}) {
				t.Fatalf("row = %q, want %q", got, tc.want)
			}
			card.NeedsRedraw()
			if card.IsDirty() != tc.live {
				t.Fatalf("IsDirty = %t, want %t: only a running call's time advances by itself", card.IsDirty(), tc.live)
			}
			if !tc.live {
				time.Sleep(150 * time.Millisecond)
				if got := plainLines(card.Render(40)); !slices.Equal(got, []string{"", tc.want}) {
					t.Fatalf("row later = %q, want it unchanged %q", got, tc.want)
				}
			}
		})
	}
}

func TestCompactSummaryRowClick(t *testing.T) {
	card := summaryCard("read", nil)
	click := TuiMouseEvent{Type: MouseClick, Button: MouseButtonLeft, Y: 1, Width: 40}
	if card.HandleMouse(click) != nil {
		t.Fatal("a click on a running call's row was handled")
	}
	card.SetResult("done", false, 0)
	if card.HandleMouse(TuiMouseEvent{Type: MouseClick, Button: MouseButtonLeft, Y: 0, Width: 40}) != nil {
		t.Fatal("a click on the blank row above the summary was handled")
	}
	card.Render(40)
	click.Width = 60 // the terminal was resized since the last frame
	if result := card.HandleMouse(click); result == nil || !result.Handled || card.Collapsed {
		t.Fatalf("a click on the row = %+v, collapsed %t, want the card expanded", result, card.Collapsed)
	}
	if got := plainLines(card.Render(20)); !slices.Contains(got, " RESULT read") {
		t.Fatalf("expanded card = %q, want its result", got)
	}
}

func TestCompactSummaryShowsImagesOnlyExpanded(t *testing.T) {
	SetCapabilities(TerminalCapabilities{Images: ImageProtocolKitty})
	defer ResetCapabilitiesCache()
	drawn := func(l string) bool { return strings.Contains(l, "\x1b_G") || strings.Contains(l, "image/png") }
	for _, tc := range []struct {
		name      string
		summary   func(ToolRenderInput) (Component, bool)
		collapsed int
	}{
		{"summary row", func(ToolRenderInput) (Component, bool) { return NewPaddedText("SUM read", 0, 0, nil), true }, 2},
		{"full card until the summary answers", func(ToolRenderInput) (Component, bool) { return &lateRows{}, true }, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := NewToolExecutionComponent("read", "id", nil, ToolExecutionOptions{}, nil, nil, "")
			card.SetDefinition(definitionRenderers("read", nil), nil)
			card.SetCompactSummary(&ToolCompactSummary{Render: tc.summary})
			card.ImageBlocks = []ImageBlock{{Data: "iVBORw0KGgoAAAANSUhEUg==", MIMEType: "image/png"}}
			card.SetResult("image file read", false, 0)
			if collapsed := card.Render(80); len(collapsed) != tc.collapsed || slices.ContainsFunc(collapsed, drawn) {
				t.Fatalf("collapsed image read = %q, want %d rows and no image", collapsed, tc.collapsed)
			}
			card.Toggle()
			if expanded := card.Render(80); !slices.ContainsFunc(expanded, drawn) {
				t.Fatalf("expanded image read = %q, want the image", expanded)
			}
		})
	}
}

// The full card behind a summary row is drawn, and its lines dropped, whenever its renderers ran: a renderer component of an
// extension process asks its extension only when it is drawn.
func TestCompactSummaryDrawsTheHiddenCard(t *testing.T) {
	call := &lateRows{}
	card := NewToolExecutionComponent("edit", "id", nil, ToolExecutionOptions{}, nil, nil, "")
	card.SetDefinition(&ToolDefinitionRenderers{Call: func(ToolRenderInput) (Component, bool) { return call, true }}, nil)
	card.SetCompactSummary(&ToolCompactSummary{Render: func(ToolRenderInput) (Component, bool) {
		return NewPaddedText("SUM edit", 0, 0, nil), true
	}})
	card.Render(40)
	call.dirty = true
	card.SetArgsComplete()
	if got := plainLines(card.Render(40)); !slices.Equal(got, []string{"", "SUM edit"}) {
		t.Fatalf("card = %q, want the summary row", got)
	}
	if call.dirty {
		t.Fatal("the hidden call component was not drawn after its renderer ran")
	}
	card.NeedsRedraw()
	if card.IsDirty() {
		t.Fatal("a drawn hidden component left the card dirty")
	}
}

// notifyingRows is a summary component that tells the card of its frames, like an extension process's renderer proxy.
type notifyingRows struct {
	lateRows
	frames func()
}

func (n *notifyingRows) NotifyFrames(fn func()) { n.frames = fn }

// A settled summary row whose component tells the card of its frames leaves its container's per-frame poll, so a frame it sends
// later reaches the screen only through the card.
func TestCompactSummaryFramesReachASettledRun(t *testing.T) {
	chat := NewContainer()
	var rows []*notifyingRows
	for i := range 3 {
		row := &notifyingRows{lateRows: lateRows{rows: []string{"SUM " + string(rune('a'+i))}}}
		rows = append(rows, row)
		card := NewToolExecutionComponent("read", "id", nil, ToolExecutionOptions{}, nil, nil, "")
		card.SetDefinition(definitionRenderers("read", nil), nil)
		card.SetCompactSummary(&ToolCompactSummary{Render: func(ToolRenderInput) (Component, bool) { return row, true }})
		card.SetResult("done", false, 0)
		chat.Add(card)
	}
	chat.Render(40)
	chat.Render(40) // the second frame finds the cards settled and stops asking them
	if rows[1].frames == nil {
		t.Fatal("the card did not ask its summary component to tell it of frames")
	}
	rows[1].rows, rows[1].dirty = []string{"SUM changed"}, true
	rows[1].frames()
	if got := plainLines(chat.Render(40)); !slices.Contains(got, "SUM changed") {
		t.Fatalf("run = %q, want the new frame", got)
	}
}
