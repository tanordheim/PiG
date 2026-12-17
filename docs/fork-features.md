# Fork features

This file records the features this fork adds to PiG. They are not part of upstream PiG and are not proposed upstream yet. Each entry states what the feature does, its evidence, and its limits, so that it can later be split into reviewable pull requests.

Source markers use the form `// pig fork (F<N>): ...`.

## F001 Compact tool summaries

Status: partial. Node and Go support compact summaries, including Go subprocess extensions. Extensions that register summaries require this fork. Stock PiG 0.9.5 rejects the new registration field.

### What it does

An extension opts in with `pi.registerToolSummary(toolName, summary)`. A collapsed call of that tool then draws as one row, the first row of the component that `summary.render` returns, instead of its full card. Expanding the call, with a click on the row or with Ctrl+O, shows the full card. The resolved tool renderers draw that card exactly as they do without a summary, including a renderer that another extension supplied. Collapsing the call shows the row again.

```js
export default function (pi) {
  pi.registerToolSummary("bash", {
    elapsed: { separator: " · ", color: "muted" },
    render: (args, result, theme, context) => new Text(theme.bold("$ " + args.command), 0, 0),
  });
}
```

In the Go subprocess SDK, call `ext.ToolSummary("bash", sdk.ToolSummary{Render: render, Elapsed: &sdk.ToolSummaryElapsed{Separator: " · ", Color: "muted"}})` while the extension loads. The callback receives `sdk.Context`, the argument map, `*sdk.ToolRenderResult` (nil before the first result), `sdk.ToolRenderContext` and the width, and returns `([]string, error)`. Use `render.IsError` on the render context for failures and cancellation. The host uses the first row or falls back to the normal card on an error or empty output.

The Go in-process form is `api.RegisterToolSummary("bash", extension.ToolSummary{Render: ..., Elapsed: &extension.ToolSummaryElapsed{Separator: " · ", Color: "muted"}})`.

- `render(args, result, theme, context)` receives the call arguments, the partial or final result once there is one (`undefined` before), and the render context of the card with a `state` of the summary's own. It runs again when the card's state changes or when it calls `context.invalidate()`.
- `elapsed` appends the execution time in the requested style. The clock starts when `Execute` starts, after argument validation and permission hooks, and freezes when it returns. Calls that never execute have no time. The host updates the row on existing frames without per-call timers or per-tick extension requests. A restored call shows its recorded duration or no time.
- A run of summary rows has no blank rows between them. One blank row separates the run from the prose before it, and the next message brings its own. An expanded card in the run keeps its blank rows on both sides.
- A collapsed image read draws only its row. Expanding it draws the image when PiG would, according to the terminal's image support and the user's image setting. A card with a summary also leaves its images out while collapsed when it shows its full card in place of a summary that has not answered or that failed.
- The summary receives `context.isError` and the result, and it reruns when the call fails. Showing the failure on the row is the extension's job, because the extension owns the row's styling. Expanding a failed call shows PiG's error card.
- Stock PiG registers no summary. Without a registration, every card draws as before. Names, wording, glyphs, styling and the choice of tools belong to the extension.

### Design decisions

- **Expansion replaces the summary with the complete normal card.** The resolved renderer owns both the call and the result.
- **Summary presentation is separate from renderer selection.** A summary is not a tool renderer resolver and never wraps `next()`. The card keeps its resolved renderers, so D89 (a subprocess resolver cannot wrap `next()`) does not limit the feature.
- **The native renderers keep running while the row is shown.** The card still runs `renderCall` and `renderResult` on each state change. It also draws their components at their width in the full card and drops the lines whenever the renderers ran or one of their components has a new frame. Some renderers keep state between runs. `editRenderCall` computes its diff before the call executes, `writeRenderCall` extends its highlight cache while the content streams, and the codemode call renders its script. A renderer of an extension process sends its request only when its component is drawn. Skipping the renderers, or drawing nothing, would lose that state, and the expanded card would differ.
- **A subprocess summary reuses the tool renderer proxy.** The host sends `render_tool` with `phase: "summary"`. The proxy already provides off-loop requests, last-frame reuse, ordering, the renderer inactivity boundary (D56) and the release of the card's state in the extension. Until the first answer, and after the summary throws, the card draws its full card. A late answer never replaces an expanded card, because the row applies only while the card is collapsed.
- **The summary reruns only for state changes.** A renderer's ticker, such as the shell timer, invalidates the card every second. It does not rerun the summary, so a running command costs no summary request per tick. A summary that failed is not rerun until the next state change.
- **A click uses the layout on screen.** The execution-start and execution-end handlers advance the renderers, but the transcript publishes the new row coordinates only when it draws the card.
- **A settled subprocess summary is not polled.** The renderer proxy tells the card of each new frame (`NotifyFrames`). A settled card whose summary is a proxy therefore leaves its container's per-frame poll, and frame work does not grow with the number of summary rows.
- **The elapsed color is resolved safely.** A color the theme does not know leaves the time unstyled, because `Theme.Fg` panics on an unknown token.
- **Registration is load-time only.** Reload binds every recorded card to the new runner. On a process restart the shared registry replaces its tool summaries. The UI rebinds the affected cards, including those whose renderer now uses another connection.

### Evidence

Phase 1 (presentation model), measured in tests on the restored five-call sequence checklist → read → edit → write → bash, one call per assistant message, with prose before and after, at 80 columns:

- `TestToolSummariesCompactARestoredRunOfCalls` (`internal/codingagent/tool_summary_test.go`). Between the two prose rows the run takes 26 rows without summaries and 5 with them, plus one blank row on each side. These counts are this fixture's. The Nucleus report of 20 rows used other results. A click on the write row expands only that card, and its rows equal the card without summaries. Collapsing it restores the compact run. Ctrl+O expands the transcript to exactly the transcript without summaries, and a second Ctrl+O restores the run.
- `TestCompactSummaryRunSpacing` (`tui/tool_execution_summary_test.go`). The spacing holds with an empty assistant message between cards and with a middle card expanded and collapsed. Forcing `compactSpacerStale` to false makes this test fail, because the card after a toggled card kept a stale blank row.
- `TestCompactSummaryStandsInForTheCollapsedCardOnly` shows that the renderers run while the row is shown, that the expanded card equals the card without a summary, and that a late update leaves an expanded card expanded.
- `TestCompactSummaryShowsImagesOnlyExpanded`, `TestCompactSummaryRowClick` (including a click after a resize), `TestCompactSummaryFallsBackToTheFullCard`, `TestCompactSummaryRunsOnlyForStateChanges`, `TestCompactSummaryDrawsTheHiddenCard` and `TestCompactSummaryFramesReachASettledRun` cover images, clicks, the failure and late-answer fallbacks, the rerun rule, the hidden card, and frames of a settled row. Removing the hidden-card draw, the image guard, or the frame registration makes the matching test fail.
- `TestCompactSummaryAvailableWidth` checks that a right-aligned exit code survives the elapsed suffix, including a wide separator, and that running and untimed summaries receive the full width.
- `TestCompactSummaryElapsed` and `TestToolSummaryReceivesTheResultAndTheHostTime` cover a running call, a settled call, a cancelled call, restored calls with and without a recorded duration, an unknown elapsed color, and the result handed to the summary.
- `TestFactoryRegistersToolSummariesWhileLoadingOnly` covers load-order precedence and the refusal of a registration after loading.
- `TestAgentLoop_RecordsToolExecutionDurationExcludingHooks` verifies live and settled elapsed time. `TestToolSummaryClickUsesLastPaintedRowUntilNextFrame` covers a click between completion and repaint. `TestToolSummaryFallbacks` covers panics in both the factory and the returned component.

Phase 2 (extension contract):

- `TestToolSummaryKeepsTheNormalRenderers` checks the in-process reference, isolated and packed Node, and isolated, packed and fused Go. It checks the elapsed style, per-card state, previous component, final error flag, and both ordinary renderers.
- `TestNodeToolSummaryRunsInTheExtensionProcess` (`coding/extension/host/subprocess/tool_summaries_test.go`) loads a Node extension in an isolated process. It checks the declared elapsed style, one state per card, the result handed over once it exists, reuse of the last component, the frame notification, and that a throwing summary draws no rows.
- `TestRegistrationDeclarationsKeepEveryField` checks registration and restart. `TestRestartAdoptsTheNewRegistrationsDeclarations` exercises a packed Node crash and replacement, and `TestToolSummaryRestartRebindsSettledCards` verifies that removed summaries no longer affect displayed cards.
- In `TestToolSummariesCompactARestoredRunOfCalls`, a second extension's renderer resolver draws the checklist calls. The expanded transcript shows that renderer and equals the transcript without summaries.
- `BenchmarkCompactSummaryFrame` (`tui/tool_execution_summary_bench_test.go`) measures a frame whose last card runs and shows its time (AMD Ryzen 9 9950X3D, 5,000 iterations). With a plain text summary, a frame took 395 to 416 ns at both 100 and 2,000 earlier cards. With a summary that tells the card of its frames, as the subprocess proxy does, it took 361 to 407 ns. A summary component that reports changes but does not notify the card is polled on every frame: 1.3 µs at 100 cards and 26.8 µs at 2,000.

### Assumptions

- The host reserves the visible width of the separator and elapsed time before rendering a completed summary. Use the supplied width without subtracting the suffix again. Running summaries receive the full width so clock changes do not trigger subprocess requests. The host clips the first row to leave room for the live clock. The trailing spaces a `Text` pads its rows with are trimmed so that the time stays visible.
- A card links to the card before it only when that card is the previous transcript child, or the child before an assistant message between them. Any other component in between keeps the blank row.
- The time uses PiG's tool duration format (`12.0s`, `1m 5s`).

### Limitations and open work

- The Rust, Python and Lisp SDKs lack summary registration and corresponding conformance cases.
- Before its first answer, a subprocess summary shows the full card, so a new card can shrink to its row one frame later. A restored transcript sends one summary request per card, as subprocess tool renderers already do.
- A card whose own renderers are drawn by an extension process stays in its container's per-frame poll, with or without a summary, as in Stock PiG. While its row is shown, a renderer component with a new frame is drawn hidden on that frame.
- An in-process summary component that reports its own changes (`IsDirty`) without `NotifyFrames` keeps its card in the per-frame poll, as cards drawn by extension renderers already are.
- The Nucleus Go subprocess trial reduced five calls from 19 rows to 5 at 100 columns and preserved the expanded output. It covered nested Codemode output and an image placeholder. Image cleanup on an image-capable terminal and simultaneous calls still need verification.
- Keyboard selection of a single card is out of scope. Ctrl+O keeps its existing all-cards behavior.
