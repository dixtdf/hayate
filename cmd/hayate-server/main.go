package main

import (
	"context"
	"flag"
	"hayate/internal/catalog"
	"hayate/internal/control"
	"hayate/web"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8585", "HTTP address")
	dir := flag.String("data", "data", "database directory")
	flag.Parse()
	if err := os.MkdirAll(*dir, 0700); err != nil {
		log.Fatal(err)
	}
	c, e := catalog.Load()
	if e != nil {
		log.Fatal(e)
	}
	db, e := control.Open(filepath.Join(*dir, "hayate.db"), c)
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	root, _ := fs.Sub(web.Static, "dist")
	if _, e := fs.Stat(root, "index.html"); e != nil {
		log.Fatal("build web first: npm --prefix web run build")
	}
	srv := http.Server{Addr: *addr, Handler: db.Handler(http.FileServer(http.FS(root))), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		log.Printf("Hayate %s · %d nodes", *addr, len(c.List))
		if e := srv.ListenAndServe(); e != http.ErrServerClosed {
			log.Fatal(e)
		}
	}()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		if err := db.Tick(time.Now()); err != nil {
			log.Print(err)
		}
		select {
		case <-ctx.Done():
			stop, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			_ = srv.Shutdown(stop)
			return
		case <-tick.C:
		}
	}
}
