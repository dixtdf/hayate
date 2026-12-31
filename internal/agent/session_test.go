//go:build !windows

package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	p "hayate/internal/protocol"
)

func TestFullLocalSession(t *testing.T) {
	cat, addr := fixture(t)
	script := filepath.Join(t.TempDir(), "provider")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n[ \"$1\" = 127.0.0.1 ] || exit 1\necho fixture\n"), 0700); err != nil {
		t.Fatal(err)
	}
	e := Engine{Helper: script, Nodes: cat, Duration: 2 * time.Second, Limit: 3 << 20}
	m := e.Run(context.Background(), p.Task{Mode: "full", Node: addr})
	if m.Error != "" || m.Up <= 0 || m.Down <= 0 || m.RTT == nil || m.Bytes > 2*e.Limit {
		t.Fatal(m)
	}
}
