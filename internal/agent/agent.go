package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gorilla/websocket"
	p "hayate/internal/protocol"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type State struct {
	Online  bool     `json:"online"`
	Running *p.Task  `json:"running,omitempty"`
	Waiting *p.Task  `json:"waiting,omitempty"`
	Last    *p.Task  `json:"last,omitempty"`
	Pending []p.Task `json:"pending"`
	Problem string   `json:"problem,omitempty"`
}
type Client struct {
	Engine             Engine
	ID, Host, URL, Dir string
	mu                 sync.Mutex
	state              State
	cancel             context.CancelFunc
	stopID             string
	wake               chan struct{}
}

func (c *Client) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
func (c *Client) load() error {
	c.wake = make(chan struct{}, 1)
	if err := os.MkdirAll(c.Dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(c.Dir, "outbox.json")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &c.state.Pending); err != nil {
		return err
	}
	return nil
}
func (c *Client) save() {
	b, err := json.Marshal(c.state.Pending)
	path := filepath.Join(c.Dir, "outbox.json")
	if err == nil {
		err = os.WriteFile(path+".tmp", b, 0600)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		log.Print("outbox: ", err)
	}
}
func (c *Client) start(t p.Task) {
	ctx, stop := context.WithTimeout(context.Background(), 90*time.Second)
	c.cancel = stop
	t.Started = time.Now().Unix()
	t.State = "running"
	running := t
	c.state.Running = &running
	go func() {
		t.Metrics = c.Engine.Run(ctx, t)
		t.State = "done"
		if ctx.Err() == context.Canceled {
			t.State = "cancelled"
			t.Error = "已取消"
		} else if t.Error != "" {
			t.State = "failed"
		}
		stop()
		t.Finished = time.Now().Unix()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.state.Running = nil
		c.cancel = nil
		c.state.Last = &t
		c.state.Pending = append(c.state.Pending, t)
		c.save()
		c.signal()
	}()
}
func (c *Client) request() p.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := p.Request{ID: c.ID, Host: c.Host, WAN: c.Engine.WAN, Bandwidth: c.Engine.Ready(), Version: p.Version, Stop: c.stopID}
	if len(c.state.Pending) > 0 {
		copyTask := c.state.Pending[0]
		r.Report = &copyTask
		return r
	}
	if c.state.Running != nil {
		r.Running = c.state.Running.ID
	}
	if c.state.Waiting != nil {
		v := *c.state.Waiting
		r.Manual = &v
	}
	return r
}
func (c *Client) accept(r p.Request, b p.Reply) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.Online = true
	c.state.Problem = b.Error
	if b.Error != "" {
		if r.Manual != nil {
			c.state.Waiting = nil
		}
		c.stopID = ""
		return
	}
	if b.Ack != "" && len(c.state.Pending) > 0 && b.Ack == c.state.Pending[0].ID {
		c.state.Pending = c.state.Pending[1:]
		c.save()
		c.signal()
	}
	if r.Report != nil {
		return
	}
	if r.Stop == c.stopID {
		c.stopID = ""
	}
	if b.Cancel != "" && c.state.Running != nil && b.Cancel == c.state.Running.ID {
		c.cancel()
	}
	if b.Accepted != "" {
		if c.state.Waiting == nil {
			c.stopID = b.Accepted
		} else if b.Queued {
			// Repeating this same ID is idempotent and keeps LuCI's stop button live.
			c.state.Waiting.ID = b.Accepted
			c.state.Waiting.State = "queued"
		} else {
			c.state.Waiting = nil
		}
	}
	if b.Job != nil && b.Job.Device == c.ID && c.state.Running == nil {
		if b.Job.ID == c.stopID {
			c.signal()
			return
		}
		c.start(*b.Job)
	}
}
func (c *Client) session(ctx context.Context) error {
	dial := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	ws, _, err := dial.DialContext(ctx, c.URL, nil)
	if err != nil {
		return err
	}
	defer ws.Close()
	ws.SetReadLimit(8192)
	for {
		r := c.request()
		ws.SetWriteDeadline(time.Now().Add(4 * time.Second))
		if err := ws.WriteJSON(r); err != nil {
			return err
		}
		var reply p.Reply
		ws.SetReadDeadline(time.Now().Add(7 * time.Second))
		if err := ws.ReadJSON(&reply); err != nil {
			return err
		}
		c.accept(r, reply)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.wake:
		case <-time.After(4 * time.Second):
		}
	}
}
func (c *Client) Run(ctx context.Context, path string) error {
	if err := c.load(); err != nil {
		return err
	}
	if path != "" {
		if f, e := os.Lstat(path); e == nil {
			if f.Mode()&os.ModeSocket == 0 {
				return fmt.Errorf("非 socket 路径")
			}
			if conn, e := net.DialTimeout("unix", path, time.Second); e == nil {
				conn.Close()
				return fmt.Errorf("agent 已运行")
			}
			if e = os.Remove(path); e != nil {
				return e
			}
		}
		ln, err := net.Listen("unix", path)
		if err != nil {
			return err
		}
		defer ln.Close()
		if err = os.Chmod(path, 0600); err != nil {
			return err
		}
		go func() {
			for {
				conn, e := ln.Accept()
				if e != nil {
					return
				}
				go c.serveLocal(conn)
			}
		}()
	}
	backoff := time.Second
	for ctx.Err() == nil {
		err := c.session(ctx)
		c.mu.Lock()
		if c.state.Online {
			backoff = time.Second
		}
		c.state.Online = false
		c.state.Problem = err.Error()
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = min(time.Minute, 2*backoff)
	}
	return nil
}

type Command struct {
	Action string `json:"action"`
	Node   string `json:"node"`
	Mode   p.Mode `json:"mode"`
}

func (c *Client) serveLocal(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	var cmd Command
	if json.NewDecoder(conn).Decode(&cmd) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	res := map[string]any{"id": c.ID, "bandwidth": c.Engine.Ready(), "ok": true}
	fail := func(msg string) { res["ok"] = false; res["error"] = msg }
	switch cmd.Action {
	case "status":
	case "run":
		if c.state.Running != nil || c.state.Waiting != nil {
			fail("已有任务")
			break
		}
		if len(c.state.Pending) >= 64 {
			fail("离线报告已满，等待补报")
			break
		}
		if _, ok := c.Engine.Nodes.ByID[cmd.Node]; !ok || !cmd.Mode.Valid() {
			fail("节点或模式无效")
			break
		}
		t := p.Task{Device: c.ID, ID: p.ID(), Node: cmd.Node, Mode: cmd.Mode, Created: time.Now().Unix(), Source: "luci"}
		if c.state.Online {
			c.state.Waiting = &t
			c.signal()
		} else {
			t.Source = "offline"
			c.start(t)
		}
	case "stop":
		if c.state.Waiting != nil {
			if c.state.Waiting.State == "queued" {
				c.stopID = c.state.Waiting.ID
			}
			c.state.Waiting = nil
		}
		if c.cancel != nil {
			c.cancel()
		}
		c.signal()
	default:
		fail("未知操作")
	}
	res["online"] = c.state.Online
	res["problem"] = c.state.Problem
	res["pending"] = len(c.state.Pending)
	res["last"] = c.state.Last
	res["running"] = c.state.Running
	res["waiting"] = c.state.Waiting
	_ = json.NewEncoder(conn).Encode(res)
}
