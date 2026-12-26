# AGENTS.md

## Rules

- Write code comments and commit messages in Japanese.
- Do not keep backward compatibility or migrate data. Always rewrite the code into its ideal, KISS form.
- **Do not guess MyGo's API.** It changes quickly. Always check it with `go doc github.com/egoist/mygo/ui <Name>` (or `go doc github.com/egoist/mygo <Name>` for the root package), which shows the version `go.mod` pins.

## Read before you work

| When | Read |
|---|---|
| Adding or moving code between layers, wiring in `app.go` | `docs/architecture.md` |
| Changing `internal/presentation/`, the window, startup or shutdown | `docs/native-ui.md` |
| Changing stored data, domain types that are persisted, storage paths or startup loading | `docs/persistence.md` |
| Writing or changing tests | `docs/testing.md` |
| Working on a migration step | `docs/mygo-native-ui-migration/` (`README.md` for the plan and what is left, `design.md` for the target design; it wins over the other docs where they differ) |

Dependency direction: presentation → domain ← application, infrastructure. Only `internal/presentation/` imports `mygo/ui`; `domain` and `application` never import MyGo.

## Commands

Use the `task` commands in `Taskfile.yml` (`task --list` shows them all).

```
task dev                  # run the app, rebuild and restart on changes
task build                # package the app
task test                 # all unit tests
task lint                 # all linters
task format               # format the code
task go:test:window       # startup and shutdown in a real window (Windows)
task licenses             # update THIRD_PARTY_LICENSES.md after changing dependencies
```

- For anything the Taskfile does not cover, call the tool directly, e.g. `go test ./internal/application/http/ -run TestName`.
- Run the MyGo CLI as `go tool mygo` (pinned in `go.mod`), never a globally installed one. Update the library and the CLI to the same version together.
- In a development build, `F12` / `Ctrl+Shift+I` opens the native UI inspector.

## Coding style

- Formatting is gofumpt + goimports (`task go:fmt`); linters are set in `.golangci.yml`. File names are snake_case.
- Tests are `*_test.go`, colocated with the code. Add a regression test with every fix.
- Take UI colors from `c.Theme()` instead of hard-coding them.

## Commits

Conventional Commits with a Japanese description: `fix(mqtt): 未接続のときはトピック欄の Enter で購読しない`. Types: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `ci`, `perf`. The optional scope is the protocol or area (`http`, `mqtt`, `udp`, `store`, `ui`). Commit `go.mod` / `go.sum` together with the source change that caused them.
