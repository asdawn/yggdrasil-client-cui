package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"reliquia/server/internal/wire"
)

func press(g *game, k tcell.Key) { g.keypress(tcell.NewEventKey(k, 0, tcell.ModNone)) }
func typeText(g *game, s string) {
	for _, r := range s {
		if r == '\n' {
			press(g, tcell.KeyEnter)
		} else {
			g.keypress(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
		}
	}
}

// play.py --verify creates an empty disposable world for these tests. Use only
// normal player inputs and server responses, never write the database.
func online(t *testing.T) *game {
	addr := os.Getenv("CUI_TEST_ADDR")
	if addr == "" {
		t.Skip("使用 python3 play.py --verify 启动独立临时服")
	}
	g := newGame(config{addr, "next", "demo"}, testAtlas(t))
	t.Cleanup(func() { g.disconnect("") })
	return g
}

func await(t *testing.T, g *game, label string, ready func() bool) {
	t.Helper()
	timer := time.NewTimer(24 * time.Second)
	defer timer.Stop()
	ticks := time.NewTicker(50 * time.Millisecond)
	defer ticks.Stop()
	for !ready() {
		var incoming <-chan message
		if g.conn != nil {
			incoming = g.conn.incoming
		}
		if incoming == nil && g.join == nil {
			t.Fatalf("%s 连接失败 %s", label, g.notice)
		}
		select {
		case <-timer.C:
			t.Fatalf("%s 超时 %s %s %v %v %s", label, g.page, g.key, g.here, g.drops, g.notice)
		case now := <-ticks.C:
			g.tick(now)
		case result := <-g.join:
			g.connected(result)
		case m := <-incoming:
			g.update(m)
			if m.id == wire.MsgReject {
				t.Fatalf("%s 拒绝 %s", label, g.notice)
			}
		}
	}
	t.Log(label, g.key, g.here, g.floor)
}

func TestStarterCards(t *testing.T) {
	for i, town := range []string{"royalia", "arcana", "sylvan", "royalia", "sylvan", "royalia"} {
		t.Run(starters[i].title, func(t *testing.T) {
			g := online(t)
			typeText(g, string(rune('1'+i)))
			await(t, g, "创建并进入出生城", func() bool { return g.page == "play" && g.key != "" && len(g.bag) > 0 })
			if g.key != town || g.hero.job != int(starters[i].job) || g.hero.look != int(starters[i].look) || roleTitle(g.hero, g.noa) != starters[i].title || g.hero.level != 1 {
				t.Fatalf("card %d: %+v on %s", i+1, g.hero, g.key)
			}
		})
	}
}

func TestPublicWorld(t *testing.T) {
	g := online(t)
	press(g, tcell.KeyEnter)
	await(t, g, "快速试玩", func() bool { return g.page == "play" && g.hills && len(g.bag) > 0 })
	typeText(g, "i\n")
	await(t, g, "卸下主手", func() bool { return g.bag[0].box == 1 })
	typeText(g, "\ni")
	await(t, g, "装备主手", func() bool { return g.bag[0].box == 2 })
	typeText(g, "g")
	for i, d := range g.routes() {
		if d.label == "桥面" {
			for range i {
				press(g, tcell.KeyDown)
			}
		}
	}
	press(g, tcell.KeyEnter)
	await(t, g, "上桥", func() bool { return g.floor == 1 && g.here == (point{48, 46}) })
	typeText(g, "qr")
	await(t, g, "返回名册", func() bool { return g.page == "roster" })
	press(g, tcell.KeyEnter)
	await(t, g, "桥面重选", func() bool { return g.page == "play" && g.floor == 1 })
	typeText(g, "m")
	press(g, tcell.KeyTab)
	press(g, tcell.KeyEnter)
	await(t, g, "桥下", func() bool { return g.floor == 0 && g.here == (point{48, 46}) })
	press(g, tcell.KeyPgUp)
	await(t, g, "出城", func() bool { return g.key == "grassland" && len(g.mobs) > 0 })
	typeText(g, "1")
	await(t, g, "追击施法", func() bool { return g.mp < g.maxMP })
	typeText(g, " ")
	await(t, g, "击杀掉落", func() bool { return len(g.drops) > 0 })
	for len(g.drops) > 0 {
		n := len(g.drops)
		typeText(g, "f")
		await(t, g, "拾取", func() bool { return len(g.drops) < n })
	}
	if g.kills == 0 || g.coins < 100 || len(g.bag) < 2 {
		t.Fatalf("未确认战利品 %d %d %v", g.kills, g.coins, g.bag)
	}
	press(g, tcell.KeyPgUp)
	await(t, g, "回城", func() bool { return g.key == "royalia" })
	typeText(g, "g")
	for range 3 {
		press(g, tcell.KeyDown)
	}
	press(g, tcell.KeyEnter)
	await(t, g, "抵达药商", func() bool { return g.here == (point{56, 29}) })
	before := g.coins
	typeText(g, "t\n")
	await(t, g, "询价", func() bool { return g.panel == "quote" })
	if g.offer.price != 100 || g.coins != before {
		t.Fatal("报价不符")
	}
	typeText(g, "y")
	await(t, g, "购药", func() bool { return g.coins == before-100 })
	typeText(g, "c")
	await(t, g, "查看属性", func() bool { return g.axes.seen == 15 && g.axes.free > 0 })
	press(g, tcell.KeyRight)
	typeText(g, "y")
	await(t, g, "加点", func() bool { return g.axes.seen == 15 && g.axes.invested[0] == 1 })
}

func TestRosterAndParty(t *testing.T) {
	a, b := online(t), online(t)
	typeText(a, "rtraveler\ntemporary\ntemporary\n")
	await(t, a, "注册", func() bool { return a.page == "roster" })
	typeText(a, "n旅人\n")
	await(t, a, "创角", func() bool { return len(a.roster) == 1 })
	press(a, tcell.KeyEscape)
	typeText(a, "l\ntemporary\n")
	await(t, a, "重登", func() bool { return a.page == "roster" && len(a.roster) == 1 })
	typeText(a, "n")
	press(a, tcell.KeyRight)
	typeText(a, "星辰\n")
	await(t, a, "多页名册", func() bool { return len(a.roster) == 2 && a.page == "roster" })
	press(a, tcell.KeyEnter)
	await(t, a, "法师出生", func() bool { return a.key == "arcana" })
	typeText(a, "qr")
	await(t, a, "重新选角", func() bool { return a.page == "roster" })
	press(a, tcell.KeyUp)
	press(a, tcell.KeyEnter)
	await(t, a, "战士出生", func() bool { return a.key == "royalia" })
	typeText(b, "rpartner\npassword\npassword\n")
	await(t, b, "第二账号", func() bool { return b.page == "roster" })
	typeText(b, "n同伴\n")
	await(t, b, "第二角色", func() bool { return len(b.roster) == 1 })
	press(b, tcell.KeyEnter)
	await(t, b, "同图", func() bool { return b.key == "royalia" && len(b.people) > 0 })
	typeText(b, "\n同行吗\n")
	await(t, a, "聊天", func() bool { return strings.Contains(a.notice, "同行吗") })
	typeText(a, "p\n")
	await(t, a, "建队", func() bool { return a.group.leader == a.hero.id })
	press(a, tcell.KeyEnter)
	await(t, b, "邀请", func() bool { return b.group.invited })
	typeText(b, "p\n")
	await(t, a, "入队", func() bool { return len(a.group.names) == 2 })
	await(t, b, "队员同步", func() bool { return len(b.group.names) == 2 })
	typeText(b, "x")
	await(t, b, "离队", func() bool { return b.group.id == 0 })
	typeText(a, "pd")
	await(t, a, "移动存档", func() bool { return a.here == (point{49, 28}) })
}

func TestRestart(t *testing.T) {
	g := online(t)
	typeText(g, "ltraveler\ntemporary\n")
	await(t, g, "重启后登录", func() bool { return g.page == "roster" && len(g.roster) == 2 })
	press(g, tcell.KeyEnter)
	await(t, g, "重启后恢复坐标", func() bool { return g.key == "royalia" && g.here == (point{49, 28}) && g.hero.name == "旅人" })
}
