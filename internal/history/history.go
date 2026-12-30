package history

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const OutputLimit = 64 << 20
const historyLimit = 1 << 30

// Charge a fixed allowance for the ID, timestamps, counters and state fields.
const metadata = 128

// Only the live owner can act on a stop request. Never signal a stored PID.
func (h *Store) recover() error {
	rows, err := h.db.Query(`SELECT id FROM runs WHERE state='running'`)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		f, e := os.Open(filepath.Join(h.dir, id+".lock"))
		if e == nil {
			e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			f.Close()
		}
		if e == nil || os.IsNotExist(e) {
			stale = append(stale, id)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range stale {
		if _, err = h.db.Exec(`UPDATE runs SET state='unknown' WHERE id=? AND state='running'`, id); err != nil {
			return err
		}
		os.Remove(filepath.Join(h.dir, id+".lock"))
	}
	return nil
}

type Record struct {
	h           *Store
	ID          string
	lock        *os.File
	saved       int64
	seq         int64
	OutputIssue string
}

func (r *Record) release() { os.Remove(r.lock.Name()); r.lock.Close() }

type Input struct {
	Mode, Command, Cwd, Shell string
}

func (h *Store) Begin(input Input) (*Record, error) {
	var key [8]byte
	rand.Read(key[:])
	id := fmt.Sprintf("%x", key)
	f, err := os.OpenFile(filepath.Join(h.dir, id+".lock"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	r := &Record{h: h, ID: id, lock: f}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err == nil {
		err = r.reserve(input, nil, 0)
	}
	if err != nil {
		r.release()
		return nil, err
	}
	return r, nil
}

// Serialize eviction and insertion in the same immediate transaction.
func (r *Record) reserve(input Input, p []byte, stream int) error {
	tx, err := r.h.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var used int64
	if err = tx.QueryRow(`SELECT coalesce((SELECT used_bytes FROM usage),(SELECT sum(size_bytes) FROM runs),0)`).Scan(&used); err != nil {
		return err
	}
	need := int64(len(p))
	if stream == 0 {
		need = int64(metadata + len(input.Command) + len(input.Cwd) + len(input.Shell))
	}
	for used+need > r.h.limit {
		var id string
		var size int64
		err = tx.QueryRow(`SELECT id,size_bytes FROM runs WHERE state!='running' ORDER BY rowid LIMIT 1`).Scan(&id, &size)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(`DELETE FROM runs WHERE id=?`, id); err != nil {
			return err
		}
		used -= size
	}
	free := r.h.limit - used
	if stream == 0 {
		if free < need {
			return errors.New("history full")
		}
		_, err = tx.Exec(`INSERT INTO runs(id,started_at,mode,command,cwd,shell,state,size_bytes)
			VALUES(?,?,?,?,?,?,'running',?)`, r.ID, time.Now().UTC().Format(time.RFC3339), input.Mode, input.Command, input.Cwd, input.Shell, need)
	} else {
		if free < need {
			r.OutputIssue = "history_full"
			need = max(0, free)
			p = p[:need]
		}
		if len(p) > 0 {
			_, err = tx.Exec(`INSERT INTO chunks VALUES(?,?,?,?)`, r.ID, r.seq, stream, p)
		}
		if err == nil {
			_, err = tx.Exec(`UPDATE runs SET size_bytes=size_bytes+?,output_issue=NULLIF(?,'') WHERE id=?`, len(p), r.OutputIssue, r.ID)
		}
	}
	if err != nil {
		return err
	}
	// Avoid scanning the full history for each output chunk.
	if _, err = tx.Exec(`INSERT OR REPLACE INTO usage(id,used_bytes) VALUES(1,?)`, used+need); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		r.saved += int64(len(p))
		if len(p) > 0 {
			r.seq++
		}
	}
	return err
}

func (r *Record) Append(stream int, p []byte) {
	if r.OutputIssue != "" {
		return
	}
	if left := OutputLimit - r.saved; int64(len(p)) > left {
		p = p[:left]
		r.OutputIssue = "output_limit"
	}
	if err := r.reserve(Input{}, p, stream); err != nil {
		r.OutputIssue = "storage_error"
	}
}

type Outcome struct {
	State                    string
	ExitCode                 *int
	SourceIssue, OutputIssue string
	StopRequested            bool
}

func (r *Record) Finish(state string, code *int, sourceIssue string) error {
	defer r.release()
	_, err := r.h.db.Exec(`UPDATE runs SET state=?,exit_code=?,source_issue=NULLIF(?,''),output_issue=NULLIF(?,'') WHERE id=?`,
		state, code, sourceIssue, r.OutputIssue, r.ID)
	return err
}

func (h *Store) Stop(id string) error {
	res, err := h.db.Exec(`UPDATE runs SET stop_requested=1 WHERE id=? AND state='running' AND mode='&' AND stop_requested=0`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("not running, already stopping or unknown ID")
	}
	return nil
}

func (r *Record) StopRequested() bool {
	var stop bool
	return r.h.db.QueryRow("SELECT stop_requested FROM runs WHERE id=?", r.ID).Scan(&stop) == nil && stop
}

func (h *Store) Outcome(id string) (Outcome, error) {
	var o Outcome
	err := h.db.QueryRow(
		`SELECT state,exit_code,coalesce(source_issue,''),coalesce(output_issue,''),stop_requested FROM runs WHERE id=?`,
		id,
	).Scan(&o.State, &o.ExitCode, &o.SourceIssue, &o.OutputIssue, &o.StopRequested)
	return o, err
}

type Entry struct {
	ID, Started, Mode, Command string
	Outcome
}

func (h *Store) List(exclude string, visit func(Entry) error) error {
	rows, err := h.db.Query(`SELECT id,started_at,mode,command,state,exit_code,coalesce(source_issue,''),coalesce(output_issue,''),stop_requested FROM runs WHERE id<>? ORDER BY rowid DESC`, exclude)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		if err = rows.Scan(&e.ID, &e.Started, &e.Mode, &e.Command, &e.State, &e.ExitCode, &e.SourceIssue, &e.OutputIssue, &e.StopRequested); err != nil {
			return err
		}
		if err = visit(e); err != nil {
			return err
		}
	}
	return rows.Err()
}

// A single snapshot keeps the status and selected chunks consistent during eviction.
func (h *Store) Replay(id string, stream int, w io.Writer, header func(Outcome)) error {
	rows, err := h.db.Query(`SELECT state,exit_code,coalesce(source_issue,''),coalesce(output_issue,''),stop_requested,data
		FROM runs LEFT JOIN chunks ON run_id=id AND (?=0 OR stream=?) WHERE id=? ORDER BY seq`, stream, stream, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var o Outcome
		var data []byte
		if err = rows.Scan(&o.State, &o.ExitCode, &o.SourceIssue, &o.OutputIssue, &o.StopRequested, &data); err != nil {
			return err
		}
		if !found {
			header(o)
			found = true
		}
		if len(data) > 0 {
			if _, err = w.Write(data); err != nil {
				return err
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if !found {
		return errors.New("unknown history ID")
	}
	return nil
}
