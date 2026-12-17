package tui

import (
	"encoding/json"
	"fmt"
	"testing"
)

// BenchmarkCompactSummaryFrame measures the frame of a long transcript whose last call runs and shows its time, as the renderer
// borrows it. Without a summary the running card is a shell card without a definition, whose Elapsed footer also redraws on every
// frame. A "polled" summary reports its own changes, so its container asks every such card on each frame; a "notifying" one tells
// its card of each frame, as an extension process's renderer proxy does, so the container asks none of the settled cards.
func BenchmarkCompactSummaryFrame(b *testing.B) {
	for _, kind := range []string{"none", "text", "polled", "notifying"} {
		for _, cards := range []int{100, 2000} {
			b.Run(fmt.Sprintf("summary=%s/cards=%d", kind, cards), func(b *testing.B) {
				chat := NewContainer()
				var previous *ToolExecutionComponent
				for i := range cards + 1 {
					card := NewToolExecutionComponent("bash", fmt.Sprint(i), json.RawMessage(`{"command":"true"}`), ToolExecutionOptions{}, nil, nil, "")
					if kind != "none" {
						card.SetDefinition(definitionRenderers("bash", nil), nil)
						card.SetCompactSummary(&ToolCompactSummary{Elapsed: true, ElapsedSeparator: " · ", Render: func(ToolRenderInput) (Component, bool) {
							switch kind {
							case "polled":
								return &lateRows{rows: []string{"$ true"}}, true
							case "notifying":
								return &notifyingRows{lateRows: lateRows{rows: []string{"$ true"}}}, true
							}
							return NewPaddedText("$ true", 0, 0, nil), true
						}})
						card.SetCompactPredecessor(previous, nil)
					}
					card.MarkExecutionStarted()
					if i < cards {
						card.SetResult("done", false, 0)
					}
					chat.Add(card)
					previous = card
				}
				chat.renderBorrowed(100)
				if !previous.IsDirty() {
					b.Fatal("the running card does not redraw by itself")
				}
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					chat.renderBorrowed(100)
				}
			})
		}
	}
}
