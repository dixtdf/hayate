package agent

import (
	"context"
	"encoding/json"
	"hayate/internal/catalog"
	"hayate/internal/control"
	p "hayate/internal/protocol"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) (*catalog.Catalog, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/speed/File(1G).dl":
			if r.URL.Query().Get("key") != "fixture" {
				w.WriteHeader(403)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(make([]byte, 128*1024))
		case "/speed/doAnalsLoad.do":
			if r.Header.Get("Key") != "1-fixture" || r.Method != "POST" {
				w.WriteHeader(403)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(400)
				return
			}
			_, err = io.Copy(io.Discard, f)
			f.Close()
			if err != nil {
				w.WriteHeader(400)
				return
			}
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	ip, port, _ := net.SplitHostPort(addr)
	n := catalog.Node{ID: addr, IP: ip, Port: port, Name: "test"}
	return &catalog.Catalog{List: []catalog.Node{n}, ByID: map[string]catalog.Node{n.ID: n}}, addr
}
func TestLocalTransfer(t *testing.T) {
	_, addr := fixture(t)
	for _, mode := range []p.Mode{"download", "upload"} {
		speed, n, e := transfer(context.Background(), http.DefaultClient, addr, "fixture", mode, 2*time.Second, 3<<20)
		if e != nil || speed <= 0 || n <= 0 || n > 3<<20 {
			t.Fatalf("%s rate=%f bytes=%d error=%v", mode, speed, n, e)
		}
		if _, _, e = transfer(context.Background(), http.DefaultClient, addr, "invalid", mode, time.Second, 3<<20); e == nil {
			t.Fatal("failed session reported as success")
		}
	}
}
func TestNoSession(t *testing.T) {
	cat, addr := fixture(t)
	m := (Engine{Nodes: cat}).Run(context.Background(), p.Task{Node: addr, Mode: "full"})
	if m.Error == "" || m.RTT == nil || *m.RTT < 0 || m.Down != 0 || m.Up != 0 {
		t.Fatal(m)
	}
}
func TestJoinRunAndReplay(t *testing.T) {
	cat, addr := fixture(t)
	s, e := control.Open(":memory:", cat)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ws := httptest.NewServer(s.Handler(http.NotFoundHandler()))
	defer ws.Close()
	dir := t.TempDir()
	c := &Client{ID: "test", Dir: dir, Host: "router", Engine: Engine{Nodes: cat}, URL: "ws" + strings.TrimPrefix(ws.URL, "http") + "/api/v1/agent/ws"}
	if e = c.load(); e != nil {
		t.Fatal(e)
	}
	call := func(cmd Command) {
		left, right := net.Pipe()
		defer right.Close()
		go c.serveLocal(left)
		if e := json.NewEncoder(right).Encode(cmd); e != nil {
			t.Fatal(e)
		}
		var v struct {
			OK bool `json:"ok"`
		}
		if e := json.NewDecoder(right).Decode(&v); e != nil || !v.OK {
			t.Fatal("rpc", e)
		}
	}
	call(Command{Action: "run", Node: addr, Mode: "latency"})
	wait := func(check func() bool) {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if check() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("deadline exceeded")
	}
	wait(func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.state.Pending) == 1 })
	if _, e = os.Stat(filepath.Join(dir, "outbox.json")); e != nil {
		t.Fatal(e)
	}
	next := &Client{ID: c.ID, Dir: dir, Host: c.Host, Engine: c.Engine, URL: c.URL}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- next.Run(ctx, "") }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	history := func() []p.Task {
		resp, err := http.Get(ws.URL + "/api/v1/history")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var rows []p.Task
		if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	wait(func() bool { return len(history()) == 1 })
	wait(func() bool {
		next.mu.Lock()
		defer next.mu.Unlock()
		return next.state.Online && len(next.state.Pending) == 0
	})
	c = next
	call(Command{Action: "run", Node: addr, Mode: "latency"})
	wait(func() bool { return len(history()) == 2 })
	rows := history()
	if rows[0].Source != "luci" || rows[1].Source != "offline" || rows[0].State != "done" || rows[0].RTT == nil || *rows[0].RTT < 0 {
		t.Fatalf("bad history: %+v", rows)
	}
}
