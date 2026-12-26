# Persistence

Everything the user makes is in one SQLite database, through MyGo's SQLite plugin (`internal/infrastructure/store/`). There are no JSON data files.

## Locations

```
%AppData%\Wirexa\                 the Wails app's data: never read, write or migrate it
%AppData%\Wirexa\v2\
  wirexa.db
  wirexa.db.bak                   the database as it was when the app last started
  wirexa.db.<reason>              a database that was set aside, never deleted by the app
  logs\                           wirexa.log, crash.log
%LocalAppData%\Wirexa\v2\         temp files that can be thrown away
```

`go tool mygo dev` uses `Wirexa Dev` instead of `Wirexa`. `app.go` points `mygo.PathUserData` and `mygo.PathLogs` at `v2` before anything is written; `PathLogs` does not follow `PathUserData` by itself.

## Opening the database

`store.Open` decides what to do; its tests cover every row.

| At startup | What happens | The user is told |
|---|---|---|
| Healthy | Copied to `.bak`, then used | no |
| No database and no backup | Created | no |
| Corrupt (`SQLITE_CORRUPT`, `SQLITE_NOTADB`, or `quick_check` finds something) | Set aside, then restored from `.bak`, or created empty when that is unusable | yes |
| Missing or empty, with a backup | Restored from `.bak`: the app ended halfway through a recovery | yes |
| Another schema version | Set aside, then created empty | yes |
| Cannot be opened, read or written (permissions, lock, I/O) | Nothing is changed and the app does not start | yes |

- **"Cannot be read" is never treated as "does not exist" or "corrupt".**
- `sqlite.Open` succeeds on a corrupt file, and a read-only file opens and reads normally. So startup runs `quick_check` and writes `user_version` back once.
- `wirexa.db-journal` moves together with its database. Left behind, SQLite would apply it to the database put in its place.
- Files are replaced by writing a temp file, syncing it and renaming it.

## Schema

- The statements are in `schema` in `store.go`. **When you change them, raise `schemaVersion`.** Data is not migrated: the old database is set aside. This must be reconsidered before the app is distributed.
- Tables are `STRICT`. Foreign keys are on.
- Rows the user can reorder have a `position`, and their table is an `Ordered[T]` (`ordered.go`), used through `ordered.Service[T]`. A new one needs only its columns and fields. `Move` takes the row to put it before, not an index, and renumbers from 0; gaps after a delete are fine.
- `node` is the tree of HTTP folders and requests: `parent_id` is NULL at the top level, and `request` is the request as JSON, or NULL for a folder. `List` leaves the request out; read it with `Request` when it is opened. `Nodes.Move` is the only way to move, and rejects a request as the parent and a folder into itself.
- `setting` holds single values by key, such as the window's place (`windowStates`).

## Reading and writing

- **One operation is one `TransactionFunc`.** If it fails, SQLite puts everything back; do not write code that undoes or reconciles.
- Repositories return what is stored, and nothing above them caches it. After a change, read the list again and hand the screen the whole of it.
- Do not call the database on the main thread, except from `OnClose` and `WindowStateStore`, which must finish before the process ends (`docs/native-ui.md`). A commit takes about 2 ms.
- **Domain types have no json tags and know nothing of the storage format.** What is stored as JSON goes through a DTO in `store/` that embeds no domain type, with a golden file for the format and a round-trip test that fills every field.
- Passwords and bearer tokens are stored as plain text, and files to send as their full paths.
- Large HTTP responses are temp files under `<user cache>/Wirexa/v2/http-sessions`, not data: they are removed on exit, and what is left at the next start.
