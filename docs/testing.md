# Testing

Tests are colocated with the code (`*_test.go`). Add a regression test with every fix.

| What | How | Command |
|---|---|---|
| Domain, application | Unit tests with fakes of the domain's ports | `task test` |
| Storage | The real SQLite, opened with `store.Open` in `t.TempDir()`, not a fake | `task test` |
| Screens | View tests with `ui.NewTester` | `task test` |
| Startup and shutdown | The built app in a real window (`window` build tag, Windows only; windows appear on screen) | `task go:test:window` |
| Across layers | Services, and whole screens (`*_screen_test.go`), against embedded servers and the real database (`integration` build tag) | `task go:test:integration` |
| IME, OS dialogs, feel | By hand | `task dev` |

CI runs the unit and integration tests on Ubuntu with `-race`, and those and the window tests on Windows, which is what we ship for.

## View tests

`ui.NewTester(view, width, height)` runs a view without a window: `tt.Click("Send")`, `tt.Type("…")`, `tt.Key(ui.Ctrl, ui.KeyS)`, `tt.HasText(…)`. Elements are found by their text or `Label`. Presentation defines the ports it calls, so give it fakes.

- Check both sides: which port calls were made, and what the view now shows.
- End with `tt.Untracked()` being empty: it lists reads that will never update.
- `mygo.Theme`, dialogs and the like wait for a running app when called off the main goroutine, so a test that calls them hangs. Keep them behind a port.
- Time does not pass by itself. `tt.Advance(d)` runs `Context.After` timers.
- Screens are tested through `presentation/uitest`: `uitest.Run` puts the sidebar and the main part in one view inside `testing/synctest`, and `Click`, `Fill`, `Choose`, `Want` fail the test themselves. It also fails on anything focusable without a name, in every state the tests pass through.
- Run a view that uses goroutines or `async.Queue` in `testing/synctest`: `synctest.Wait()` (after `time.Sleep(async.Interval)` for queued events), then `tt.Frame()`. `tt.Image()` hangs there: take pictures outside it.

## Concurrency

- Run with `-race` what goroutines share: `task go:test:race` (needs gcc on Windows).
- Do not wait with a fixed `time.Sleep` for something to happen. Block a fake on a channel to hold a state, and poll with a deadline for a result.
- To check that something does *not* happen, let the goroutines finish first with `testing/synctest` (`synctest.Wait()`).
- Confirm that a new test can fail: break the code it guards and see it fail.

## Real windows

`lifecycle_windows_test.go` starts the app with its own name and `%AppData%`, so it touches neither the user's data nor a running Wirexa. It sends messages only to windows of the process it started. Keep both when adding cases.

`tools/e2e-broker` starts an MQTT broker for checks by hand, with HTTP endpoints to publish, drop clients and refuse subscriptions.
