package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"hayate/internal/agent"
	"hayate/internal/catalog"
	p "hayate/internal/protocol"
	"hayate/internal/update"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("server", "", "controller IP:port")
	id := flag.String("id", "", "persistent client UUID")
	wan := flag.String("wan", "", "physical interface")
	dir := flag.String("data", "/tmp/hayate", "outbox directory")
	sock := flag.String("socket", "/var/run/hayate.sock", "local control socket, empty disables")
	helper := flag.String("session-helper", "/usr/libexec/hayate-session", "trusted local session provider")
	seconds := flag.Int("seconds", 8, "duration per direction")
	mb := flag.Int("mib", 512, "MiB per direction")
	flag.Parse()
	if flag.Arg(0) == "update" {
		update.Command(flag.Arg(1), flag.Arg(2))
		return
	}
	if flag.Arg(0) == "id" {
		fmt.Println(p.ID())
		return
	}
	cat, err := catalog.Load()
	if err != nil {
		log.Fatal(err)
	}
	if flag.Arg(0) == "nodes" {
		json.NewEncoder(os.Stdout).Encode(map[string]any{"nodes": cat.List})
		return
	}
	if flag.Arg(0) == "rpc" {
		var cmd agent.Command
		if e := json.NewDecoder(io.LimitReader(os.Stdin, 2048)).Decode(&cmd); e != nil {
			log.Fatal(e)
		}
		conn, e := net.DialTimeout("unix", *sock, 2*time.Second)
		if e != nil {
			fmt.Println(`{"ok":false,"online":false,"error":"Agent 未启动"}`)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		json.NewEncoder(conn).Encode(cmd)
		io.Copy(os.Stdout, conn)
		return
	}
	host, port, e := net.SplitHostPort(*addr)
	if e != nil || net.ParseIP(host) == nil || port == "" {
		log.Fatal("invalid -server IP:port")
	}
	if _, err := net.ResolveTCPAddr("tcp", *addr); err != nil {
		log.Fatal(err)
	}
	if !regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$").MatchString(*id) {
		log.Fatal("provide a persistent -id")
	}
	if *seconds < 1 || *seconds > 25 || *mb < 2 || *mb > 4096 {
		log.Fatal("invalid limits")
	}
	hostname, _ := os.Hostname()
	c := agent.Client{ID: *id, Host: hostname, Dir: *dir, URL: "ws://" + *addr + "/api/v1/agent/ws", Engine: agent.Engine{Nodes: cat, Helper: *helper, WAN: *wan, Duration: time.Duration(*seconds) * time.Second, Limit: int64(*mb) << 20}}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := c.Run(ctx, *sock); err != nil {
		log.Fatal(err)
	}
}
