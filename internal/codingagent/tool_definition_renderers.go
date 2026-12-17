package codingagent

import (
	"encoding/json"
	"strconv"
	"sync/atomic"
	"weak"

	"github.com/Pi-in-Go/PiG/agent"
	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/tui"
)

var toolCardSeq atomic.Uint64

// applyToolPresentation binds definition renderers and their retained call arguments. Every built-in tool's card uses its built-in definition, as an extension override of it does, so presentation never depends on private tool-result metadata.
func (m *InteractiveMode) applyToolPresentation(comp *tui.ToolExecutionComponent, toolCallID, name string, args json.RawMessage) {
	if comp == nil {
		return
	}
	if comp.HasDefinition() {
		comp.SetDefinitionArgs(args)
		return
	}
	m.presentToolCard(comp, toolCallID, name, args)
}

// toolCardRecord is a tool card drawn through resolved renderers, kept weakly so a resolution an extension process
// answers later can draw the card again.
type toolCardRecord struct {
	card weak.Pointer[tui.ToolExecutionComponent]
}

// reapplyToolPresentation draws the cards of toolName again after an extension process answered a tool renderer
// resolution with other renderers than next()'s (D89). It runs on the owner loop.
func (m *InteractiveMode) reapplyToolPresentation(toolName string) {
	for toolCallID, record := range m.toolCards[toolName] {
		comp := record.card.Value()
		if comp == nil {
			delete(m.toolCards[toolName], toolCallID)
			continue
		}
		m.bindToolCard(comp, toolCallID, toolName, nil)
	}
	if len(m.toolCards[toolName]) == 0 {
		delete(m.toolCards, toolName)
	}
	if m.tuiInst != nil {
		m.requestRender()
	}
}

// presentToolCard binds the card to the renderers resolved for name and records it for a later resolution.
func (m *InteractiveMode) presentToolCard(comp *tui.ToolExecutionComponent, toolCallID, name string, args json.RawMessage) {
	m.bindToolCard(comp, toolCallID, name, args)
	m.recordToolCard(comp, toolCallID, name)
}

// resolveToolRenderers returns the renderers that draw calls of the named tool, or nil when the tool has none.
func (m *InteractiveMode) resolveToolRenderers(name string) *extension.ToolRenderers {
	// upstream: interactive-mode.ts getRegisteredToolDefinition: extension resolvers in load order, then the registered tool.
	// pig additive (D625): the resolution also notes whether an extension draws the card (toolRenderersOfAnExtension); Pi's keeps no such note.
	var fromBase *extension.ToolRenderers
	var plain extension.ToolRenderers
	registered := false
	base := func() *extension.ToolRenderers {
		var definition extension.ToolDefinition
		var ok bool
		if m.newRunner != nil {
			definition, ok = m.newRunner.GetToolDefinition(name)
			registered = ok && (definition.RenderCall != nil || definition.RenderResult != nil)
		}
		if !ok && tui.HasBuiltInToolRenderers(name) {
			definition, ok = extension.ToolDefinition{Name: name}, true
			if name == "edit" {
				// upstream: core/tools/edit.ts renderShell: "self"
				definition.RenderShell = extension.ToolRenderShellSelf
			}
		}
		if !ok {
			return nil
		}
		builtIn := name
		if definition.BuiltInRenderers != "" {
			builtIn = definition.BuiltInRenderers
		}
		definition = withBuiltInRenderers(builtIn, definition)
		plain = extension.ToolRenderers{RenderShell: definition.RenderShell, RenderCall: definition.RenderCall, RenderResult: definition.RenderResult}
		handed := plain
		fromBase = &handed
		return fromBase
	}
	if m.newRunner == nil {
		return base()
	}
	resolved := m.newRunner.ResolveToolRenderers(name, base)
	if toolRenderersOfAnExtension(resolved, fromBase, plain, registered) {
		m.extensionRenderersMounted()
	}
	return resolved
}

// toolCardDefinition is the registered tool's renderers bound to the card they draw: the ToolDefinition arm of upstream's
// `ToolRenderers | ToolDefinition` that a card receives at construction (tool-execution.ts:65-73).
type toolCardDefinition struct {
	m          *InteractiveMode
	renderers  extension.ToolRenderers
	toolCallID string
	card       *tui.ToolExecutionComponent
}

// ToolRenderers adapts the registered renderers to the card's render inputs.
func (d *toolCardDefinition) ToolRenderers() *tui.ToolDefinitionRenderers {
	return d.m.toolDefinitionRenderers(d.renderers, func() *tui.ToolExecutionComponent { return d.card }, d.toolCallID)
}

// newToolCard returns the card of one tool call, built with the registered definition that draws it (nil when the tool
// has none), and records it for a later renderer resolution.
func (m *InteractiveMode) newToolCard(name, toolCallID string, args json.RawMessage) *tui.ToolExecutionComponent {
	var source tui.ToolDefinitionSource
	var definition *toolCardDefinition
	if renderers := m.resolveToolRenderers(name); renderers != nil {
		definition = &toolCardDefinition{m: m, renderers: *renderers, toolCallID: toolCallID}
		source = definition
	}
	comp := tui.NewToolExecutionComponent(name, toolCallID, args, m.toolExecutionOptions(), source, m.tuiInst, m.opts.CWD)
	if definition != nil {
		definition.card = comp
	}
	if summary := m.toolCompactSummary(name, comp, toolCallID); summary != nil {
		comp.SetCompactSummary(summary)
	}
	m.recordToolCard(comp, toolCallID, name)
	return comp
}

// appendToolCard appends a tool card to the transcript and names the card before it when only messages that may draw nothing
// separate them, so a run of summary rows reads as a list.
// pig fork (F001)
func (m *InteractiveMode) appendToolCard(comp *tui.ToolExecutionComponent) {
	beforeLast, last := m.chatContainer.LastTwoChildren()
	if previous, ok := last.(*tui.ToolExecutionComponent); ok {
		comp.SetCompactPredecessor(previous, nil)
	} else if block, ok := last.(*tui.AssistantMessageComponent); ok {
		if previous, ok := beforeLast.(*tui.ToolExecutionComponent); ok {
			comp.SetCompactPredecessor(previous, block)
		}
	}
	m.chatContainer.Add(comp)
}

// pig fork (F001): only a summary with an elapsed indicator needs the execution clock before the tool result arrives.
func (m *InteractiveMode) bindToolSummaryTiming() {
	if m.agent != nil && m.agent.Timings() != nil {
		m.agent.Timings().SetLiveToolTiming(m.newRunner != nil && m.newRunner.HasTimedToolSummaries())
	}
}

// toolCompactSummary is the summary an extension registered for name, bound to the card it draws, or nil when none did.
// pig fork (F001)
func (m *InteractiveMode) toolCompactSummary(name string, card *tui.ToolExecutionComponent, toolCallID string) *tui.ToolCompactSummary {
	if m.newRunner == nil {
		return nil
	}
	registered, ok := m.newRunner.ToolSummary(name)
	if !ok {
		return nil
	}
	state := map[string]any{}
	cardID := "card-" + strconv.FormatUint(toolCardSeq.Add(1), 10)
	invalidate := func() {
		card.InvalidateSummary()
		// An extension process calls this on a host goroutine, while a mode switch may replace the TUI.
		m.rendererMu.RLock()
		if m.tuiInst != nil {
			m.tuiInst.RequestRender()
		}
		m.rendererMu.RUnlock()
	}
	var last extension.Component
	summary := &tui.ToolCompactSummary{Render: func(input tui.ToolRenderInput) (tui.Component, bool) {
		var result *extension.AgentToolResult
		if value, ok := toolResultOf(card.ResultValue()); ok {
			result = &value
		}
		context := extension.ToolRenderContext{
			Args:             input.Args,
			ToolCallID:       toolCallID,
			Invalidate:       invalidate,
			LastComponent:    last,
			State:            state,
			Cwd:              m.opts.CWD,
			ExecutionStarted: input.ExecutionStarted,
			ArgsComplete:     input.ArgsComplete,
			IsPartial:        input.IsPartial,
			Expanded:         input.Expanded,
			ShowImages:       input.ShowImages,
			IsError:          input.IsError,
			OutputPad:        input.OutputPad,
			DurationMs:       input.DurationMs,
			Card:             cardID,
		}
		component, ok := runToolRenderer(func() extension.Component {
			return registered.Render(input.Args, result, tui.ActiveTheme(), context)
		})
		last = component
		return component, ok
	}}
	summary.OnPanic = func(failure any) {
		debugLog("tool summary %q failed to draw: %v", name, failure)
	}
	if registered.Elapsed != nil {
		summary.Elapsed, summary.ElapsedSeparator, summary.ElapsedColor = true, registered.Elapsed.Separator, registered.Elapsed.Color
	}
	return summary
}

// pig fork (F001): a reload or process restart invalidates the old summary's connection, even if the registration looks identical.
func (m *InteractiveMode) rebindToolSummaries(name string) {
	for toolCallID, record := range m.toolCards[name] {
		if comp := record.card.Value(); comp != nil {
			comp.SetCompactSummary(m.toolCompactSummary(name, comp, toolCallID))
		}
	}
}

// bindToolCard binds the card to the renderers resolved for name.
func (m *InteractiveMode) bindToolCard(comp *tui.ToolExecutionComponent, toolCallID, name string, args json.RawMessage) {
	renderers := m.resolveToolRenderers(name)
	// Resolved renderers draw their own card, with fallbacks for the renderers they lack; only a tool with none uses
	// the plain card (upstream ToolExecutionComponent hasRendererDefinition). A later resolution without renderers
	// returns a card to the plain card.
	switch {
	case renderers != nil:
		comp.SetDefinition(m.toolDefinitionRenderers(*renderers, func() *tui.ToolExecutionComponent { return comp }, toolCallID), args)
	case comp.HasDefinition():
		comp.SetDefinition(nil, args)
	}
}

// recordToolCard keeps a weak reference to the card for reapplyToolPresentation. Records of collected cards are swept
// once the records double, so they stay proportional to the live cards.
func (m *InteractiveMode) recordToolCard(comp *tui.ToolExecutionComponent, toolCallID, name string) {
	if m.toolCards == nil {
		m.toolCards = map[string]map[string]toolCardRecord{}
	}
	if m.toolCards[name] == nil {
		m.toolCards[name] = map[string]toolCardRecord{}
	}
	if _, ok := m.toolCards[name][toolCallID]; !ok {
		m.toolCardRecords++
	}
	m.toolCards[name][toolCallID] = toolCardRecord{card: weak.Make(comp)}
	if m.toolCardRecords <= m.toolCardSweepAt {
		return
	}
	m.toolCardRecords = 0
	for tool, cards := range m.toolCards {
		for id, record := range cards {
			if record.card.Value() == nil {
				delete(cards, id)
			}
		}
		if len(cards) == 0 {
			delete(m.toolCards, tool)
		}
		m.toolCardRecords += len(cards)
	}
	m.toolCardSweepAt = 2*m.toolCardRecords + toolCardSweepMin
}

// toolCardSweepMin is the record count below which collected tool card records are not swept.
const toolCardSweepMin = 256

// toolDefinitionRenderers adapts a registered tool definition to a card the
// way upstream ToolExecutionComponent calls it: one renderer state per card
// shared by both renderers, each renderer's last component, and a context
// invalidate that runs both renderers again.
func (m *InteractiveMode) toolDefinitionRenderers(definition extension.ToolRenderers, card func() *tui.ToolExecutionComponent, toolCallID string) *tui.ToolDefinitionRenderers {
	state := map[string]any{}
	if m.backgroundCtx != nil {
		// The card's highlight warm-up (warmWholeHighlight) runs in the session's background group, which ends with its context.
		state[builtInRenderStateKey] = &builtInRenderState{lifetime: m.backgroundCtx, spawn: m.backgroundTasks.Go}
	}
	cardID := "card-" + strconv.FormatUint(toolCardSeq.Add(1), 10)
	cwd := m.opts.CWD
	invalidate := func() {
		card().Invalidate()
		if m.tuiInst != nil {
			m.requestRender()
		}
	}
	context := func(input tui.ToolRenderInput, last extension.Component) extension.ToolRenderContext {
		// upstream: tool-execution.ts getRenderContext args: this.args, the object the card holds. A streaming card hands a
		// renderCall that reads it decoded the parser's object, and every other renderer the text.
		var args any = input.Args
		if input.Fields != nil {
			args = input.Fields
		}
		return extension.ToolRenderContext{
			Args:             args,
			ToolCallID:       toolCallID,
			Invalidate:       invalidate,
			LastComponent:    last,
			State:            state,
			Cwd:              cwd,
			ExecutionStarted: input.ExecutionStarted,
			ArgsComplete:     input.ArgsComplete,
			IsPartial:        input.IsPartial,
			Expanded:         input.Expanded,
			ShowImages:       input.ShowImages,
			IsError:          input.IsError,
			OutputPad:        input.OutputPad,
			DurationMs:       input.DurationMs,
			Card:             cardID,
		}
	}
	renderers := &tui.ToolDefinitionRenderers{Self: definition.RenderShell == extension.ToolRenderShellSelf, CallReadsFields: readsCallFields(definition.RenderCall)}
	if unchanged := callShowsNoChange(definition.RenderCall); unchanged != nil {
		renderers.CallUnchanged = func(input tui.ToolRenderInput) bool {
			return input.Fields != nil && unchanged(input.Fields, context(input, nil))
		}
	}
	if definition.RenderCall != nil {
		var last extension.Component
		renderers.Call = func(input tui.ToolRenderInput) (tui.Component, bool) {
			component, ok := runToolRenderer(func() extension.Component {
				return definition.RenderCall(input.Args, tui.ActiveTheme(), context(input, last))
			})
			last = component
			return component, ok
		}
	}
	if definition.RenderResult != nil {
		var last extension.Component
		renderers.Result = func(input tui.ToolRenderInput) (tui.Component, bool) {
			result, ok := toolResultForRenderer(card().ResultValue(), definition.RenderResult)
			if !ok {
				result = agent.AgentToolResult{Content: []ai.ToolResultMessageContent{ai.TextContent{Text: card().Output}}, IsError: input.IsError}
			}
			options := extension.ToolRenderResultOptions{Expanded: input.Expanded, IsPartial: input.IsPartial}
			component, ok := runToolRenderer(func() extension.Component {
				return definition.RenderResult(result, options, tui.ActiveTheme(), context(input, last))
			})
			last = component
			return component, ok
		}
	}
	return renderers
}

// runToolRenderer runs one renderer and reports its component, or false when
// it panicked or returned no component.
func runToolRenderer(render func() extension.Component) (component tui.Component, ok bool) {
	defer func() {
		// upstream: packages/coding-agent/src/modes/interactive/components/tool-execution.ts:updateDisplay
		if recover() != nil {
			component, ok = nil, false
		}
	}()
	rendered := render()
	if rendered == nil {
		return nil, false
	}
	return rendered, true
}
