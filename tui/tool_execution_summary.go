package tui

// pig fork (F001): an extension-supplied one-row summary stands in for a collapsed tool card. Pi has no equivalent; a card without a summary draws exactly as before.

import (
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/tui/widthx"
)

// ToolCompactSummary draws a collapsed tool card as one row in place of its full card. Expanding the card shows the full card,
// drawn by the renderers it would draw without a summary, which keep running while the row is shown so their state stays current.
type ToolCompactSummary struct {
	// Render runs the summary renderer for the card's current state. The card draws the first row of the component; a missing
	// component, a renderer that failed, or a component that draws no rows (an extension that has not answered yet) shows the full
	// card instead. The component receives the full width while running and the width left after the elapsed suffix once the call settles.
	Render func(ToolRenderInput) (Component, bool)
	// OnPanic receives a drawing failure before the card falls back to its normal renderer.
	OnPanic func(any)
	// Elapsed has the card append ElapsedSeparator and the call's running time to the row, in the theme color ElapsedColor ("" for
	// none). The time counts from the start of execution, advances on every frame while the call runs, and freezes when it settles.
	Elapsed          bool
	ElapsedSeparator string
	ElapsedColor     string
}

// rendererFrameNotifier is a renderer component that draws the frames an extension process sends and tells the card of each one.
type rendererFrameNotifier interface {
	NotifyFrames(func())
}

// compactSummaryKey is what the summary renderer last ran for: a frame whose key is unchanged reuses its component, so a card that
// redraws for its clock or for a renderer's ticker does not run the summary renderer, which may be a request to an extension process.
type compactSummaryKey struct {
	revision uint64
	theme    *Theme
}

// SetCompactSummary makes the card draw summary while it is collapsed. Nil returns the card to its full presentation.
func (c *ToolExecutionComponent) SetCompactSummary(summary *ToolCompactSummary) {
	if summary == nil && c.summary == nil {
		return
	}
	c.summary = summary
	c.summaryComponent = nil
	c.summaryKey = compactSummaryKey{}
	c.stateChanged()
}

// InvalidateSummary runs the summary renderer again on the next frame, for a summary renderer's context invalidate. It touches only
// the card's summary revision and its dirty flag, so it is safe on any goroutine.
func (c *ToolExecutionComponent) InvalidateSummary() {
	c.summaryRevision.Add(1)
	c.invalidatable.Invalidate()
}

// stateChanged redraws the card after a change of its state, which its summary renderer also has to see.
func (c *ToolExecutionComponent) stateChanged() {
	c.summaryRevision.Add(1)
	c.Invalidate()
}

// SetCompactPredecessor names the tool card drawn before this one, with the assistant message between them or nil. While both cards
// draw their summary rows and the message draws nothing, this card leaves out the blank row that separates cards, so a run of
// summaries reads as a list.
func (c *ToolExecutionComponent) SetCompactPredecessor(previous *ToolExecutionComponent, between *AssistantMessageComponent) {
	c.compactPrevious, c.compactBetween = previous, between
	c.Invalidate()
}

// PrepareToolFrame lets stateful renderers observe execution start and completion before the next terminal frame. A summary may change the card's height, so only Render publishes that layout to mouse dispatch.
func (c *ToolExecutionComponent) PrepareToolFrame(width int) {
	if c.summary == nil {
		c.Render(width)
		return
	}
	if c.definition != nil {
		c.updateDefinition()
		c.renderHiddenCard(width)
	}
	c.compactRow(width)
}

// renderCompact draws the summary row when the card shows it, with the separating blank row unless the card follows another summary.
func (c *ToolExecutionComponent) renderCompact(width int) ([]string, bool) {
	row, ok := c.compactRow(width)
	c.renderedCompact = ok
	if !ok {
		return nil, false
	}
	c.renderedSpacer = c.compactSpacer()
	lines := []string{row}
	if c.renderedSpacer {
		lines = []string{"", row}
	}
	c.mouseChild, c.mouseWidth, c.mouseHeight = nil, width, len(lines)
	return lines, true
}

func (c *ToolExecutionComponent) compactRow(width int) (string, bool) {
	if c.summary == nil || c.summary.Render == nil || !c.Collapsed {
		return "", false
	}
	defer func() {
		if failure := recover(); failure != nil {
			c.summaryComponent = nil
			if c.summary.OnPanic != nil {
				c.summary.OnPanic(failure)
			}
		}
	}()
	key := compactSummaryKey{revision: c.summaryRevision.Load(), theme: ActiveTheme()}
	if key != c.summaryKey {
		c.summaryKey = key
		c.summaryComponent = nil
		if component, ok := c.summary.Render(c.summaryInput()); ok && component != nil {
			c.summaryComponent = component
			if notifier, ok := component.(rendererFrameNotifier); ok {
				notifier.NotifyFrames(c.invalidatable.Invalidate)
			}
		}
	}
	if c.summaryComponent == nil {
		return "", false
	}
	elapsed := c.compactElapsed()
	available := max(width-widthx.VisibleWidth(elapsed), 1)
	renderWidth := available
	if c.State == ToolStateRunning {
		// A changing clock width would trigger a new subprocess render request.
		renderWidth = max(width, 1)
	}
	rows := c.summaryComponent.Render(renderWidth)
	if len(rows) == 0 {
		return "", false
	}
	// A Text pads its rows to the width, which would push the time off the row.
	row := widthx.TruncateToWidth(strings.TrimRight(rows[0], " "), available, "...", false)
	return widthx.TruncateToWidth(row+elapsed, max(width, 1), "...", false), true
}

// summaryInput is the card state the summary renderer receives, with the arguments as text.
func (c *ToolExecutionComponent) summaryInput() ToolRenderInput {
	input := c.definitionInput(false)
	if c.definition == nil && c.streamed == nil {
		input.Args = c.argumentsRaw
	}
	return input
}

// compactElapsed is the running time the row shows: live from the start of execution, then the recorded duration, or the time the
// mode measured to the settled result. A restored call shows its recorded duration, frozen, or none when it has none.
func (c *ToolExecutionComponent) compactElapsed() string {
	if !c.summary.Elapsed {
		return ""
	}
	var elapsed time.Duration
	switch {
	case c.State == ToolStateRunning && c.ExecutionClock != nil:
		value, started := c.ExecutionClock()
		if !started {
			return ""
		}
		elapsed = value
	case c.State == ToolStateRunning && c.executionStarted && !c.StartedAt.IsZero():
		elapsed = time.Since(c.StartedAt)
	case c.State != ToolStateRunning && c.DurationMs != nil:
		elapsed = time.Duration(*c.DurationMs) * time.Millisecond
	case c.State != ToolStateRunning && c.executionStarted && c.Elapsed > 0:
		elapsed = c.Elapsed
	default:
		return ""
	}
	text := FormatToolDuration(elapsed)
	// The color comes from an extension: one the theme does not know leaves the time unstyled instead of panicking as Theme.Fg does.
	if theme := ActiveTheme(); theme.fgAnsi[c.summary.ElapsedColor] != "" {
		text = theme.Fg(c.summary.ElapsedColor, text)
	}
	return c.summary.ElapsedSeparator + text
}

// compactLive reports a summary row whose running time advances by itself.
func (c *ToolExecutionComponent) compactLive() bool {
	return c.renderedCompact && c.summary != nil && c.summary.Elapsed && c.State == ToolStateRunning && c.executionStarted && !c.StartedAt.IsZero()
}

// compactSpacer reports whether the summary row needs the blank row above it: it does unless the card before it shows its summary
// row and nothing between them draws.
func (c *ToolExecutionComponent) compactSpacer() bool {
	if c.compactPrevious == nil || !c.compactPrevious.renderedCompact {
		return true
	}
	return c.compactBetween != nil && !c.compactBetween.drawsNothing()
}

// compactSpacerStale reports a summary row whose blank row no longer matches its neighbours, which a change of the card before it
// causes: the container then draws this card again in the same frame.
func (c *ToolExecutionComponent) compactSpacerStale() bool {
	return c.renderedCompact && c.compactPrevious != nil && c.compactSpacer() != c.renderedSpacer
}

// renderHiddenCard draws the renderer components of the full card the summary row stands in for, at their width in that card, and
// drops their lines. A renderer component of an extension process sends its request only once it is drawn, so without this its
// renderer would not see the states the call passes through.
func (c *ToolExecutionComponent) renderHiddenCard(width int) {
	if !c.definition.Self {
		width = max(width-2*c.outputPad, 1)
	}
	for _, component := range [...]Component{c.definitionCall, c.definitionResultComponent} {
		if component != nil {
			component.Render(width)
		}
	}
}

// handleCompactMouse toggles a card that shows its summary row when the row is clicked and the call has a result.
func (c *ToolExecutionComponent) handleCompactMouse(event TuiMouseEvent) *TuiMouseDispatchResult {
	row := c.mouseHeight - 1
	if event.Y != row {
		return nil
	}
	if result := c.handleResultMouse(event); result != nil {
		return &TuiMouseDispatchResult{TuiMouseEventResult: *result}
	}
	return nil
}

// drawsNothing reports a message with no visible content, such as one that only calls tools.
func (b *AssistantMessageComponent) drawsNothing() bool {
	return b.contentContainer.ChildCount() == 0
}
