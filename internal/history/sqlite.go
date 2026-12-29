package history

import (
	"database/sql"
	_ "embed"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var schema string

type Store struct {
	db    *sql.DB
	dir   string
	limit int64
}

func cacheDir() (string, error) {
	base := os.Getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "yonsh"), nil
}

func openHistory(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("unsafe history directory")
	}
	if err = os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	// Concurrent first opens can race the journal-mode change. SQLite
	// returns BUSY for that upgrade without observing busy_timeout.
	initLock, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer initLock.Close()
	if err = syscall.Flock(int(initLock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "history.sqlite3")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	err = f.Chmod(0600)
	f.Close()
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_busy_timeout=1500&_journal_mode=WAL&_foreign_keys=on&_txlock=immediate"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	h := &Store{db, dir, historyLimit}
	_, err = db.Exec(schema)
	if err == nil {
		err = h.recover()
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return h, nil
}

func Open() (*Store, error) {
	dir, err := cacheDir()
	if err != nil {
		return nil, err
	}
	return openHistory(dir)
}

func (h *Store) Close() error { return h.db.Close() }
