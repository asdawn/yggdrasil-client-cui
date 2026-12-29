package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"reliquia/server/internal/wire"
)

func testAtlas(t *testing.T) *atlas {
	t.Helper()
	a, err := loadAtlas("../yggdrasil/next")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRoutes(t *testing.T) {
	g := newGame(config{}, testAtlas(t))
	for key := range g.data.Terrain {
		g.key = key
		g.hills = key == "royalia"
		for _, d := range g.routes() {
			if !g.open(d.point, d.floor) {
				t.Errorf("目的地不可达 %s %v", key, d)
			}
		}
	}
}

func TestWire(t *testing.T) {
	var b wire.Builder
	b.Q(1, 1<<45+9)
	b.Str(3, "王都")
	body, _ := b.Bytes()
	data, _ := wire.Encode(wire.MsgText, 1, body)
	id, f, err := readMessage(bytes.NewReader(data))
	if err != nil || id != wire.MsgText || f.q(1) != 1<<45+9 || f.str(3) != "王都" {
		t.Fatal(err, f)
	}
	for _, bad := range [][]byte{data[:6], data[:len(data)-1], {1, 0, 0, 0, 0, 1, 4}, {1, 0, 0, 0, 0, 2, 0, 2, 8}} {
		if _, _, err := readMessage(bytes.NewReader(bad)); err == nil {
			t.Fatal("应拒绝损坏的帧")
		}
	}
}

func dump(s tcell.Screen) string {
	w, h := s.Size()
	var out strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; {
			r, _, _, size := s.GetContent(x, y)
			out.WriteRune(r)
			x += max(1, size)
		}
		out.WriteRune('\n')
	}
	return out.String()
}

func TestTerminal(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	g := newGame(config{mode: "demo"}, testAtlas(t))
	var buf renderer
	s.SetSize(80, 24)
	buf.draw(s, g)
	if !strings.Contains(dump(s), "选择职业") {
		t.Fatal("首页")
	}
	typeText(g, "raccount\nsecreto")
	buf.draw(s, g)
	if strings.Contains(dump(s), "secreto") || !strings.Contains(dump(s), "*******") {
		t.Fatal("口令掩码")
	}
	g.page = "play"
	g.hills = true
	g.key = "royalia"
	g.here = point{48, 28}
	g.hero = character{name: "旅人", job: 1}
	g.level = 1
	g.hp = 240
	g.maxHP = 240
	g.mp = 108
	g.maxMP = 108
	g.note("抵达迈锡尼")
	for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 48}} {
		s.SetSize(size[0], size[1])
		buf.draw(s, g)
		frame := dump(s)

		for _, str := range []string{"@", "迈锡尼", "旅人", "Esc 菜单", "240/240", "抵达迈锡尼", "AQUA 0"} {
			if !strings.Contains(frame, str) {
				t.Fatalf("屏幕缺少 %s", str)
			}
		}
		for _, panel := range []string{"routes", "help", "menu", "bag", "party", "shop", "map", "log", "quote", "asking"} {
			g.panel = panel
			buf.draw(s, g)
		}
		g.panel = ""
		typeText(g, "\n你好")
		buf.draw(s, g)
		if !strings.Contains(dump(s), "你好_") {
			t.Fatal("聊天输入不可见")
		}
		press(g, tcell.KeyEscape)
	}
	s.SetSize(40, 18)
	buf.draw(s, g)
	if !strings.Contains(dump(s), "放大终端") {
		t.Fatal("小窗口提示")
	}
}

func TestIncompleteSnapshot(t *testing.T) {
	g := newGame(config{}, testAtlas(t))
	g.key = "royalia"
	g.here = point{48, 28}
	var begin, scene, end wire.Builder
	begin.U32(5, 1)
	begin.U16(10, 3)
	scene.U32(5, 1)
	scene.U16(6, 0)
	scene.Str(7, "grassland")
	scene.U16(13, 34)
	scene.U16(14, 130)
	scene.U16(17, 576)
	scene.U16(18, 128)
	scene.Str(19, g.data.digest["grassland"])
	end.U32(5, 1)
	end.U16(8, 3)
	page := func(id uint16, b *wire.Builder) error {
		body, _ := b.Bytes()
		fs, _ := wire.Parse(body)
		return g.pageData(id, wire.FieldMap(fs))
	}
	if page(wire.MsgBegin, &begin) != nil || page(wire.MsgScene, &scene) != nil {
		t.Fatal("合法页面被拒绝")
	}
	if page(wire.MsgEnd, &end) == nil || g.key != "royalia" || g.here != (point{48, 28}) {
		t.Fatal("残缺快照不应覆盖上一场景")
	}
}

func TestTargetAndDraft(t *testing.T) {
	g := newGame(config{}, testAtlas(t))
	g.page = "play"
	g.key = "grassland"
	g.here = point{20, 32}
	g.mobs = []monster{{id: 5, point: point{28, 32}}, {id: 9, point: point{22, 32}}}
	typeText(g, " ")
	if g.target != 9 || !g.chase {
		t.Fatal("未锁定最近敌人")
	}
	press(g, tcell.KeyTab)
	if g.target != 5 || g.chase {
		t.Fatal("切换目标没有中止追击")
	}
	g.axes = stats{seen: 15, free: 1}
	g.panel = "stats"
	press(g, tcell.KeyRight)
	press(g, tcell.KeyRight)
	if g.axes.remaining() != 0 || g.axes.invested[0] != 0 {
		t.Fatal("草稿越界或提前提交")
	}
	press(g, tcell.KeyLeft)
	if g.axes.remaining() != 1 {
		t.Fatal("草稿不可撤回")
	}
}
