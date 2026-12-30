package main

import (
	"reliquia/server/internal/wire"
	"unicode"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"reliquia/server/internal/contract"
)

func edit(s *string, e *tcell.EventKey, limit int) {
	switch e.Key() {
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		_, size := utf8.DecodeLastRuneInString(*s)
		*s = (*s)[:len(*s)-size]
	case tcell.KeyCtrlU:
		*s = ""
	case tcell.KeyRune:
		if unicode.IsPrint(e.Rune()) && utf8.RuneCountInString(*s) < limit {
			*s += string(e.Rune())
		}
	}
}

func direction(e *tcell.EventKey) point {
	switch e.Key() {
	case tcell.KeyLeft:
		return point{-1, 0}
	case tcell.KeyRight:
		return point{1, 0}
	case tcell.KeyUp:
		return point{0, 1}
	case tcell.KeyDown:
		return point{0, -1}
	case tcell.KeyRune:
		switch unicode.ToLower(e.Rune()) {
		case 'w':
			return point{0, 1}
		case 's':
			return point{0, -1}
		case 'a':
			return point{-1, 0}
		case 'd':
			return point{1, 0}
		}
	}
	return point{}
}

func (g *game) scroll(k tcell.Key, n int) {
	switch k {
	case tcell.KeyUp:
		g.cursor--
	case tcell.KeyDown, tcell.KeyTab:
		g.cursor++
	}
	g.cursor = max(0, min(g.cursor, n-1))
}

func (g *game) keypress(e *tcell.EventKey) {
	k, r := e.Key(), unicode.ToLower(e.Rune())
	if k == tcell.KeyCtrlC {
		g.quit = true
		return
	}
	if g.page == "play" {
		if g.panel != "" {
			g.overlayKey(e)
		} else {
			g.playKey(e)
		}
		return
	}
	if k == tcell.KeyEscape {
		switch g.page {
		case "home":
			g.quit = true
		case "create", "take":
			g.page = "roster"
			g.notice = ""
			g.cursor = 0
		default:
			g.disconnect("")
		}
		return
	}
	switch g.page {
	case "home":
		if g.mode == "demo" {
			if k == tcell.KeyDown {
				g.job = g.job%len(starters) + 1
			}
			if k == tcell.KeyUp {
				g.job = (g.job+len(starters)-2)%len(starters) + 1
			}
		}
		switch {
		case r == 'q':
			g.quit = true
		case r == 'l' || (k == tcell.KeyEnter && g.mode != "demo"):
			g.page = "login"
		case r == 'r':
			g.page = "register"
		case g.mode == "demo" && (k == tcell.KeyEnter || r >= '1' && r <= '6'):
			if r >= '1' && r <= '6' {
				g.job = int(r - '0')
			}
			g.login(true, true)
		}
	case "login", "register":
		last := 1
		if g.page == "register" {
			last = 2
		}
		switch k {
		case tcell.KeyTab, tcell.KeyDown:
			g.cursor = (g.cursor + 1) % (last + 1)
		case tcell.KeyBacktab, tcell.KeyUp:
			g.cursor = (g.cursor + last) % (last + 1)
		case tcell.KeyEnter:
			if g.cursor == last {
				g.login(last == 2, false)
			} else {
				g.cursor++
			}
		default:
			if g.cursor == 0 {
				edit(&g.account, e, 16)
			} else if g.cursor == 1 {
				edit(&g.pass, e, 60)
			} else {
				edit(&g.confirm, e, 60)
			}
		}
	case "roster":
		g.scroll(k, min(contract.RosterCap, len(g.roster)+1))
		if len(g.roster) < contract.RosterCap && (r == 'n' || k == tcell.KeyEnter && g.cursor == len(g.roster)) {
			g.page = "create"
			g.name = ""
			g.notice = ""
		} else if k == tcell.KeyEnter {
			g.enter(false)
		} else if r == 't' && g.cursor < len(g.roster) {
			g.page = "take"
		}
	case "take":
		if r == 'y' {
			g.enter(true)
		}
	case "create":
		switch k {
		case tcell.KeyLeft:
			g.job = (g.job+len(starters)-2)%len(starters) + 1
		case tcell.KeyRight, tcell.KeyTab:
			g.job = g.job%len(starters) + 1
		case tcell.KeyEnter:
			g.create()
		default:
			edit(&g.name, e, 16)
		}
	}
}

func (g *game) playKey(e *tcell.EventKey) {
	d := direction(e)
	if d != (point{}) {
		p := g.here.offset(d.x, d.y)
		floor := 0
		if g.hills && g.data.surfaces[p] == "deck" && (g.floor == 1 || g.data.surfaces[g.here] == "ramp") {
			floor = 1
		}
		if g.walking && g.goal == p && !g.chase {
			return
		}
		g.halt(true)
		g.move(p, floor)
		return
	}
	g.cursor = 0
	switch e.Key() {
	case tcell.KeyTab:
		g.halt(true)
		g.cycle()
	case tcell.KeyEnter:
		g.panel = "chat"
		g.chat = ""
	case tcell.KeyPgUp:
		g.travel(g.exits()[0])
	case tcell.KeyPgDn:
		if exits := g.exits(); len(exits) > 1 {
			g.travel(exits[1])
		}
	case tcell.KeyEscape:
		g.halt(true)
		g.panel = "menu"
	case tcell.KeyF1:
		g.panel = "help"
	case tcell.KeyRune:
		r := unicode.ToLower(e.Rune())
		switch r {
		case '?', 'h':
			g.panel = "help"
		case 'q':
			g.halt(true)
			g.panel = "menu"
		case 'm':
			g.aim = g.here
			g.aimFloor = g.floor
			g.panel = "map"
		case 'x':
			g.halt(true)
			g.target = 0
			g.note("已停止")
		case 'g':
			g.panel = "routes"
		case 'e':
			g.interact()
		case ' ':
			g.attack(0)
		case '1', '2', '3', '4', '5', '6':
			g.attack(int(r - '0'))
		case 'j':
			g.useMedicine(1)
		case 'k':
			g.useMedicine(2)
		case 'c':
			g.panel = "stats"
			g.statsRequest(1)
		case 'i':
			g.panel = "bag"
		case 'p':
			g.panel = "party"
		case 't':
			g.panel = "shop"
		case 'v':
			g.panel = "log"
		case 'f':
			if len(g.drops) == 0 {
				g.note("附近没有可拾取的物品")
				return
			}
			g.halt(true)
			best := g.drops[0]
			for _, d := range g.drops {
				if d.dist(g.here) < best.dist(g.here) {
					best = d
				}
			}
			g.pickup = best.id
		}
	}
}

func (g *game) overlayKey(e *tcell.EventKey) {
	k, r := e.Key(), unicode.ToLower(e.Rune())
	if k == tcell.KeyEscape {
		g.panel = ""
		g.offer = trade{}
		return
	}
	switch g.panel {
	case "noa":
		if r == 'y' && g.temple && g.noa == 1 && g.here.dist(point{58, 42}) <= 1 {
			b := g.intent()
			b.U32(3, 0)
			b.U8(4, 15)
			g.send(wire.MsgInteract, &b)
			g.panel = ""
		}
	case "menu":
		if r == 'r' {
			g.leave()
		} else if r == 'q' {
			g.quit = true
		} else if k == tcell.KeyEnter {
			g.panel = ""
		}
	case "chat":
		if k == tcell.KeyEnter {
			g.sendChat()
		} else {
			edit(&g.chat, e, 40)
		}
	case "help":
		g.panel = ""
	case "log":
		if r == 'v' {
			g.panel = ""
		}
		if k == tcell.KeyUp {
			g.cursor = min(len(g.log)-1, g.cursor+1)
		}
		if k == tcell.KeyDown {
			g.cursor = max(0, g.cursor-1)
		}
	case "map":
		grid := g.terrain()
		d := direction(e)
		if k == tcell.KeyPgUp {
			d.x = -10
		}
		if k == tcell.KeyPgDn {
			d.x = 10
		}
		g.aim = point{max(0, min(grid.W-1, g.aim.x+d.x)), max(0, min(grid.H-1, g.aim.y+d.y))}
		if !g.hills || g.data.surfaces[g.aim] != "deck" {
			g.aimFloor = 0
		} else if k == tcell.KeyTab {
			g.aimFloor = 1 - g.aimFloor
		}
		if k == tcell.KeyEnter {
			g.travel(destination{"标记点", g.aim, g.aimFloor})
		}
		if r == 'm' {
			g.panel = ""
		}
	case "routes":
		routes := g.routes()
		g.scroll(k, len(routes))
		if k == tcell.KeyEnter {
			g.travel(routes[g.cursor])
		}
		if r == 'g' {
			g.panel = ""
		}
	case "shop":
		g.scroll(k, len(medicines))
		if k == tcell.KeyEnter {
			tpl := medicines[g.cursor]
			g.ask(1, int64(tpl), tpl)
		}
		if r == 't' {
			g.panel = ""
		}
	case "quote":
		if r == 'y' {
			g.accept()
		}
	case "stats":
		if r == 'c' {
			g.panel = ""
			return
		}
		if g.axes.seen != 15 {
			return
		}
		g.scroll(k, 4)
		i := g.cursor
		if k == tcell.KeyRight && g.axes.remaining() > 0 {
			g.axes.draft[i]++
		}
		if k == tcell.KeyLeft && g.axes.draft[i] > 0 {
			g.axes.draft[i]--
		}
		if r == 'y' && g.axes.remaining() < g.axes.free {
			g.statsRequest(2)
		}
	case "bag":
		if r == 'i' {
			g.panel = ""
			return
		}
		g.scroll(k, len(g.bag))
		if len(g.bag) == 0 {
			return
		}
		it := g.bag[g.cursor]
		if k == tcell.KeyEnter {
			g.use(it)
		}
		if r == 's' && it.box == 1 {
			g.ask(2, it.id, it.tpl)
		}
		if r == 'r' && it.box == 2 {
			g.ask(3, it.id, it.tpl)
		}
	case "party":
		ids := g.candidates()
		g.scroll(k, len(ids))
		if r == 'p' {
			g.panel = ""
			return
		}
		if r == 'x' {
			if g.group.invited {
				g.partyAction(4, 0)
			} else if g.group.id != 0 {
				g.partyAction(5, 0)
			}
		}
		if k == tcell.KeyEnter {
			switch {
			case g.group.invited:
				g.partyAction(3, 0)
			case g.group.id == 0:
				g.partyAction(1, 0)
			case g.group.leader == g.hero.id && len(ids) > 0:
				g.partyAction(2, ids[g.cursor])
				g.note("已邀请 %s", g.people[ids[g.cursor]].name)
			}
		}
	}
}
