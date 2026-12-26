# Persistence

> **Outdated.** The new design stores everything in one SQLite database instead of JSON files. Until this file is rewritten, follow `docs/mygo-native-ui-migration/design.md`.

## Storage locations

- **All persistent state lives under a `v2` directory**: `%AppData%\Wirexa\v2\` (`%AppData%\Wirexa Dev\v2\` under `go tool mygo dev`). `app.go` takes the default user data directory, appends `v2`, creates it, and calls `mygo.App.SetPath(mygo.PathUserData, …)` before `App.Run`, so MyGo's own `window-state.json` lands there too. Logs go to `v2\logs` (built from that path, not from `mygo.PathLogs`, which does not follow the override). Paths are resolved in `app.go` and passed down — lower layers do not call MyGo. What sits directly in `%AppData%\Wirexa\` belongs to the Wails app on `main`: never read, write or migrate it. Temp files of cut-off HTTP responses go to the cache directory, also under `v2`: `%LocalAppData%\Wirexa\v2\http-sessions`, built in `app.go` from `mygo.PathCache`. The startup sweep deletes every session directory there without checking whether its owner is alive, so the directory must not be shared with the Wails app (`%LocalAppData%\Wirexa\http-sessions`), which can run at the same time.

## Boundaries between domain types and persistence

- **Domain types are plain business values.** There is no RPC any more, so domain types need no json tags for a wire format; they carry no infrastructure-internal state such as paths or temporary handles, and no UI state (selection, expansion, drafts — that is presentation state).
- **The persistence format is owned by the `storedXxx` DTOs in the infrastructure repositories** (`http/stored_collection.go`, `http/sidebar_layout_repository.go`, `mqtt/profile_repository.go`, `udp/target_repository.go`). The reference for the stored format is each package's `testdata/*.golden.json`.
- **A stored DTO never embeds a domain type at any depth.** The only exception is named basic types such as `udpdomain.PayloadEncoding`. `testutil.AssertNoTypesFrom` checks this.
- **When you add a field to a domain type** that is persisted, also add it to the stored DTO and the conversion functions (`toStoredXxx` / `fromStoredXxx` and the like). A forgotten field is caught by the round-trip tests that fill every field with `testutil.Populate` (`*_RoundTripKeepsEveryField` in each repository), with no change to the tests. A field that is deliberately not persisted is listed, with the reason, in the function that adjusts the round-trip test's expected value (e.g. `persistedCollection`).

## Classification of stored data and recovery policy

Stored data falls into three classes, which decide what happens when a file is corrupt or cannot be read. The full table (when corrupt / when quarantine fails / other read failure, per class) is defined only in the doc comment of `internal/application/store/recovery.go`. Read it before changing persistence or startup loading.

- **Required** (created by the user, cannot be regenerated): `collections/*.json`, `mqtt-profiles/*.json`, `udp-targets/*.json` (`JSONStore`, one file per entity). A bad file is skipped and the rest loads.
- **Best effort** (cannot be regenerated, but work can continue without it): `mqtt-presets.json`. Starts empty.
- **Regenerable** (can be rebuilt from other data or defaults): `sidebar_layout.json` (← collections), `ui-state.json` (← defaults: theme, last MQTT profile, list orders, expanded folders, active request).

Rules:

- `__root__`, which is created automatically at startup, is not recreated as long as its file exists, whether quarantine failed or the file could not be read.
- Corruption (`domain.ErrCorruptData`, not parseable as JSON) and read failure (I/O error) are distinguished, and only corrupt files are quarantined. The classification is decided in one place, `infrastructure.ReadJSONFile`.
- Quarantine always goes through `infrastructure.QuarantineFile` (`<path>.corrupt`, or `<path>.corrupt.<unixnano>` if that already exists).
- "Could not be read" is never treated as "does not exist". Before automatically creating required data, confirm that the file is really absent (`CollectionRepository.Exists`).
- Single-file best effort / regenerable data is read by passing a policy (`PolicyBestEffort` / `PolicyRegenerable`) to `store.LoadSingleFile`.
