# Testing

- Unit tests are colocated with the code (`*_test.go`). Add a regression test with every fix.
- **View tests** replace both the frontend unit tests and the Playwright UI e2e. `ui.NewTester(view, width, height)` runs a view without a window, as fast as a unit test: `tt.Click("Send")`, `tt.Type("…")`, `tt.Key(ui.Ctrl, ui.KeyS)`, `tt.HasText(…)`, `tt.Texts()`, `tt.RightClick` / `tt.ChooseMenuItem`, `tt.SetDark`, `tt.Image()` for snapshots. Elements are found by their text or `Label`. Give the screen fake use-case ports — presentation defines the ports, so a test needs neither application nor infrastructure.
- A view test asserts on both sides: the state/port calls it caused and what the view now shows.
- Async paths (`go` + `Window.Update`) are tested by calling the same state-changing function the `Update` closure calls, then `tt.Frame()`; keep that function separate from the goroutine plumbing so it is reachable.
- **Integration tests** (`internal/integration/`, `integration` build tag) cover the real backend across layers. MQTT tests embed a mochi-mqtt broker (`tools/e2e-broker` starts the same broker standalone for manual checks).
- There is no browser-driven e2e on this branch. What a view test cannot cover (real window, GPU, IME, OS dialogs) is checked by running `task dev`.
