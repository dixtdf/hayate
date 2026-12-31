package control

import (
	"bytes"
	"encoding/json"
	"hayate/internal/catalog"
	p "hayate/internal/protocol"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func testServer(t *testing.T, path string) *Server {
	t.Helper()
	c, e := catalog.Load()
	if e != nil {
		t.Fatal(e)
	}
	if len(c.List) != 596 || len(c.ByID) != 596 {
		t.Fatal("unexpected snapshot")
	}
	s, e := Open(path, c)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func exchange(t *testing.T, s *Server, req p.Request, now time.Time) p.Reply {
	t.Helper()
	r, e := s.syncAgent(req, now.Unix())
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func post(t *testing.T, s *Server, path string, arg any, status int) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(arg)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler(http.NotFoundHandler()).ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	return w
}
func TestDailyRecovery(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.db")
	s := testServer(t, file)
	now := time.Date(2026, 1, 1, 18, 0, 0, 0, time.UTC)
	a, b := p.Request{ID: "a"}, p.Request{ID: "b"}
	exchange(t, s, a, now)
	exchange(t, s, b, now)
	pl := p.Plan{Start: 120, End: 180, IDs: []string{"a", "b"}, Parallel: 2}
	post(t, s, "plan", pl, 200)
	if e := s.Tick(now); e != nil {
		t.Fatal(e)
	}
	if exchange(t, s, a, now).Job != nil {
		t.Fatal("preview mutated schedule")
	}
	pl.Apply = true
	bad := pl
	bad.IDs = []string{"a", "missing"}
	post(t, s, "plan", bad, 400)
	if e := s.Tick(now); e != nil {
		t.Fatal(e)
	}
	if exchange(t, s, a, now).Job != nil {
		t.Fatal("partial transaction applied")
	}
	post(t, s, "plan", pl, 200)
	for _, moment := range []time.Time{now.Add(-time.Minute), now, now} {
		if e := s.Tick(moment); e != nil {
			t.Fatal(e)
		}
	}
	first := exchange(t, s, a, now).Job
	if first == nil || first.Source != "daily" || exchange(t, s, b, now).Job != nil {
		t.Fatal("bad time assignment")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = testServer(t, file)
	a.Report = first
	rtt := 10.0
	a.Report.RTT = &rtt
	for i := 0; i < 2; i++ {
		if exchange(t, s, a, now).Ack != first.ID {
			t.Fatal("missing ack")
		}
	}
	a.Report = nil
	later := now.Add(31 * time.Minute)
	if e := s.Tick(later); e != nil {
		t.Fatal(e)
	}
	if exchange(t, s, a, later).Job != nil || exchange(t, s, b, later).Job == nil {
		t.Fatal("daily schedule after restart")
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM tasks").Scan(&n); err != nil || n != 2 {
		t.Fatalf("expected 2 rows, got %d err=%v", n, err)
	}
	if e := s.Tick(now.Add(24 * time.Hour)); e != nil {
		t.Fatal(e)
	}
	if exchange(t, s, a, now.Add(24*time.Hour)).Job == nil {
		t.Fatal("second day not scheduled")
	}
}
func TestMutualExclusionAndCancellation(t *testing.T) {
	s := testServer(t, ":memory:")
	now := time.Now()
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		exchange(t, s, p.Request{ID: id}, now)
		d := p.Device{ID: id, Name: id, Group: []string{"one", "one", "two", "three", "four"}[i], Node: s.cat.List[[]int{0, 1, 0, 3, 4}[i]].ID, Mode: "latency", Window: 10}
		post(t, s, "device", d, 200)
		post(t, s, "run", p.Task{Device: id}, 200)
	}
	if _, err := s.db.Exec("UPDATE settings SET parallel=2"); err != nil {
		t.Fatal(err)
	}
	job := func(id string) *p.Task { return exchange(t, s, p.Request{ID: id}, now).Job }
	a := job("a")
	if a == nil || job("a") != nil || job("b") != nil || job("c") != nil || job("d") == nil || job("e") != nil {
		t.Fatal("group, node or global lock failed")
	}
	post(t, s, "cancel", a, 200)
	if job("b") != nil {
		t.Fatal("released lock before acknowledgement")
	}
	if exchange(t, s, p.Request{ID: "a", Running: a.ID}, now).Cancel != a.ID {
		t.Fatal("cancel not sent")
	}
	exchange(t, s, p.Request{ID: "a", Report: a}, now)
	if job("b") == nil {
		t.Fatal("lock still held")
	}
	post(t, s, "run", p.Task{Device: "a", Node: "127.0.0.1:99"}, 400)
	post(t, s, "run", p.Task{Device: "a", Mode: "exec"}, 400)
	if e := s.Tick(now.Add(11 * time.Minute)); e != nil {
		t.Fatal(e)
	}
	if exchange(t, s, p.Request{ID: "c"}, now.Add(11*time.Minute)).Job != nil {
		t.Fatal("expired job dispatched")
	}
}
func TestCrossOrigin(t *testing.T) {
	s := testServer(t, ":memory:")
	r := httptest.NewRequest("POST", "/api/v1/run", nil)
	r.Header.Set("Origin", "https://unrelated.invalid")
	w := httptest.NewRecorder()
	s.Handler(http.NotFoundHandler()).ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("cross origin request returned %d", w.Code)
	}
}
