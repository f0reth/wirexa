# Architecture

Layered (ports & adapters), all in Go. `main.go` and `app.go` at the repo root assemble the app.

Dependency direction (compile-time imports): presentation → domain ← application, infrastructure.

- `internal/domain/` — types, output port interfaces (repositories, transports, event sinks, …), errors. No dependencies on other layers, **MyGo included**. Subpackages per protocol: `http/`, `mqtt/`, `udp/`.
- `internal/application/` — services implementing use cases (`http/`, `mqtt/`, `udp/`, `store/`). Depend only on domain ports. Must not import MyGo.
- `internal/infrastructure/` — implementations of the domain's output ports: `JSONStore[T]` (generic per-entity JSON file persistence with atomic writes) wrapped by repositories, paho MQTT client factory, HTTP `NetClient`, UDP socket, file logger (lumberjack). Must not import `mygo/ui`.
- `internal/presentation/` — the native UI. **The only layer that imports `github.com/egoist/mygo/ui`**, and it never imports `application` or `infrastructure`: each file defines the use-case input ports it calls (`HTTPRequestUseCase`, `MQTTProfileUseCase`, …), application services satisfy them structurally, and `app.go` checks that at compile time (same rule the Wails adapters followed). Subpackages per protocol (`http/`, `mqtt/`, `udp/`), plus `widgets/` for protocol-agnostic pieces built on `ui`.
- `internal/integration/` — cross-layer tests behind the `integration` build tag.
- `internal/testutil/` — test helpers shared across packages (`Populate`, `AssertNoTypesFrom`, …).

Wiring lives in `app.go`: build infrastructure → application services → presentation state, then open the window inside `mygo.App.WhenReady`. Only `main.go` / `app.go` import the root `mygo` package for app and window lifecycle; presentation may use it for desktop APIs (`mygo.Dialog`, `mygo.Clipboard`, `mygo.Shell`) behind small ports so views stay testable.
