// Package catalog owns the trusted snapshot shared by both binaries.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strconv"
)

//go:embed cnspeed_nodes.json
var snapshot []byte

type Node struct {
	Name     string `json:"name"`
	Source   string `json:"source"`
	Carrier  string `json:"carrier"`
	Province string `json:"province"`
	City     string `json:"city"`
	IP       string `json:"host_ip"`
	Port     string `json:"port"`
	ID       string `json:"id"`
}

func (n Node) Addr() string { return net.JoinHostPort(n.IP, n.Port) }

type Catalog struct {
	List []Node
	ByID map[string]Node
}

func Load() (*Catalog, error) {
	c := &Catalog{ByID: map[string]Node{}}
	if err := json.Unmarshal(snapshot, &c.List); err != nil {
		return nil, err
	}
	if len(c.List) == 0 {
		return nil, fmt.Errorf("empty catalog")
	}
	for i, n := range c.List {
		a, err := netip.ParseAddr(n.IP)
		p, e := strconv.ParseUint(n.Port, 10, 16)
		if err != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() || e != nil || p == 0 || n.Name == "" || n.Source != "cnspeed" {
			return nil, fmt.Errorf("invalid node #%d", i)
		}
		n.ID = n.Addr()
		if _, ok := c.ByID[n.ID]; ok {
			return nil, fmt.Errorf("duplicate %s", n.ID)
		}
		c.List[i] = n
		c.ByID[n.ID] = n
	}
	return c, nil
}
