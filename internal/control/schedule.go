package control

import (
	"errors"
	"fmt"
	p "hayate/internal/protocol"
	"regexp"
	"strings"
	"time"
)

var validID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func (s *Server) check(d p.Device) error {
	_, ok := s.cat.ByID[d.Node]
	if !ok {
		return errors.New("请指定目录内节点")
	}
	if !d.Mode.Valid() || strings.TrimSpace(d.Name) == "" || len(d.Name) > 160 || len(d.Group) > 160 {
		return errors.New("无效的名称、分组或测试模式")
	}
	if d.Minute < 0 || d.Minute >= 1440 || d.Window <= 0 || d.Minute+d.Window > 1440 {
		return errors.New("每日时间或补测窗口超出当天")
	}
	return nil
}
func (s *Server) plan(st *txStore, x p.Plan) ([]p.Device, error) {
	if x.Start < 0 || x.End > 1440 || x.End <= x.Start || x.Parallel < 1 || x.Parallel > 12 || len(x.IDs) == 0 {
		return nil, errors.New("请选择设备和有效的同日时间窗口，并发范围 1–12")
	}
	if len(x.IDs) > x.End-x.Start {
		return nil, errors.New("每台设备至少预留一分钟，请扩大窗口")
	}
	out := []p.Device{}
	seen := map[string]bool{}
	for i, id := range x.IDs {
		d, ok := st.device(id)
		if !ok || seen[id] {
			return nil, errors.New("未知或重复设备")
		}
		seen[id] = true
		d.Daily = true
		d.Minute = x.Start + (x.End-x.Start)*i/len(x.IDs)
		d.Window = x.End - d.Minute
		if x.Mode != "" {
			d.Mode = x.Mode
		}
		if x.Node != "" {
			d.Node = x.Node
		}
		if err := s.check(d); err != nil {
			return nil, err
		}
		if x.Apply {
			st.configure(d)
		}
		out = append(out, d)
	}
	if x.Apply {
		st.exec("UPDATE settings SET parallel=? WHERE id=1", x.Parallel)
	}
	return out, nil
}

// A queued daily job belongs to its old time slot. Replanning must not
// dispatch it early or repeat a job that already started today.
func (st *txStore) configure(d p.Device) {
	for _, a := range st.active() {
		if a.Device == d.ID && a.Source == "daily" && a.State == "queued" {
			st.exec("DELETE FROM tasks WHERE id=? AND state='queued'", a.ID)
			d.LastDay = ""
		}
	}
	st.saveDevice(d)
}
func (st *txStore) expire(now int64) {
	for _, t := range st.active() {
		if now >= t.Until {
			switch t.State {
			case "queued":
				t.State = "expired"
				t.Error = "未在窗口内领取任务"
			case "stopping":
				t.State = "cancelled"
			default:
				t.State = "timeout"
				t.Error = "执行超时，等待离线报告"
			}
			t.Finished = now
			st.saveTask(t)
		}
	}
}
func (s *Server) Tick(now time.Time) error {
	return s.atomic(func(st *txStore) error {
		st.expire(now.Unix())
		m, day := dayMinute(now), p.Day(now)
		for _, d := range st.devices() {
			if !d.Daily || d.LastDay >= day || m < d.Minute || m >= d.Minute+d.Window {
				continue
			}
			t := newTask(d, d.Mode, d.Node, "daily", now.Unix())
			n := now.In(p.China)
			t.Until = time.Date(n.Year(), n.Month(), n.Day(), 0, d.Minute+d.Window, 0, 0, p.China).Unix()
			st.saveTask(t)
			d.LastDay = day
			st.saveDevice(d)
		}
		return nil
	})
}
func newTask(d p.Device, mode p.Mode, node, source string, now int64) p.Task {
	return p.Task{ID: p.ID(), Device: d.ID, Group: d.Group, Node: node, Mode: mode, Created: now, Until: now + 600, State: "queued", Source: source}
}
func (s *Server) manual(st *txStore, d p.Device, t p.Task, source string, now int64) (p.Task, error) {
	if t.Node == "" {
		t.Node = d.Node
	}
	if t.Mode == "" {
		t.Mode = d.Mode
	}
	if _, ok := s.cat.ByID[t.Node]; !ok || !t.Mode.Valid() {
		return p.Task{}, errors.New("无效节点或模式")
	}
	task := newTask(d, t.Mode, t.Node, source, now)
	if source == "luci" && validID.MatchString(t.ID) {
		if old, ok := st.task(t.ID); ok {
			if old.Device != d.ID {
				return p.Task{}, errors.New("任务 ID 冲突")
			}
			return old, nil
		}
		task.ID = t.ID
	}
	n := 0
	for _, a := range st.active() {
		if a.Device == d.ID && a.State == "queued" {
			n++
			if a.Mode == task.Mode && a.Node == task.Node && a.Source != "daily" {
				return a, nil
			}
		}
	}
	if n >= 8 {
		return p.Task{}, errors.New("客户端队列已满")
	}
	st.saveTask(task)
	return task, nil
}
func (st *txStore) claim(d p.Device, now int64) *p.Task {
	var candidate *p.Task
	busy := []p.Task{}
	for _, a := range st.active() {
		if a.State != "queued" {
			if a.Device == d.ID {
				return nil
			}
			busy = append(busy, a)
			continue
		}
		if a.Device == d.ID && a.Until > now && (candidate == nil || candidate.Source == "daily" && a.Source != "daily") {
			v := a
			candidate = &v
		}
	}
	if candidate == nil || len(busy) >= st.parallel() {
		return nil
	}
	for _, a := range busy {
		if a.Node == candidate.Node || d.Group != "" && d.Group == a.Group {
			return nil
		}
	}
	candidate.Group = d.Group
	candidate.State = "running"
	candidate.Started = now
	candidate.Until = now + 120
	st.saveTask(*candidate)
	return candidate
}
func (s *Server) report(st *txStore, d p.Device, r p.Task, now int64) error {
	if !validID.MatchString(r.ID) || len(r.Error) > 1024 || r.Bytes < 0 || (r.RTT != nil && *r.RTT < 0) || r.Up < 0 || r.Down < 0 || (r.Loss != nil && (*r.Loss < 0 || *r.Loss > 100)) {
		return errors.New("无效报告")
	}
	t, ok := st.task(r.ID)
	if !ok {
		if _, known := s.cat.ByID[r.Node]; !known || r.Source != "offline" || !r.Mode.Valid() {
			return errors.New("任务不存在")
		}
		t = newTask(d, r.Mode, r.Node, "offline", now)
		t.ID = r.ID
		t.Started = r.Started
		t.Created = r.Started
	} else if t.Device != d.ID || t.Mode != r.Mode || t.Node != r.Node {
		return errors.New("报告与任务不匹配")
	}
	switch t.State {
	case "done", "failed", "cancelled":
		return nil
	case "queued", "expired":
		if t.Source != "offline" {
			return errors.New("未分配的任务")
		}
	}
	t.Metrics = r.Metrics
	t.Finished = now
	if r.Finished > 0 && r.Finished <= now+60 && r.Finished >= t.Started {
		t.Finished = r.Finished
	}
	if t.State == "stopping" || r.State == "cancelled" {
		t.State = "cancelled"
	} else if t.Error != "" {
		t.State = "failed"
	} else {
		t.State = "done"
	}
	st.saveTask(t)
	return nil
}
func (s *Server) syncAgent(r p.Request, now int64) (p.Reply, error) {
	var reply p.Reply
	if !validID.MatchString(r.ID) || len(r.Host) > 128 || len(r.WAN) > 64 || len(r.Version) > 32 {
		return reply, fmt.Errorf("设备信息无效")
	}
	err := s.atomic(func(st *txStore) error {
		d, ok := st.device(r.ID)
		if !ok {
			d = p.Device{ID: r.ID, Name: r.Host, Mode: "latency", Node: s.cat.List[0].ID, Minute: 180, Window: 60}
			if strings.TrimSpace(d.Name) == "" {
				d.Name = d.ID
			}
		}
		d.Host = r.Host
		d.Version = r.Version
		d.Seen = now
		d.WAN = r.WAN
		d.Bandwidth = r.Bandwidth
		st.saveDevice(d)
		st.expire(now)
		if r.Report != nil {
			if err := s.report(st, d, *r.Report, now); err != nil {
				return err
			}
			reply.Ack = r.Report.ID
			return nil
		}
		if r.Stop != "" {
			if e := st.stop(r.Stop, d.ID, now); e != nil {
				return e
			}
		}
		if r.Manual != nil {
			t, err := s.manual(st, d, *r.Manual, "luci", now)
			if err != nil {
				return err
			}
			reply.Accepted = t.ID
		}
		if r.Running != "" {
			if t, ok := st.task(r.Running); !ok || t.Device != d.ID || t.State != "running" {
				reply.Cancel = r.Running
			}
		} else {
			reply.Job = st.claim(d, now)
		}
		if reply.Accepted != "" {
			t, ok := st.task(reply.Accepted)
			reply.Queued = ok && t.State == "queued"
		}
		return nil
	})
	return reply, err
}
