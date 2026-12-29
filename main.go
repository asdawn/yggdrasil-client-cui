// Command cui is the keyboard client for the next public world.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
)

func main() {
	var cfg config
	flag.StringVar(&cfg.addr, "server", "127.0.0.1:54321", "next-server 主机:端口")
	flag.StringVar(&cfg.world, "world", "next", "世界名")
	flag.StringVar(&cfg.mode, "mode", "online", "online | demo | save")
	root := flag.String("root", "../yggdrasil/next", "next 根目录")
	flag.Parse()
	if err := run(cfg, *root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(cfg config, root string) error {
	data, err := loadAtlas(root)
	if err != nil {
		return err
	}
	screen, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err = screen.Init(); err != nil {
		return err
	}
	defer screen.Fini()
	screen.SetStyle(base)
	screen.Clear()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	events := make(chan tcell.Event, 16)
	done := make(chan struct{})
	defer close(done)
	go screen.ChannelEvents(events, done)
	g := newGame(cfg, data)
	defer g.disconnect("")
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	var buf renderer
	dirty := true
	for !g.quit {
		var incoming <-chan message
		if g.conn != nil {
			incoming = g.conn.incoming
		}
		select {
		case <-stop:
			return nil
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			switch e := ev.(type) {
			case *tcell.EventResize:
				screen.Sync()
			case *tcell.EventKey:
				w, h := screen.Size()
				if w >= 80 && h >= 24 || e.Key() == tcell.KeyCtrlC {
					g.keypress(e)
				}
			case *tcell.EventError:
				return e
			}
			dirty = true
		case result := <-g.join:
			g.connected(result)
			dirty = true
		case m := <-incoming:
			g.update(m)
			dirty = true
		case now := <-ticker.C:
			g.tick(now)
			if dirty || g.chase || g.pickup != 0 {
				buf.draw(screen, g)
				dirty = false
			}
		}
	}
	return nil
}
