# Architecture

Layered (ports & adapters), all in Go. `main.go` and `app.go` at the repo root assemble the app.

Dependency direction (compile-time imports): presentation → domain ← application, infrastructure.

| Package | Holds | MyGo it may import |
|---|---|---|
| `internal/domain/` | Types, validation, ports (repositories, transports, event sinks), errors. Subpackages per protocol: `http/`, `mqtt/`, `udp/` | none |
| `internal/application/` | Services implementing the use cases, per protocol. Depend only on domain | none |
| `internal/infrastructure/` | Implementations of the domain's ports: `store/` (SQLite), MQTT, HTTP and UDP transports, file logger | `mygo/plugins/sqlite`, in `store/` only |
| `internal/presentation/` | The native UI and the implementations of the event ports. Subpackages per protocol, plus `widgets/` for protocol-agnostic pieces | `mygo/ui`, `mygo/style`; desktop APIs of the root package behind small ports |
| `main.go`, `app.go`, `window_state.go` | Wiring, window and app lifecycle | the root `mygo` package |
| `internal/integration/` | Cross-layer tests behind the `integration` build tag | — |
| `internal/testutil/` | Test helpers shared across packages | — |

Packages appear as the migration brings each protocol back; see `docs/mygo-native-ui-migration/README.md` for what is done.

- Presentation never imports `application` or `infrastructure`. Each screen defines the use-case ports it calls, application services satisfy them structurally, and `app.go` checks that at compile time.
- Paths are resolved in `app.go` and passed down. Lower layers do not ask MyGo for them.

## One owner per state

Never keep the same state in two places. When the owner changes it, the others get a snapshot to show, not a delta to merge.

| State | Owner |
|---|---|
| Tree, profiles, targets, presets, settings | SQLite. The application layer keeps no cache of them |
| Connections, subscriptions, scans, listeners | The application service |
| Received history, unsaved drafts, selection, open dialogs | Signals in presentation |

## Events from services to the UI

- One typed port per protocol in `domain/<proto>/`, implemented in presentation. There are no string event names and no `any` payloads.
- **A port method returns without waiting**, whatever goroutine it is called on. It must not wait for the main thread.
- State changes are sent as one snapshot type that carries everything the screen shows. An error that caused a change is only in that snapshot, not in the next one.
- Payloads stay `[]byte`. Whether to show text or hex is decided when showing them.
- Do not write a log line per received message: it does not keep up with a busy broker.

How presentation applies the events is in `docs/native-ui.md`.
