# AGENTS.md

This file provides guidance to coding agents working with code in this repository.

## Overview

Wirexa is a desktop app (Windows-focused) for network testing: HTTP requests/collections, MQTT client, UDP send/listen, and an OpenAPI viewer.

**This branch (`feat/mygo-native-ui`) rebuilds the app on [MyGo](https://github.com/egoist/mygo) using its native UI only.** The whole app is Go: the interface is written with package `github.com/egoist/mygo/ui` and drawn by MyGo on the GPU (Direct3D 11 on Windows). `main` stays on Wails v2 + SolidJS; do not port Wails-specific code back and forth.

Code comments and commit messages are written in Japanese — follow that convention.

This is an internal tool that is still under development, so do not keep backward compatibility or migrate data. Always rewrite the code into its ideal, KISS form.

## Hard rules for this branch

- **Native UI only.** Every window is created with `mygo.WindowOptions.Content` (`ui.View(...)`). Do not use the web side of MyGo: no `WindowOptions.URL`, no `mygo.Bind`, no `mygo.NewEvent`, no `mygo generate`, no `mygo.config.ts`, no webview.
- **Go only.** No HTML, CSS, JavaScript or TypeScript, and no bun/npm/Vite/Biome/Vitest/Playwright. The configuration is `mygo.json` (JSON), not `mygo.config.ts`.
- **No cgo.** MyGo is pure Go; keep the app building with `CGO_ENABLED=0` (the exception is `go test -race`, which needs cgo by itself).
- **No Wails.** Nothing new may import `github.com/wailsapp/wails`. What is left of it is listed under "Migration status" and is to be deleted, not adapted.
- **Look things up in MyGo's docs, do not guess its API.** MyGo is young (v0.2.x) and changes quickly. The reference is `docs/` in the MyGo repository at the version `go.mod` pins: `docs/ui/README.md` (index of every widget and guide), `docs/ui/views.md`, `docs/ui/layout.md`, `docs/ui/testing.md`, `docs/windows.md`, `docs/app.md`, `docs/native.md`, `docs/menus.md`, `docs/cli.md`, `docs/configuration.md`. `examples/gallery` and `examples/counter-native` are the working samples. `go doc github.com/egoist/mygo/ui <Name>` shows the pinned API.

## Migration status

The branch was cut from `main`, so the tree still contains the Wails app. Until the items below are done, the Wails pieces are dead weight, not a pattern to follow. Remove an item from this list in the commit that finishes it, and delete this section when the list is empty.

- [ ] Add MyGo: `go get github.com/egoist/mygo@latest` and the CLI as a tool, `go get -tool github.com/egoist/mygo/cmd/mygo@latest`. Add `mygo.json` and `resources/icon.png` (from `build/appicon.png`), and ignore `/.mygo/` and `mygo_windows_*.syso` in `.gitignore`.
- [ ] Rewrite `main.go` / `app.go` for MyGo (`mygo.App.WhenReady`, `mygo.NewWindow`, `mygo.App.Run`); drop `//go:embed frontend/dist`.
- [ ] Build `internal/presentation/` (see Architecture) protocol by protocol: HTTP, MQTT, UDP, OpenAPI, log viewer.
- [ ] Delete `internal/adapters/` (Wails-bound handlers), `internal/infrastructure/wails_emitter.go`, `window_manager.go` / `window_state.go` (replaced by `WindowOptions.StateKey`), and the `window-state.json` rows in `internal/application/store/recovery.go`.
- [ ] Delete `frontend/`, `wails.json`, `build/windows/`, `tools/gen-events/` and the generated `wails-events.ts` flow; drop Wails from `go.mod`.
- [ ] Switch `Taskfile.yml` (`dev`, `build`, remove `wails:generate`, `go:generate:events` and every `frontend:*` task) and `.github/workflows/` (remove the bun jobs, the bindings freshness check and the `frontend/dist` stub; release with `go tool mygo build`).
- [ ] Update `.claude/skills/` that assume the Wails/SolidJS frontend (`frontend-unit-test-review`, `e2e-test-review`, …), `licenses.tpl` / `task licenses` (Go only), and `docs/`.

## Commands

Starting the dev environment, building, formatting, linting and testing all go through **`task` commands defined in Taskfile.yml** (`task --list` shows them all). The Taskfile is the source of truth; the MyGo commands the tasks wrap are:

```
# Whole project (target state — see Migration status for the Taskfile switch)
task dev      # go tool mygo dev    (build, run, rebuild and restart on .go / mygo.json / resource changes)
task build    # go tool mygo build  (packages into build/<os>-<arch>/: Wirexa.exe and an NSIS installer on Windows)
task test     # Go unit tests, view tests included
task lint     # go:vet, go:lint, go:lint:integration
task format   # go:fmt
task licenses # regenerate THIRD_PARTY_LICENSES.md

# Go (repo root) — these exist today and stay as they are
task go:test              # unit tests (go test ./...)
task go:test:race         # unit tests with -race (what CI runs; needs cgo/gcc on Windows)
task go:test:integration  # integration tests (build tag required)
task go:vet               # go vet ./...
task go:lint              # golangci-lint run
task go:lint:integration  # golangci-lint over internal/integration with the integration build tag
task go:fmt               # golangci-lint fmt (gofumpt, goimports)
```

For anything the Taskfile does not cover, call the tool directly: `go test ./internal/application/http/ -run TestName`, `go tool mygo doctor` (checks the machine), `go tool mygo build -debug` (keeps the UI inspector).

The MyGo CLI is pinned in `go.mod` as a Go tool; always run it as `go tool mygo`, never a globally installed `mygo` or `bunx mygo-cli`. Update the library and the CLI together (`go get github.com/egoist/mygo@<v>` and `go get -tool github.com/egoist/mygo/cmd/mygo@<v>`), then re-read the docs for what changed. MyGo needs Go 1.27.1+.

`go tool mygo dev` runs the app as `Wirexa Dev` with the identifier `<identifier>.dev`, so its data and window state stay apart from the installed app. In a development build, `F12` / `Ctrl+Shift+I` opens the native UI inspector (element tree, box model, frame times, duplicate-key issues).

Go lint is golangci-lint (v7 action in CI). There is no code generation step: the UI calls Go directly, so there are no bindings and no generated event names.

## Coding style

- **Go**: formatting is gofumpt + goimports, applied by `task go:fmt`; `task go:lint` also reports unformatted code as issues. Linter set and settings are in `.golangci.yml`. File names are snake_case.
- **Tests** are `*_test.go`, colocated with the code.
- UI strings, colors and sizes: take colors from `c.Theme()` (it follows the desktop's light/dark appearance) instead of hard-coding them.

## Architecture

Layered (ports & adapters), all in Go. `main.go` and `app.go` at the repo root assemble the app.

Dependency direction (compile-time imports): presentation → domain ← application, infrastructure.

- `internal/domain/` — types, output port interfaces (repositories, transports, emitter, …), event name constants, errors. No dependencies on other layers, **MyGo included**. Subpackages per protocol: `http/`, `mqtt/`, `udp/`, `openapi/`.
- `internal/application/` — services implementing use cases (`http/`, `mqtt/`, `udp/`, `openapi/`, `store/`). Depend only on domain ports. Must not import MyGo.
- `internal/infrastructure/` — implementations of the domain's output ports: `JSONStore[T]` (generic per-entity JSON file persistence with atomic writes) wrapped by repositories, paho MQTT client factory, HTTP `NetClient`, UDP socket, file logger (lumberjack). Must not import `mygo/ui`.
- `internal/presentation/` — the native UI. **The only layer that imports `github.com/egoist/mygo/ui`**, and it never imports `application` or `infrastructure`: each file defines the use-case input ports it calls (`HTTPRequestUseCase`, `MQTTProfileUseCase`, …), application services satisfy them structurally, and `app.go` checks that at compile time (same rule the Wails adapters followed). Subpackages per protocol (`http/`, `mqtt/`, `udp/`, `openapi/`), plus `widgets/` for protocol-agnostic pieces built on `ui`.
- `internal/integration/` — cross-layer tests behind the `integration` build tag.
- `internal/testutil/` — test helpers shared across packages (`Populate`, `AssertNoTypesFrom`, …).

Wiring lives in `app.go`: build infrastructure → application services → presentation state, then open the window inside `mygo.App.WhenReady`. Only `main.go` / `app.go` import the root `mygo` package for app and window lifecycle; presentation may use it for desktop APIs (`mygo.Dialog`, `mygo.Clipboard`, `mygo.Shell`) behind small ports so views stay testable.

### Native UI rules (`internal/presentation/`)

MyGo's UI is immediate mode: the view is a function of state that MyGo calls on the main thread for every frame (after input, after `Window.Update`, while something animates). Elements live for one frame; the state that lasts is ours.

- **State lives in structs, the view only reads it.** Each screen has a state struct (`type mqttScreen struct{…}`) with a `view(c *ui.Context)` method. Anything that must outlive a frame (routers, selections, drafts, fetched data) is a field created once with the state — never create it inside `view`.
- **Events are questions asked while building**: `if ui.Button(c, "Send").Clicked() { s.send() }`. Widgets that edit a value take a pointer (`ui.TextInput(c, &s.url)`); use `Changed()` / `Submitted()` for the work that follows.
- **Never block in the view.** No network, file I/O or waiting on a mutex/channel inside `view` or a click handler. Start a goroutine and bring the result back with `win.Update(func() { s.resp, s.err = resp, err })`, which runs on the main thread and draws a new frame. This applies to `mygo.Dialog.*` too: its methods block until the user answers, so call them from a goroutine.
- **Presentation state is touched on the main thread only** — in the view, or inside `Window.Update`. That is what makes it lock-free. `Window.Invalidate` (redraw only) is for state guarded some other way; prefer `Update`.
- **Domain events reach the UI through `domain.Emitter`.** Its implementation lives in presentation (it replaces `WailsEmitter`): it receives the event on whatever goroutine the service emits from and applies it to the screen state via `Window.Update`. Services keep emitting through the port and stay unaware of the UI.
- **Do not mutate what a loop is building.** Deleting from a slice inside the loop that builds its rows reads past the end; record the index and change the slice after the loop.
- **Give dynamic children a `Key`** (`ui.Row(c).Key(item.ID)`) when siblings can be inserted, deleted or reordered, so focus/scroll/edit state follows the item. Duplicate keys under one parent are a bug: the app logs them and `ui.Tester` panics.
- **Large collections use the virtualized widgets** (`List`, `Table`, `Tree`, `Outline`), which build only the rows in view — MQTT messages, UDP logs, response bodies and collection trees must not be built row by row in a plain `Column`. The kept-message limits still apply in the application layer.
- **Derived state belongs to application or the state struct, not the view.** Compute a filtered list when its inputs change (`Changed()`), not on every frame.
- **Prefer MyGo's widgets** (see `docs/ui/README.md`: tabs, split view, sidebar, select, combobox, dialog, toast, context menu, find bar, …) before writing a custom one; build custom widgets per `docs/ui/custom-widgets.md` and put them in `presentation/widgets/`.
- **Name elements for tests and screen readers**: an element without text (icon button, input) gets a `Label`, which is also how `ui.Tester` finds it.

### Window and app lifecycle

- One main window: `mygo.NewWindow(mygo.WindowOptions{Title: "Wirexa", StateKey: "main", Content: ui.View(root.view), …})`. `StateKey` makes MyGo restore the window's size and position; there is no `window-state.json` of our own.
- Closing with unsaved work: `win.OnClose(func(e *mygo.CloseEvent) { … e.PreventDefault() })` keeps the window open while the UI asks; the confirmed path closes it again. This replaces the Wails `beforeClose` / `ConfirmQuit` two-step. Listeners run on the main thread and must return quickly.
- Light/dark follows the desktop through `c.Theme()`; a saved preference is applied with `mygo.Theme.SetSource` before `App.Run`.
- All persistent state is JSON under the app's user data directory (`%AppData%\Wirexa\`; resolve it with `mygo.App.Path(mygo.PathUserData)` in `app.go` and pass the path down — lower layers do not call MyGo).

### Boundaries between domain types and persistence

- **Domain types are plain business values.** There is no RPC any more, so domain types need no json tags for a wire format; they carry no infrastructure-internal state such as paths or temporary handles, and no UI state (selection, expansion, drafts — that is presentation state).
- **The persistence format is owned by the `storedXxx` DTOs in the infrastructure repositories** (`http/stored_collection.go`, `http/sidebar_layout_repository.go`, `mqtt/profile_repository.go`, `udp/target_repository.go`, `openapi/recent_repository.go`). The reference for the stored format is each package's `testdata/*.golden.json`.
- **A stored DTO never embeds a domain type at any depth.** The only exception is named basic types such as `udpdomain.PayloadEncoding`. `testutil.AssertNoTypesFrom` checks this.
- **When you add a field to a domain type** that is persisted, also add it to the stored DTO and the conversion functions (`toStoredXxx` / `fromStoredXxx` and the like). A forgotten field is caught by the round-trip tests that fill every field with `testutil.Populate` (`*_RoundTripKeepsEveryField` in each repository), with no change to the tests. A field that is deliberately not persisted is listed, with the reason, in the function that adjusts the round-trip test's expected value (e.g. `persistedCollection`).

### Classification of stored data and recovery policy

Stored data falls into three classes, which decide what happens when a file is corrupt or cannot be read. The full table (when corrupt / when quarantine fails / other read failure, per class) is defined only in the doc comment of `internal/application/store/recovery.go`. Read it before changing persistence or startup loading.

- **Required** (created by the user, cannot be regenerated): `collections/*.json`, `mqtt-profiles/*.json`, `udp-targets/*.json` (`JSONStore`, one file per entity). A bad file is skipped and the rest loads.
- **Best effort** (cannot be regenerated, but work can continue without it): `openapi-recents.json`. Starts empty.
- **Regenerable** (can be rebuilt from other data or defaults): `sidebar_layout.json` (← collections).

Rules:

- `__root__`, which is created automatically at startup, is not recreated as long as its file exists, whether quarantine failed or the file could not be read.
- Corruption (`domain.ErrCorruptData`, not parseable as JSON) and read failure (I/O error) are distinguished, and only corrupt files are quarantined. The classification is decided in one place, `infrastructure.ReadJSONFile`.
- Quarantine always goes through `infrastructure.QuarantineFile` (`<path>.corrupt`, or `<path>.corrupt.<unixnano>` if that already exists).
- "Could not be read" is never treated as "does not exist". Before automatically creating required data, confirm that the file is really absent (`CollectionRepository.Exists`).
- Single-file best effort / regenerable data is read by passing a policy (`PolicyBestEffort` / `PolicyRegenerable`) to `store.LoadSingleFile`.

### Testing layout

- Unit tests are colocated with the code (`*_test.go`). Add a regression test with every fix.
- **View tests** replace both the frontend unit tests and the Playwright UI e2e. `ui.NewTester(view, width, height)` runs a view without a window, as fast as a unit test: `tt.Click("Send")`, `tt.Type("…")`, `tt.Key(ui.Ctrl, ui.KeyS)`, `tt.HasText(…)`, `tt.Texts()`, `tt.RightClick` / `tt.ChooseMenuItem`, `tt.SetDark`, `tt.Image()` for snapshots (see `docs/ui/testing.md`). Elements are found by their text or `Label`. Give the screen fake use-case ports — presentation defines the ports, so a test needs neither application nor infrastructure.
- A view test asserts on both sides: the state/port calls it caused and what the view now shows.
- Async paths (`go` + `Window.Update`) are tested by calling the same state-changing function the `Update` closure calls, then `tt.Frame()`; keep that function separate from the goroutine plumbing so it is reachable.
- **Integration tests** (`internal/integration/`, `integration` build tag) cover the real backend across layers. MQTT tests embed a mochi-mqtt broker (`tools/e2e-broker` starts the same broker standalone for manual checks).
- There is no browser-driven e2e on this branch. What a view test cannot cover (real window, GPU, IME, OS dialogs) is checked by running `task dev`.

## Commits

Subjects follow Conventional Commits with a Japanese description: `fix(mqtt): 未接続のときはトピック欄の Enter で購読しない`, `test(ui): …`, `docs: …`. Types in use are `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `ci`, `perf`; the scope is the protocol or area (`http`, `mqtt`, `udp`, `openapi`, `store`, `ui`) and is optional. Commit `go.mod` / `go.sum` changes together with the source change that caused them.
