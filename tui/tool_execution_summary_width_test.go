package tui_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/tui"
	"github.com/Pi-in-Go/PiG/tui/widthx"
)

type exitSummary struct{}

func (exitSummary) Invalidate() {}

func (exitSummary) Render(width int) []string {
	return []string{fmt.Sprintf("%d%*s", width, width-2, "exit 23")}
}

func TestCompactSummaryAvailableWidth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		running   bool
		elapsed   bool
		duration  time.Duration
		separator string
		want      string
	}{
		{"failed immediately", false, true, 0, " · ", "17        exit 23 · 0.0s"},
		{"wide separator", false, true, time.Hour, " 界 ", "12   exit 23 界 1h 0m 0s"},
		{"untimed", false, false, time.Hour, "", "24               exit 23"},
		{"running", true, true, time.Second, " · ", "24            ... · 1.0s"},
		{"running past a minute", true, true, time.Minute, " · ", "24           ... · 1m 0s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			card := tui.NewToolExecutionComponent("bash", "id", nil, tui.ToolExecutionOptions{}, nil, nil, "")
			card.SetExpanded(false)
			card.SetCompactSummary(&tui.ToolCompactSummary{
				Elapsed: tc.elapsed, ElapsedSeparator: tc.separator, ElapsedColor: "muted",
				Render: func(tui.ToolRenderInput) (tui.Component, bool) { return exitSummary{}, true },
			})
			if tc.running {
				card.MarkExecutionStarted()
				card.ExecutionClock = func() (time.Duration, bool) { return tc.duration, true }
			} else {
				ms := tc.duration.Milliseconds()
				card.DurationMs = &ms
				card.SetResult("Command exited with code 23", true, 0)
			}
			rows := card.Render(24)
			got := widthx.StripAnsi(rows[len(rows)-1])
			if got != tc.want {
				t.Fatalf("row = %q, want %q at 24 columns", got, tc.want)
			}
		})
	}
}
