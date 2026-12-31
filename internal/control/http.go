package control

import (
	"encoding/json"
	"errors"
	"github.com/gorilla/websocket"
	p "hayate/internal/protocol"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func send(w http.ResponseWriter, data any, e error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if e != nil {
		w.WriteHeader(400)
		data = map[string]string{"error": e.Error()}
	}
	_ = json.NewEncoder(w).Encode(data)
}
func sameHost(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, e := url.Parse(o)
	return e == nil && strings.EqualFold(u.Host, r.Host)
}
func (s *Server) Handler(static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { send(w, map[string]string{"version": p.Version}, nil) })
	mux.HandleFunc("GET /api/v1/nodes", func(w http.ResponseWriter, r *http.Request) { send(w, s.cat.List, nil) })
	mux.HandleFunc("GET /api/v1/agent/ws", s.socket)
	mux.HandleFunc("GET /api/v1/state", func(w http.ResponseWriter, r *http.Request) {
		state := map[string]any{"now": time.Now().Unix(), "version": p.Version}
		e := s.atomic(func(st *txStore) error {
			devices := st.devices()
			state["devices"] = devices
			state["parallel"] = st.parallel()
			state["active"] = st.active()
			last := map[string]p.Task{}
			for _, d := range devices {
				l := read[p.Task](st, "SELECT body FROM tasks WHERE device=? AND state NOT IN ('running','stopping','queued') ORDER BY created DESC,rowid DESC LIMIT 1", d.ID)
				if len(l) > 0 {
					last[d.ID] = l[0]
				}
			}
			state["last"] = last
			return nil
		})
		send(w, state, e)
	})
	mux.HandleFunc("GET /api/v1/history", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		var out []p.Task
		e := s.atomic(func(st *txStore) error {
			out = read[p.Task](st, "SELECT body FROM tasks WHERE (?='' OR device=?) AND state NOT IN ('running','stopping','queued') ORDER BY created DESC,rowid DESC LIMIT 100 OFFSET ?", q.Get("device"), q.Get("device"), max(0, offset))
			return nil
		})
		send(w, out, e)
	})
	mux.HandleFunc("POST /api/v1/{action}", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "JSON required", 415)
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
		var out any = map[string]bool{"ok": true}
		err := s.atomic(func(st *txStore) error {
			switch r.PathValue("action") {
			case "device":
				var x p.Device
				if err := dec.Decode(&x); err != nil {
					return err
				}
				d, ok := st.device(x.ID)
				if !ok {
					return errors.New("设备不存在")
				}
				if err := s.check(x); err != nil {
					return err
				}
				d.Name = strings.TrimSpace(x.Name)
				d.Group = strings.TrimSpace(x.Group)
				d.Node = x.Node
				d.Mode = x.Mode
				d.Daily = x.Daily
				d.Minute = x.Minute
				d.Window = x.Window
				st.configure(d)
			case "run":
				var x p.Task
				if err := dec.Decode(&x); err != nil {
					return err
				}
				d, ok := st.device(x.Device)
				if !ok {
					return errors.New("请选择客户端")
				}
				t, e := s.manual(st, d, x, "web", time.Now().Unix())
				out = t
				return e
			case "cancel":
				var x p.Task
				if err := dec.Decode(&x); err != nil {
					return err
				}
				return st.stop(x.ID, "", time.Now().Unix())
			case "plan":
				var x p.Plan
				if err := dec.Decode(&x); err != nil {
					return err
				}
				list, e := s.plan(st, x)
				out = list
				return e
			default:
				return errors.New("未知操作")
			}
			return nil
		})
		send(w, out, err)
	})
	mux.Handle("GET /", static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") && !sameHost(r) {
			http.Error(w, "origin", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	u := websocket.Upgrader{CheckOrigin: sameHost}
	c, e := u.Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer c.Close()
	c.SetReadLimit(8192)
	for {
		var req p.Request
		c.SetReadDeadline(time.Now().Add(45 * time.Second))
		if e := c.ReadJSON(&req); e != nil {
			if !errors.Is(e, io.EOF) && websocket.IsUnexpectedCloseError(e, 1000, 1001, 1006) {
				log.Print(e)
			}
			return
		}
		resp, e := s.syncAgent(req, time.Now().Unix())
		if e != nil {
			resp = p.Reply{Error: e.Error()}
		}
		c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if c.WriteJSON(resp) != nil {
			return
		}
	}
}
