package main

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"reliquia/server/internal/wire"
)

func TestFieldOverflow(t *testing.T) {
	g := newGame(config{mode: "demo"}, testAtlas(t))
	g.page = "play"
	g.key = "royalia"
	g.hero = character{id: 1, name: "旅人", job: 1}
	g.level, g.hp, g.maxHP = 1, 200, 200
	g.here = point{48, 28}
	g.panel = "bag"
	g.scene = 9
	g.bag = []item{{box: 3, slot: 100047, tpl: 2100001, qty: 1, id: 1 << 40, rev: 10}}
	g.drops = []drop{{id: 123, tpl: 2100001}}
	var packet wire.Builder
	packet.U32(1, g.scene)
	packet.Q(2, 123)
	packet.U32(4, 2100001)
	packet.U32(5, 0)
	packet.U8(6, 3)
	raw, _ := packet.Bytes()
	fs, _ := wire.Parse(raw)
	g.update(message{id: wire.MsgPicked, f: wire.FieldMap(fs)})
	if len(g.drops) != 0 || !strings.Contains(g.notice, "暂存") {
		t.Fatalf("receipt %q", g.notice)
	}
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	var buf renderer
	for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 48}} {
		s.SetSize(size[0], size[1])
		buf.draw(s, g)
		frame := dump(s)
		if !strings.Contains(frame, "暂存 01") || strings.Contains(frame, "100047") || g.bag[0].slot != 100047 {
			t.Fatal(frame)
		}
	}
}
