# Native UI

> **Outdated.** The rules below describe the immediate-mode `ui` before MyGo 1.0. We build on 1.0, where a view runs once and state is signals. Until this file is rewritten, follow `docs/mygo-native-ui-migration/design.md` and `go doc`.

Rules for `internal/presentation/` and for the window and app lifecycle.

## Native UI rules

MyGo's UI is immediate mode: the view is a function of state that MyGo calls on the main thread for every frame (after input, after `Window.Update`, while something animates). Elements live for one frame; the state that lasts is ours.

- **State lives in structs, the view only reads it.** Each screen has a state struct (`type mqttScreen struct{…}`) with a `view(c *ui.Context)` method. Anything that must outlive a frame (routers, selections, drafts, fetched data) is a field created once with the state — never create it inside `view`.
- **Events are questions asked while building**: `if ui.Button(c, "Send").Clicked() { s.send() }`. Widgets that edit a value take a pointer (`ui.TextInput(c, &s.url)`); use `Changed()` / `Submitted()` for the work that follows.
- **Never block in the view.** No network, file I/O or waiting on a mutex/channel inside `view` or a click handler. Start a goroutine and bring the result back with `win.Update(func() { s.resp, s.err = resp, err })`, which runs on the main thread and draws a new frame. This applies to `mygo.Dialog.*` too: its methods block until the user answers, so call them from a goroutine.
- **Presentation state is touched on the main thread only** — in the view, or inside `Window.Update`. That is what makes it lock-free. `Window.Invalidate` (redraw only) is for state guarded some other way; prefer `Update`.
- **Domain events reach the UI through typed output ports**, one interface per protocol in `domain/<proto>/` with a method per event (received UDP datagram, MQTT connected / message / …). There is no string-named `Emit(event, data any)`. The implementation lives in presentation: it is called on whatever goroutine the service is on and applies the event to the screen state via `Window.Update`. A port method must return without waiting for the main thread — services call it while holding their own locks — so it only queues the event, and a flush applies the queue in one `Update` (`docs/mygo-native-ui-migration/design.md`). Services stay unaware of the UI.
- **Do not mutate what a loop is building.** Deleting from a slice inside the loop that builds its rows reads past the end; record the index and change the slice after the loop.
- **Give dynamic children a `Key`** (`ui.Row(c).Key(item.ID)`) when siblings can be inserted, deleted or reordered, so focus/scroll/edit state follows the item. Duplicate keys under one parent are a bug: the app logs them and `ui.Tester` panics.
- **Large collections use the virtualized widgets** (`List`, `Table`, `Tree`, `Outline`), which build only the rows in view — MQTT messages, UDP logs, response bodies and collection trees must not be built row by row in a plain `Column`. The kept-message limits still apply in the application layer.
- **Derived state belongs to application or the state struct, not the view.** Compute a filtered list when its inputs change (`Changed()`), not on every frame.
- **Prefer MyGo's widgets** (tabs, split view, sidebar, select, combobox, dialog, toast, context menu, find bar, …) before writing a custom one; put custom widgets in `presentation/widgets/`.
- **Name elements for tests and screen readers**: an element without text (icon button, input) gets a `Label`, which is also how `ui.Tester` finds it.

## Window and app lifecycle

- One main window: `mygo.NewWindow(mygo.WindowOptions{Title: "Wirexa", StateKey: "main", Content: ui.View(root.view), …})`. `StateKey` makes MyGo restore the window's size and position; it keeps that in its own `window-state.json` in the user data directory, which we never read or write.
- Closing needs no confirmation (nothing holds unsaved work), so there is no equivalent of the Wails `beforeClose` / `ConfirmQuit` two-step. Shutdown work (stop MQTT, UDP listeners and running HTTP requests, clean temp files) runs from the app's quit listeners. Listeners run on the main thread and must not wait on it.
- Light/dark follows the desktop through `c.Theme()`; a saved preference is applied with `mygo.Theme.SetSource` before `App.Run`.
