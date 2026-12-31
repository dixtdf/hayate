package protocol

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func ID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

const Version = "0.1.0"

var China = time.FixedZone("CST", 8*3600)

func Day(t time.Time) string { return t.In(China).Format("2006-01-02") }

type Mode string

func (m Mode) Valid() bool { return m == "latency" || m == "download" || m == "upload" || m == "full" }

type Device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	Node      string `json:"node"`
	Mode      Mode   `json:"mode"`
	Daily     bool   `json:"daily"`
	Minute    int    `json:"minute"`
	Window    int    `json:"window"`
	LastDay   string `json:"lastDay"`
	Seen      int64  `json:"seen"`
	Version   string `json:"version"`
	Host      string `json:"host"`
	WAN       string `json:"wan"`
	Bandwidth bool   `json:"bandwidth"`
}
type Metrics struct {
	RTT    *float64 `json:"rtt,omitempty"`
	Jitter *float64 `json:"jitter,omitempty"`
	Loss   *float64 `json:"loss,omitempty"`
	Down   float64  `json:"down,omitempty"`
	Up     float64  `json:"up,omitempty"`
	Bytes  int64    `json:"bytes,omitempty"`
	Error  string   `json:"error,omitempty"`
}
type Task struct {
	ID       string `json:"id"`
	Device   string `json:"device"`
	Node     string `json:"node"`
	Mode     Mode   `json:"mode"`
	Source   string `json:"source"`
	State    string `json:"state"`
	Created  int64  `json:"created"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`
	Until    int64  `json:"until"`
	Group    string `json:"group"`
	Metrics
}
type Request struct {
	ID        string `json:"id"`
	Host      string `json:"host"`
	Version   string `json:"version"`
	WAN       string `json:"wan"`
	Bandwidth bool   `json:"bandwidth"`
	Running   string `json:"running"`
	Report    *Task  `json:"report,omitempty"`
	Manual    *Task  `json:"manual,omitempty"`
	Stop      string `json:"stop,omitempty"`
}
type Reply struct {
	Job      *Task  `json:"job,omitempty"`
	Cancel   string `json:"cancel,omitempty"`
	Ack      string `json:"ack,omitempty"`
	Accepted string `json:"accepted,omitempty"`
	Queued   bool   `json:"queued,omitempty"`
	Error    string `json:"error,omitempty"`
}
type Plan struct {
	Start    int      `json:"start"`
	End      int      `json:"end"`
	Parallel int      `json:"parallel"`
	IDs      []string `json:"ids"`
	Apply    bool     `json:"apply"`
	Mode     Mode     `json:"mode"`
	Node     string   `json:"node"`
}
