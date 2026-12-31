//go:build linux

package agent

import (
	"context"
	"strings"
	"testing"

	p "hayate/internal/protocol"
)

func TestWANSelection(t *testing.T) {
	cat, addr := fixture(t)
	task := p.Task{Mode: "latency", Node: addr}
	e := Engine{Nodes: cat, WAN: "hayate-nonexistent-interface"}
	if m := e.Run(context.Background(), task); !strings.Contains(m.Error, e.WAN) || m.RTT != nil {
		t.Fatalf("unexpected result for missing interface: %+v", m)
	}
	e.WAN = "lo"
	m := e.Run(context.Background(), task)
	if m.Error != "" || m.RTT == nil || m.Loss == nil || *m.Loss != 0 {
		t.Fatalf("loopback bind failed: %+v", m)
	}
}
