# Native UI

Rules for `internal/presentation/` and for the window and app lifecycle.

## Views and signals

A view runs **once**, on the main thread, and makes elements that last. What changes later is bound to signals. (Articles and code for MyGo 0.x show an immediate-mode API that no longer exists.)

- **State lives in a struct per screen**, whose fields are signals (`ui.NewSignal`, `ui.NewSignalFunc(v, nil)` for slices and structs that `==` does not compare). Its `view()` method builds the elements.
- **Read with `Get` inside a binding, a memo or a `Watch` compute; read with `Peek` in handlers.** A `Get` in the body of a view runs once and never updates: pass `func() string { return … s.name.Get() … }` instead of the value. `tt.Untracked()` finds these in tests.
- **What appears and disappears** goes in `ui.Show(cond, then, otherwise)`; rows go in `ui.For(items, key, row)`. A plain `if` or `for` over a signal's value in a view is evaluated once.
- **Derive with `ui.NewMemo` / `NewMemoFunc`** (a filtered list, a count, whether a button is enabled). Do not keep a second signal in step by hand.
- **React with `ui.Watch(compute, func(now, prev))`** when a change must cause work, such as saving.
- **Replace slices and maps, do not edit them in place**: a signal's value may be in use by the list showing it.
- **Large collections use `ui.List`, `ui.Table` or `ui.Tree`**, which make only the rows in view. Rows of one height use `RowHeight`; logs that follow the newest row use `FollowEnd`, which stops while the user has scrolled away.
- **Keys are stable IDs**, never indexes, so that focus, selection and scrolling follow the item.
- **Colors come from the theme** (`s.Palette.…` in styles, `c.Theme()` in bindings). Never hard-code them.
- **An element without text gets a `Label`**: screen readers and `ui.Tester` find it by that.
- **Screens that are not chosen are `Hidden`, not removed**, so that scrolling and editor state survive switching.
- Report a failed operation with `widgets.NotifyError`, other outcomes with `c.Toast`. Ask before deleting with `ui.AlertDialog`, whose button for it is `Destructive`.
- Icons are Lucide SVGs embedded in `presentation/widgets/lucide/`.
- Prefer MyGo's widgets to writing one. Our own go in `presentation/widgets/`.

## Shape of a protocol screen

`presentation/udp/` is the model for the other protocols.

- `Screen` has `Sidebar()` and `Main()`, which `Shell` places. Each part of it (a form, a list) is a struct of its own with its signals and its view.
- The package declares the interfaces it needs from the services. `app.go` passes the services in. A service that reports events is made by a function given to `New`, which passes it the event sink.
- `New` takes two runners: `async.Go` for network work and the `serial.Queue` for the database.
- **A list of stored items is a `saved.List[T]`** (`presentation/saved/`): it loads, selects, reorders and deletes. What is special to a screen (the edit dialog, what a selection does) stays in the screen.
- **A change to stored items returns the whole list after the change**, and the screen shows that list. The screen does not edit its own copy.
- **Forms do not repeat the validation of the services.** They send what was typed (a port that is not a number becomes 0) and show the error. What was typed stays, and a dialog stays open.
- Enter submits even while the button is disabled, so the handler itself returns when the work is already running.
- When a result arrives, check that what it is for is still there: the dialog may have been closed and another opened.
- A list with the newest row on top sets `KeepOffset` when rows arrive, from whether its top is in view. Read inside the binding, it is already too late.
- **Everything must be reachable at the smallest window (800×600)**, also with the wider fonts of other systems. Rows of controls wrap (`s.Wrap(true)`), one-line text uses `widgets.OneLine`, and each screen has a `FitsSmallestWindow` test.
- Rows with the same buttons name them after the item (`Edit target Alpha`).

## Goroutines and the main thread

- **Signals are touched on the main thread only**: in views, handlers and functions run by `Window.Update`, `Context.Post` or `Context.After`. That is why presentation has no locks.
- **Never block the main thread.** Network, files, the database and `mygo.Dialog.*` (which waits for the user) run in a goroutine that posts the result back. Use `async.Run`, with the `serial.Queue` for saves and `async.Go` for what may run side by side. Take the context with `ui.Current()` before starting the goroutine; it panics inside one. The exceptions are dialogs before the window opens, and the saves in `OnClose` and `WindowStateStore` described below.
- `Window.Update` returns without waiting for the function.
- **Changes the user makes are saved through the one `serial.Queue`**, in order, so that a later save never lands before an earlier one.

### Frequent events

Received messages go through an `async.Queue` and are applied together, 50 ms after the first one arrives. That kept the UI responsive at 20,000 messages a second.

| | Limit | When full |
|---|---|---|
| Queue | MQTT messages 5,000, scanned topics 5,000, UDP 500 | Drop the new ones |
| History | MQTT messages 5,000, topics 500, UDP 500 | Drop the oldest |

- State changes are never dropped (`PushAlways`). They wait in the same queue as the messages, so that their order holds.
- Events of a connection the screen no longer has are ignored when applied: messages can arrive after a disconnect.
- The screen is told how many were dropped, and says so.
- Tests run in `testing/synctest`, where the 50 ms pass at once.

## Text input and editors

`ui/editor` puts text that an IME is still composing into its `Buffer`; `ui.TextInput` does not change its value until the text is committed.

- Watch both `State.Version()` and `State.Composing()`. Do not autosave or validate while composing.
- Sending and the save on exit use the `Buffer` as it is, composing or not: what the user sees is what is used.

## Startup

In `main.go` and `app.go`: single-instance lock → data directory → logger → database → services → window.

- What fails before the window opens is shown in a dialog, and the app exits with code 1. A GUI app has no console, so a log line alone reaches nobody.
- MyGo's own files (`crash.log`) follow the paths set with `mygo.App.SetPath`, which must happen before `App.Run`.
- The title of `mygo.Dialog` windows is the app's name; the `title` argument of `Dialog.Error` is the heading inside.

## Shutdown

Closing the window, `App.Quit()` and Ctrl+C all make `App.Run` return, and `app.close` cleans up after it: stop MQTT, UDP and HTTP, clear temp files, close the database.

- **When Windows logs off, the process may end before `App.Run` returns.** Anything that must survive, such as a draft whose autosave is pending, is saved in the window's `OnClose`: queue it for the saving goroutine and wait until the queue is empty.
- **The saving goroutine never waits for the main thread**, which is waiting for it in `OnClose`.
- **After `App.Run` returns, functions passed to `Window.Update` never run.** Cleanup must not wait for one.
- **Every wait in the cleanup has a limit.** The next launch waits for this process to exit, without a limit of its own, so a cleanup that hangs keeps the app from opening again.
- Cleanup may be skipped altogether, so the next launch also clears old temp files.
- MyGo does not handle Ctrl+C on Windows; `quitOnInterrupt` does.
