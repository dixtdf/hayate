package control

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hayate/internal/catalog"
	p "hayate/internal/protocol"
	_ "modernc.org/sqlite"
	"sync"
	"time"
)

type Server struct {
	mu  sync.Mutex
	db  *sql.DB
	cat *catalog.Catalog
}
type txStore struct {
	tx  *sql.Tx
	err error
}

func Open(path string, cat *catalog.Catalog) (*Server, error) {
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`PRAGMA journal_mode=WAL;PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS devices(id TEXT PRIMARY KEY,body TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS tasks(id TEXT PRIMARY KEY,device TEXT,state TEXT,created INTEGER,body TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS recent ON tasks(created DESC);
 CREATE INDEX IF NOT EXISTS device_history ON tasks(device,created DESC);
 CREATE INDEX IF NOT EXISTS active ON tasks(state,created);
 CREATE TABLE IF NOT EXISTS settings(id INTEGER PRIMARY KEY,parallel INTEGER);
 INSERT OR IGNORE INTO settings VALUES(1,3);`)
	if e != nil {
		db.Close()
		return nil, e
	}
	return &Server{db: db, cat: cat}, nil
}
func (s *Server) Close() error { return s.db.Close() }
func (s *Server) atomic(fn func(*txStore) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st := &txStore{tx: tx}
	err = fn(st)
	if st.err != nil {
		return fmt.Errorf("数据库错误: %w", st.err)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (st *txStore) check(err error) {
	if err != nil && st.err == nil {
		st.err = err
	}
}
func (st *txStore) exec(q string, args ...any) {
	if st.err != nil {
		return
	}
	_, e := st.tx.Exec(q, args...)
	st.check(e)
}
func read[T any](st *txStore, q string, args ...any) []T {
	out := []T{}
	rows, err := st.tx.Query(q, args...)
	if err != nil {
		st.check(err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var v T
		var b []byte
		if e := rows.Scan(&b); e != nil {
			st.check(e)
			break
		}
		st.check(json.Unmarshal(b, &v))
		out = append(out, v)
	}
	st.check(rows.Err())
	return out
}
func (st *txStore) devices() []p.Device {
	return read[p.Device](st, "SELECT body FROM devices ORDER BY id")
}
func (st *txStore) device(id string) (p.Device, bool) {
	l := read[p.Device](st, "SELECT body FROM devices WHERE id=?", id)
	if len(l) == 0 {
		return p.Device{}, false
	}
	return l[0], true
}
func (st *txStore) task(id string) (p.Task, bool) {
	l := read[p.Task](st, "SELECT body FROM tasks WHERE id=?", id)
	if len(l) == 0 {
		return p.Task{}, false
	}
	return l[0], true
}
func (st *txStore) parallel() int {
	var n int
	st.check(st.tx.QueryRow("SELECT parallel FROM settings WHERE id=1").Scan(&n))
	return n
}
func (st *txStore) saveDevice(d p.Device) {
	b, e := json.Marshal(d)
	st.check(e)
	st.exec("INSERT OR REPLACE INTO devices VALUES(?,?)", d.ID, string(b))
}
func (st *txStore) saveTask(t p.Task) {
	b, e := json.Marshal(t)
	st.check(e)
	st.exec("INSERT OR REPLACE INTO tasks VALUES(?,?,?,?,?)", t.ID, t.Device, t.State, t.Created, string(b))
}
func (st *txStore) active() []p.Task {
	return read[p.Task](st, "SELECT body FROM tasks WHERE state IN ('queued','running','stopping') ORDER BY created,rowid")
}
func (st *txStore) stop(id, device string, now int64) error {
	t, ok := st.task(id)
	if !ok || device != "" && t.Device != device {
		return errors.New("任务不存在")
	}
	switch t.State {
	case "queued":
		t.State = "cancelled"
		t.Finished = now
	case "running":
		t.State = "stopping"
	default:
		return nil
	}
	st.saveTask(t)
	return nil
}
func dayMinute(now time.Time) int { n := now.In(p.China); return n.Hour()*60 + n.Minute() }
