// Package store はアプリのデータを 1 つの SQLite データベースに保存する。
package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"

	"github.com/f0reth/Wirexa/internal/domain"
)

const (
	fileName   = "wirexa.db"
	backupName = fileName + ".bak"
	// journalSuffix は、書き込みの途中で落ちたときに SQLite が残すファイルの接尾辞。
	// 次に開いたときに DB へ適用されるので、別の DB の隣に残してはならない。
	journalSuffix = "-journal"

	// SQLite の主結果コード。
	codeCorrupt = 11
	codeNotADB  = 26
)

// schemaVersion はスキーマの版。schema を変えたら増やす。データは移行しない。
const schemaVersion = 4

// openOptions の待ち時間は、ほかのツールが DB をロックしているときに起動を待つ長さになる。
var openOptions = sqlite.OpenOptions{BusyTimeout: time.Second}

var schema = []string{
	"CREATE TABLE setting (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT",
	`CREATE TABLE udp_target (
		id       TEXT PRIMARY KEY,
		position INTEGER NOT NULL,
		name     TEXT NOT NULL,
		host     TEXT NOT NULL,
		port     INTEGER NOT NULL
	) STRICT`,
	`CREATE TABLE mqtt_profile (
		id        TEXT PRIMARY KEY,
		position  INTEGER NOT NULL,
		name      TEXT NOT NULL,
		scheme    TEXT NOT NULL,
		host      TEXT NOT NULL,
		port      INTEGER NOT NULL,
		client_id TEXT NOT NULL,
		username  TEXT NOT NULL,
		password  TEXT NOT NULL,
		use_tls   INTEGER NOT NULL
	) STRICT`,
	`CREATE TABLE mqtt_preset (
		id       TEXT PRIMARY KEY,
		position INTEGER NOT NULL,
		name     TEXT NOT NULL,
		topic    TEXT NOT NULL,
		payload  TEXT NOT NULL,
		qos      INTEGER NOT NULL,
		retain   INTEGER NOT NULL
	) STRICT`,
	// parent_id が NULL なら最上位。request が NULL ならフォルダーで、そうでなければリクエストの JSON。
	`CREATE TABLE node (
		id        TEXT PRIMARY KEY,
		parent_id TEXT REFERENCES node(id) ON DELETE CASCADE,
		position  INTEGER NOT NULL,
		name      TEXT NOT NULL,
		expanded  INTEGER NOT NULL DEFAULT 0,
		request   TEXT
	) STRICT`,
	"CREATE INDEX node_children ON node (parent_id, position)",
}

// Outcome は起動時に開いた DB の由来。Opened 以外は利用者に知らせる。
type Outcome int

const (
	// Opened は前回の DB を開いたか、初回の起動で新しく作ったことを表す。
	Opened Outcome = iota
	// Restored は DB が壊れていたか無くなっていたので、前回の起動時点のコピーから戻したことを表す。
	Restored
	// Reset は DB が壊れていて、コピーも使えないので、空から始めたことを表す。
	Reset
	// VersionChanged はスキーマの版が違うので、空から始めたことを表す。
	VersionChanged
)

// errCorrupt は DB の中身が壊れていることを表す。権限やロックで読めないことは含まない。
var errCorrupt = errors.New("database is corrupt")

// Store は開いた DB。どの goroutine からも使える。
type Store struct {
	db *sqlite.DB
}

// Open は dir の DB を開く。壊れた DB や版の違う DB は、消さずに名前を変えて残す。
// 権限やロックなどで読めないときは、何も変えずにエラーを返す。
func Open(ctx context.Context, dir string, logger domain.Logger) (*Store, Outcome, error) {
	path, backup := filepath.Join(dir, fileName), filepath.Join(dir, backupName)
	exists, err := hasContent(path)
	if err != nil {
		return nil, Opened, err
	}
	if !exists {
		// 復旧の途中で落ちると、コピーだけがある状態になる。空から始めるとデータを失う。
		return restore(ctx, path, backup, Opened, logger)
	}

	db, version, err := openChecked(ctx, path)
	if errors.Is(err, errCorrupt) {
		logger.Error("database is corrupt", "source", "store", "error", err)
		err = setAside(path, "corrupt-"+time.Now().Format("20060102-150405"), logger)
		if err != nil {
			return nil, Opened, err
		}
		return restore(ctx, path, backup, Reset, logger)
	}
	if err != nil {
		return nil, Opened, err
	}
	if version != schemaVersion {
		st, replaceErr := replace(ctx, db, path, fmt.Sprintf("v%d", version), logger)
		return st, VersionChanged, replaceErr
	}

	// 実行中の書き込みがないので、ファイルのコピーで整合したバックアップになる。
	if err = copyFile(path, backup); err != nil {
		// 起動はできるので続ける。前回のコピーは残っている。
		logger.Error("failed to back up the database", "source", "store", "error", err)
	}
	return &Store{db: db}, Opened, nil
}

// Close は DB を閉じる。
func (s *Store) Close() error { return s.db.Close() }

// restore は path に DB がない状態から始める。使えるコピーがあればそれを戻し、
// 壊れているか版が違えば空の DB を作る。コピーがなければ、空の DB を作って fallback を返す。
func restore(ctx context.Context, path, backup string, fallback Outcome, logger domain.Logger) (*Store, Outcome, error) {
	err := rename(path+journalSuffix, path+journalSuffix+".orphan-"+time.Now().Format("20060102-150405"))
	if err != nil {
		return nil, fallback, err
	}
	exists, err := hasContent(backup)
	if err != nil {
		return nil, fallback, err
	}
	if !exists {
		st, createErr := create(ctx, path)
		return st, fallback, createErr
	}

	err = copyFile(backup, path)
	if err != nil {
		return nil, fallback, err
	}
	db, version, err := openChecked(ctx, path)
	if err == nil && version == schemaVersion {
		logger.Info("database was restored from the backup", "source", "store")
		return &Store{db: db}, Restored, nil
	}
	if err != nil && !errors.Is(err, errCorrupt) {
		return nil, fallback, err
	}
	logger.Error("backup is not usable", "source", "store", "version", version, "error", err)
	// コピーは次の起動で上書きされるので、同じ中身のこちらを残す。
	st, err := replace(ctx, db, path, "unusable-backup", logger)
	return st, Reset, err
}

// replace は path の DB を残して、空の DB を作る。db は開いたままなら閉じる。
func replace(ctx context.Context, db *sqlite.DB, path, reason string, logger domain.Logger) (*Store, error) {
	if db != nil {
		if err := db.Close(); err != nil {
			return nil, err
		}
	}
	if err := setAside(path, reason, logger); err != nil {
		return nil, err
	}
	return create(ctx, path)
}

// openChecked は path を開き、壊れていないことを確かめて、スキーマの版を返す。
// 壊れたファイルでも開くこと自体は成功するので、検査を省けない。
func openChecked(ctx context.Context, path string) (db *sqlite.DB, version int64, err error) {
	db, err = sqlite.Open(ctx, path, openOptions)
	if err != nil {
		return nil, 0, classify(err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(classify(err), db.Close())
			db = nil
		}
	}()
	rows, err := db.Query(ctx, "PRAGMA quick_check(1)")
	if err != nil {
		return db, 0, err
	}
	if result := rows.Values[0][0]; result != "ok" {
		return db, 0, fmt.Errorf("%w: %v", errCorrupt, result)
	}
	rows, err = db.Query(ctx, "PRAGMA user_version")
	if err != nil {
		return db, 0, err
	}
	version, ok := rows.Values[0][0].(int64)
	if !ok {
		return db, 0, fmt.Errorf("unexpected user_version: %v", rows.Values[0][0])
	}
	// 同じ値を書いてみる。書き込めない DB も開けて読めるので、ここで見つけないと保存だけが失敗し続ける。
	_, err = db.Execute(ctx, fmt.Sprintf("PRAGMA user_version = %d", version))
	return db, version, err
}

// classify は SQLite が壊れていると判断したエラーに errCorrupt を付ける。
func classify(err error) error {
	if e, ok := errors.AsType[*sqlite.Error](err); ok && (e.Code == codeCorrupt || e.Code == codeNotADB) {
		return fmt.Errorf("%w: %w", errCorrupt, err)
	}
	return fmt.Errorf("failed to open the database: %w", err)
}

// create は path に空の DB を作る。
func create(ctx context.Context, path string) (*Store, error) {
	db, err := sqlite.Open(ctx, path, openOptions)
	if err != nil {
		return nil, fmt.Errorf("failed to create the database: %w", err)
	}
	err = db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		for _, statement := range append(schema, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)) {
			if _, execErr := tx.Execute(statement); execErr != nil {
				return execErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("failed to create the tables: %w", err), db.Close())
	}
	return &Store{db: db}, nil
}

// hasContent は path に空でないファイルがあるかを返す。空のファイルは、作りかけの DB と同じく無いものとする。
func hasContent(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Size() > 0, nil
}

// setAside は DB とそのジャーナルを、上書きしない名前に変えて残す。
func setAside(path, reason string, logger domain.Logger) error {
	dest := path + "." + reason
	for n := 2; ; n++ {
		if _, err := os.Lstat(dest); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		dest = fmt.Sprintf("%s.%s-%d", path, reason, n)
	}
	if err := os.Rename(path, dest); err != nil {
		return err
	}
	logger.Info("database was set aside", "source", "store", "file", filepath.Base(dest))
	return rename(path+journalSuffix, dest+journalSuffix)
}

// rename は path があれば dest に変える。
func rename(path, dest string) error {
	if err := os.Rename(path, dest); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// copyFile は src を dst へ原子的にコピーする。途中で落ちても dst は元のまま残る。
func copyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // 保存先のディレクトリにある自分のファイルだけを渡す
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // 読むだけなので、閉じる失敗は影響しない
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if err == nil {
		// 名前を変える前にディスクへ書く。順序が逆になると、電源断で空のファイルが残り得る。
		err = tmp.Sync()
	}
	err = errors.Join(err, tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		_ = os.Remove(tmp.Name()) //nolint:errcheck // 後始末。失敗は無視してよい
	}
	return err
}
