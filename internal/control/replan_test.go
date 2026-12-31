package control

import (
	p "hayate/internal/protocol"
	"testing"
	"time"
)

func TestReplanAndLocalQueue(t *testing.T) {
	s := testServer(t, ":memory:")
	now := time.Date(2026, 1, 1, 2, 0, 0, 0, p.China)
	a, b := p.Request{ID: "router-a"}, p.Request{ID: "router-b"}
	exchange(t, s, a, now)
	exchange(t, s, b, now)
	pl := p.Plan{Start: 120, End: 130, Parallel: 1, IDs: []string{a.ID}, Apply: true}
	post(t, s, "plan", pl, 200)
	if e := s.Tick(now); e != nil {
		t.Fatal(e)
	}
	pl.Start = 125
	post(t, s, "plan", pl, 200)
	if exchange(t, s, a, now).Job != nil {
		t.Fatal("old slot dispatched after replan")
	}
	now = now.Add(5 * time.Minute)
	if e := s.Tick(now); e != nil {
		t.Fatal(e)
	}
	if exchange(t, s, a, now).Job == nil {
		t.Fatal("new slot not dispatched")
	}
	b.Manual = &p.Task{ID: "local", Mode: "latency", Node: s.cat.List[0].ID}
	for i := 0; i < 2; i++ {
		res := exchange(t, s, b, now)
		if !res.Queued || res.Job != nil || res.Accepted != "local" {
			t.Fatalf("bad local queue: %+v", res)
		}
	}
	b.Manual = nil
	b.Stop = "local"
	exchange(t, s, b, now)
	if err := s.atomic(func(st *txStore) error {
		v, _ := st.task("local")
		if v.State != "cancelled" || len(st.active()) != 1 {
			t.Error("could not cancel pending local task")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
