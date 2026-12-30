package main

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

func ink(fg, bg int32) tcell.Style {
	return tcell.StyleDefault.Foreground(tcell.NewHexColor(fg)).Background(tcell.NewHexColor(bg))
}

var (
	base      = ink(0xdbe8ec, 0x0b151e)
	gold      = ink(0xffce7b, 0x0b151e).Bold(true)
	mint      = ink(0x6de4c6, 0x0b151e)
	dim       = ink(0x8ba6b7, 0x0b151e)
	line      = ink(0x375365, 0x0b151e)
	warn      = ink(0xff8275, 0x0b151e).Bold(true)
	header    = ink(0x77e6cf, 0x152b39).Bold(true)
	focus     = ink(0x10202b, 0xeec278).Bold(true)
	heroStyle = ink(0x05251e, 0x65ebbb).Bold(true)
	enemy     = ink(0xff8177, 0x291d26).Bold(true)
	friend    = ink(0x91cbff, 0x182e47).Bold(true)
	stone     = ink(0x668093, 0x182a38)
	path      = ink(0x3e5965, 0x0f1e29)
	grass     = ink(0x41765c, 0x10271f)
	water     = ink(0x57c8f1, 0x112c47)
	wood      = ink(0xd8ae78, 0x372d26)
	tree      = ink(0x7fce80, 0x122f25)
	alert     = ink(0xfff9dd, 0xcb4430).Bold(true)
)

type renderer struct{ tcell.CellBuffer }

type canvas struct {
	*tcell.CellBuffer
	w, h int
}

func (c canvas) text(x, y, limit int, style tcell.Style, s string) {
	end := min(c.w, x+limit)
	for _, r := range s {
		if !unicode.IsPrint(r) {
			continue
		}
		size := runewidth.RuneWidth(r)
		if size == 0 {
			continue
		}
		if x+size > end {
			break
		}
		c.SetContent(x, y, r, nil, style)
		x += size
	}
}

func (c canvas) bar(x, y, width int, style tcell.Style, s string) {
	c.text(x, y, width, style, s+strings.Repeat(" ", width))
}

func (c canvas) mid(y int, style tcell.Style, s string) {
	c.text(max(0, (c.w-runewidth.StringWidth(s))/2), y, c.w, style, s)
}

func (c canvas) box(width, height int, title string) (int, int) {
	x, y := (c.w-width)/2, (c.h-height)/2
	for j := 0; j < height; j++ {
		edge := "│" + strings.Repeat(" ", width-2) + "│"
		if j == 0 {
			edge = "┌" + strings.Repeat("─", width-2) + "┐"
		}
		if j == height-1 {
			edge = "└" + strings.Repeat("─", width-2) + "┘"
		}
		c.text(x, y+j, width, line, edge)
	}
	c.text(x+2, y, width-4, gold, " "+title+" ")
	return x + 2, y + 1
}

// Compose the layers off-screen. Only the final cells reach tcell, so
// clearing and painting over the same glyph never forces a full SSH redraw.
func (buf *renderer) draw(s tcell.Screen, g *game) {
	w, h := s.Size()
	buf.Resize(w, h)
	buf.Fill(' ', base)
	c := canvas{&buf.CellBuffer, w, h}
	s.HideCursor()
	if w < 80 || h < 24 {
		c.mid(h/2, warn, fmt.Sprintf("请放大终端至 80×24   当前 %d×%d", w, h))
		c.mid(h/2+1, dim, "Ctrl+C 退出")
	} else if g.page != "play" {
		c.entrance(g)
	} else {
		c.field(g)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; {
			r, comb, st, n := buf.GetContent(x, y)
			s.SetContent(x, y, r, comb, st)
			x += max(n, 1)
		}
	}
	s.Show()
}

func (c canvas) entrance(g *game) {
	mode := map[string]string{"demo": "临时世界  /  退出后清除", "save": "本机世界  /  自动存档", "online": "联机世界  /  " + g.addr}[g.mode]
	c.bar(0, 0, c.w, header, "  遗迹传说  Beta 1    /    "+mode)
	y := (c.h - 22) / 2
	for i, s := range []string{
		"      /\\             /\\      ",
		"  _  /__\\   _   _   /__\\  _  ",
		" | | |  |__| |_| |_|__|  | | | ",
		" | |_|  |   _____   |  |_| | ",
		" |  _   |  /     \\  |   _  | ",
		"_|_| |__|_|       |_|__| |_|_",
	} {
		c.mid(y+2+i, []tcell.Style{dim, dim, mint, mint, gold, gold}[i], s)
	}
	c.mid(y+9, gold, "遗  迹  传  说")
	y += 11
	row := func(j int, s string, active bool) {
		st := base
		if active {
			st = focus
			s = "› " + s
		} else {
			s = "  " + s
		}
		c.bar((c.w-48)/2, y+j, 48, st, s)
	}
	switch g.page {
	case "home":
		if g.mode == "demo" {
			c.mid(y, dim, "选择职业，直接开始临时冒险")
			for i, card := range starters {
				s := fmt.Sprintf("%d    %s    ·    %s", i+1, card.title, card.town)
				if i+1 == g.job {
					s += "         Enter"
				}
				row(1+i, s, i+1 == g.job)
			}
		} else {
			c.mid(y+1, mint, "欢迎归来")
			row(3, "Enter    登录账号", true)
			row(4, "R        注册新账号", false)
		}
		c.mid(y+8, dim, "L 登录     R 注册     Q 退出")
		if g.mode == "online" {
			c.mid(y+7, dim, "此连接使用明文 TCP，仅连接可信的测试服。")
		}
	case "loading":
		c.mid(y+2, mint, "正在连接并同步世界…    Esc 返回")
	case "login", "register":
		reg := g.page == "register"
		title := "登录"
		if reg {
			title = "注册"
		}
		c.mid(y, gold, title+"   /   账号为 2–16 个英文字母、数字或 _-.")
		row(2, "账    号    "+g.account, g.cursor == 0)
		row(3, "口    令    "+strings.Repeat("*", len([]rune(g.pass))), g.cursor == 1)
		if reg {
			row(4, "再次输入    "+strings.Repeat("*", len([]rune(g.confirm))), g.cursor == 2)
		}
		c.mid(y+6, dim, "Enter 下一项或提交    Tab 切换    Esc 返回")
	case "create":
		c.mid(y, gold, "创建角色    /    ← → 切换职业")
		row(2, "职    业    "+starters[g.job-1].title+"    "+starters[g.job-1].town, false)
		row(4, "姓    名    "+g.name+"_", true)
		c.mid(y+6, dim, "Enter 创建    Esc 返回名册")
	case "roster":
		y -= 2
		for i, p := range g.roster {
			label := fmt.Sprintf("Lv.%-3d  %s  %s", p.level, roleTitle(p, p.noa), p.name)
			row(i, label, i == g.cursor)
		}
		if len(g.roster) < 8 {
			row(len(g.roster), "+  创建角色", g.cursor == len(g.roster))
		}
		c.mid(y+9, dim, "↑↓ 选择   Enter 确认   N 创角   T 接管   Esc 换账号")
	case "take":
		c.mid(y+1, warn, "接管会使其他设备上的这个角色下线")
		c.mid(y+3, base, "Y 确认接管    Esc 取消")
	}
	c.mid(c.h-2, warn, g.notice)
}

func (c canvas) field(g *game) {
	side := min(36, max(26, c.w/4))
	cut := c.w - side - 1
	bottom := c.h - min(9, 6+(c.h-24)/5)
	layer := ""
	if g.hills {
		if g.floor == 1 {
			layer = "  桥面"
		} else if g.data.surfaces[g.here] == "deck" {
			layer = "  桥下"
		}
	}
	state := "原野"
	if g.safe(g.here) {
		state = "安全区"
	}
	if g.chase {
		state = "追击中"
	} else if g.walking {
		state = fmt.Sprintf("前往 %d,%d", g.goal.x, g.goal.y)
	}
	title := fmt.Sprintf("  遗迹传说   /   %s   %d,%d%s", g.placeName(), g.here.x, g.here.y, layer)
	c.bar(0, 0, cut, header, title)
	c.bar(cut, 0, side+1, header, "  "+state)
	c.land(g, cut, bottom-1)
	for y := 1; y < bottom; y++ {
		c.text(cut, y, 1, line, "│")
	}
	c.status(g, cut+2, side-2, bottom)
	c.text(0, bottom, c.w, line, strings.Repeat("─", c.w))
	count := c.h - bottom - 3
	for j, s := range g.log[max(0, len(g.log)-count):] {
		st := dim
		if j == min(count, len(g.log))-1 {
			st = base
		}
		c.text(2, bottom+1+j, c.w-4, st, s)
	}
	c.bar(0, c.h-2, c.w, header, "  WASD 移动   G 导航   Tab 选敌   空格 追击   1–6 技能   F 拾取   X 停止")
	c.text(2, c.h-1, c.w-3, dim, "I 背包  C 属性  E 交互  P 队伍  Enter 聊天  M 地图  ? 帮助  Esc 菜单")
	if g.panel == "map" {
		c.bar(0, c.h-2, c.w, focus, fmt.Sprintf("  落点 %d,%d   层 %d   方向键移动   PgUp/PgDn 横移   Tab 桥层", g.aim.x, g.aim.y, g.aimFloor))
		c.bar(0, c.h-1, c.w, base, "  Enter 前往   Esc 返回")
	} else if g.panel == "chat" {
		c.bar(0, c.h-2, c.w, header, "  聊天  /  Enter 发送     Esc 取消")
		c.bar(0, c.h-1, c.w, base, "  > "+runewidth.TruncateLeft(g.chat, max(0, runewidth.StringWidth(g.chat)-c.w+6), "")+"_")
	} else if g.panel != "" {
		c.overlay(g)
	}
}

func (c canvas) status(g *game, x, w, bottom int) {
	put := func(y int, style tcell.Style, s string) {
		if y < bottom {
			c.text(x, y, w, style, s)
		}
	}
	put(2, gold, fmt.Sprintf("%s Lv.%d  %s", roleTitle(g.hero, g.noa), g.level, g.hero.name))
	meter := func(y int, label string, value, full int64, st tcell.Style) {
		n := max(0, min(10, int(value*10/max(1, full))))
		put(y, dim, label+" "+strings.Repeat("─", 10))
		c.text(x+3, y, 10, st, strings.Repeat("━", n))
		c.text(x+14, y, w-14, base, fmt.Sprintf("%d/%d", value, full))
	}
	meter(4, "HP", int64(g.hp), int64(g.maxHP), warn)
	meter(5, "MP", int64(g.mp), int64(g.maxMP), friend)
	meter(6, "XP", g.xp, g.need, gold)
	put(7, gold, fmt.Sprintf("AQUA %d   武器 +%d", g.coins, g.bonus))
	put(9, dim, fmt.Sprintf("猎证  %d/10   牙 %d/5", min(g.kills, 10), g.fangs))
	if g.books&2 != 0 {
		put(9, mint, fmt.Sprintf("猎证完成  击杀 %d", g.kills))
	}
	if m := g.selected(); m != nil {
		put(11, warn, fmt.Sprintf("%s Lv.%d · %d 格", m.name, m.level, m.dist(g.here)))
		put(12, base, fmt.Sprintf("HP %d/%d  (%d,%d)", m.hp, m.full, m.x, m.y))
		if m.wind > 0 {
			put(13, alert, " ! 敌人正在蓄力 ")
		}
	} else if len(g.mobs) > 0 {
		put(11, warn, fmt.Sprintf("区内敌人  %d", len(g.mobs)))
		put(12, dim, "Tab 锁定   空格追击")
	} else {
		put(11, mint, "PgUp  出城 / 西行")
		put(12, dim, "G  药商、铁匠与路标")
	}
	if len(g.drops) > 0 {
		put(14, gold, fmt.Sprintf("F 拾取 · 共 %d 件", len(g.drops)))
		put(15, gold, g.drops[0].label(g.data))
	} else {
		put(14, mint, "1  "+skills[g.hero.job][0])
		put(15, dim, "J 生命药   K 法力药")
	}
	if g.group.invited {
		put(16, gold, "P  收到组队邀请")
	} else if g.group.id != 0 {
		put(16, mint, fmt.Sprintf("P  队伍 · %d 人", len(g.group.names)))
	}
	if r := g.localRescue(); r.phase == 3 {
		put(17, mint, r.captive+" 已安全回城")
	} else if r.phase == 5 {
		put(17, gold, fmt.Sprintf("R 传送阵 %d,%d %d:%02d 剩%d", r.x, r.y, r.seconds/60, r.seconds%60, r.guards))
	} else if r.phase > 0 {
		state := "移动"
		if r.phase == 2 {
			state = "截停"
		}
		put(17, mint, fmt.Sprintf("R %s %d,%d %s 剩%d", r.captive, r.x, r.y, state, r.guards))
	}
	put(18, dim, "@ 自己    P 玩家")
	put(19, dim, "N 居民    B 看板")
	put(20, dim, "$ 掉落    > 出口")
	put(21, dim, "! 预警    * 精英")
	put(22, dim, "m 怪物    + 商人")
}

func (c canvas) land(g *game, w, h int) {
	cols := w / 2
	center := g.here
	if g.panel == "map" {
		center = g.aim
	}
	grid := g.terrain()
	left := max(0, min(grid.W-cols, center.x-cols/2))
	top := min(grid.H-1, max(h-1, center.y+h/2))
	dot := func(p point, r rune, st tcell.Style) {
		x, y := (p.x-left)*2, top-p.y+1
		if x < 0 || x >= w-1 || y < 1 || y > h {
			return
		}
		c.SetContent(x, y, r, nil, st)
		c.SetContent(x+1, y, ' ', nil, st)
	}
	for y := top; y > top-h; y-- {
		for x := left; x < left+cols; x++ {
			p := point{x, y}
			if x >= grid.W || y < 0 || y >= grid.H {
				continue
			}
			r, st := g.tile(p)
			dot(p, r, st)
		}
	}
	for _, d := range g.portals {
		dot(d.point, 'O', gold)
	}
	for _, d := range g.exits() {
		dot(d.point, '>', mint)
	}
	for _, p := range g.people {
		if p.floor == g.floor {
			dot(p.point, 'P', friend)
		}
	}
	for _, d := range g.drops {
		dot(d.point, '$', gold)
	}
	for _, m := range g.mobs {
		r, st := 'm', enemy
		if m.elite {
			r = '*'
		}
		if m.id == g.target {
			r, st = 'M', focus
		}
		if m.wind > 0 {
			r, st = '!', alert
		}
		dot(m.point, r, st)
	}
	if g.walking {
		dot(g.goal, 'x', mint)
	}
	if r := g.localRescue(); r.phase != 0 {
		dot(r.point, 'R', mint)
	}
	dot(g.here, '@', heroStyle)
	if g.panel == "map" {
		dot(g.aim, 'X', focus)
	}
}

func (g *game) tile(p point) (rune, tcell.Style) {
	switch g.data.fixtures[g.key][p] {
	case "merchant":
		return '+', mint
	case "npc", "driver", "scout":
		return 'N', gold
	case "board", "sign":
		return 'B', gold
	case "olive", "cypress":
		return '^', tree
	case "brazier", "crystal":
		return '*', gold
	case "fountain":
		return '~', water
	case "wagon", "stall", "table":
		return '#', wood
	}
	if g.terrain().BlockedAt(p.x, p.y) {
		return '#', stone
	}
	if g.hills {
		switch g.data.surfaces[p] {
		case "water":
			return '~', water
		case "ramp":
			return '/', wood
		case "terrace":
			return '.', stone
		case "deck":
			if g.floor == 1 {
				return '=', wood
			}
			return ':', stone
		case "grass":
			return ',', grass
		}
	}
	if g.key == "grassland" || g.key == "greenmarch" || g.key == "elfwood" {
		if (p.x*53+p.y*17)%13 == 0 {
			return ',', grass
		}
		return '.', grass
	}
	return '.', path
}

func roleTitle(p character, noa int) string {
	if noa == 2 {
		return "无职"
	}
	if p.job == 90 {
		return "英灵"
	}
	if p.job == 1 && p.look == 2 {
		return starters[5].title
	}
	if p.job >= 1 && p.job <= 5 {
		return starters[p.job-1].title
	}
	return "旅人"
}

func (c canvas) overlay(g *game) {
	title := map[string]string{"menu": "冒险菜单", "shop": "药商", "asking": "询价中", "quote": "确认交易", "party": "队伍",
		"stats": "角色与技能", "bag": "行囊与装备", "routes": "目的地", "help": "操作指南", "log": "旅途记录"}[g.panel]
	lines := []string{}
	hint := "Esc 关闭"
	active := -1
	switch g.panel {
	case "noa":
		title = "Noa Titan 的祝福"
		lines = []string{"要永久转为无职吗？", "保留等级、加点和招式，可用五职武器。", "四项成长改为每级各 1 点，失去原职业专长。", "经验、熟练度按一成获得。", "", "Y  确认转职     Esc  保留祝福，稍后再来"}
	case "menu":
		lines = []string{"Enter     返回游戏", "R         返回角色名册", "Q         退出客户端"}
		if g.mode == "demo" {
			lines = append(lines, "", "临时世界在关闭客户端时清除。")
		}
	case "help":
		lines = []string{
			"WASD / 方向键  逐格移动      X  停止寻路或追击",
			"G  选择目的地                M  移动地图光标，Enter 前往",
			"PgUp  出城或西行             PgDn  下一个出口",
			"E  交互或交猎证              F  走近并拾取一件",
			"Tab  选择敌人                空格  连续普攻，再按停止",
			"1–6  对目标施放一次技能      J / K  生命药 / 法力药",
			"I  背包、换装、修理    T  药商询价    C  加点",
			"P  队伍    Enter  聊天       V  日志    Esc  返回",
			"",
			"@ 自己    P 玩家    N 居民   + 商人   B 看板    > 出口",
			"m 敌人    M 目标    * 精英   ! 蓄力   $ 掉落    # 阻挡",
			"",
			"出城后按空格追击最近的怪。击杀后按 F 拾取。",
			"战斗不会因开窗暂停。"}
	case "log":
		end := max(0, len(g.log)-g.cursor)
		for _, s := range g.log[max(0, end-(c.h-7)):end] {
			lines = append(lines, strings.Split(runewidth.Wrap(s, 62), "\n")...)
		}
		lines = lines[max(0, len(lines)-(c.h-7)):]
		hint = "↑↓ 翻阅   Esc 关闭"
	case "routes":
		for _, d := range g.routes() {
			lines = append(lines, fmt.Sprintf("%3d,%2d     %s", d.x, d.y, d.label))
		}
		hint = "↑↓ 选择   Enter 自动寻路   X 可中止"
		active = g.cursor
	case "stats":
		if g.axes.seen != 15 {
			lines = []string{"正在同步角色…"}
			break
		}
		for i, s := range []string{"力量", "敏捷", "体质", "精神"} {
			lines = append(lines, fmt.Sprintf("%s    %4d       已投 %3d    本次 +%d", s, g.axes.value[i], g.axes.invested[i], g.axes.draft[i]))
		}
		active = g.cursor
		lines = append(lines, fmt.Sprintf("剩余 %d 点   已提交的点数无法在此撤回", g.axes.remaining()), "")
		for i, name := range skills[g.hero.job] {
			if name == "" {
				continue
			}
			state := "未习得"
			if g.known&(1<<i) != 0 {
				state = "可用"
			}
			lines = append(lines, fmt.Sprintf("%d    %s    %s", i+1, name, state))
		}
		hint = "↑↓ 选择   ← → 调整草稿   Y 提交加点   Esc 放弃草稿"
	case "bag":
		overflow := 0
		for _, i := range g.bag {
			box := map[int]string{1: "行囊", 2: "装备", 3: "暂存"}[i.box]
			slot := i.slot
			if i.box == 3 {
				overflow++
				slot = overflow
			}
			s := fmt.Sprintf("%s %02d   %s  ×%d", box, slot, g.data.itemName(i.tpl), i.qty)
			if i.tpl == 2000051 {
				s += fmt.Sprintf(" %s (%d,%d)", g.data.location(i.digMap, i.dig.x), i.dig.x, i.dig.y)
			}
			if i.tpl == 2000052 && i.box == 1 {
				s += "  兑换 1000 AQUA"
			}
			if i.full > 0 {
				s += fmt.Sprintf("   耐久 %d/%d", i.dur, i.full)
			}
			if i.bound > 0 {
				s += "   绑定"
			}
			lines = append(lines, s)
		}
		hint = "↑↓ 选择   Enter 使用 / 装卸 / 领取   S 卖一件   R 修理"
		active = g.cursor
	case "shop":
		for _, id := range medicines {
			lines = append(lines, g.data.itemName(id))
		}
		hint = "在城内药商附近按 Enter 询价，Esc 返回后可按 G 导航"
		active = g.cursor
	case "asking":
		lines = []string{"正在等待商人报价…"}
	case "quote":
		lines = []string{g.offer.label, fmt.Sprintf("本单 %d AQUA    余额 %d AQUA", g.offer.price, g.coins)}
		hint = "Y 确认交易   Esc 放弃"
	case "party":
		p := g.group
		if p.invited {
			lines = []string{"收到 " + p.names[p.leader] + " 的邀请"}
			hint = "Enter 加入   X 拒绝"
		} else {
			for id, s := range p.names {
				if id == p.leader {
					s += "  (队长)"
				}
				lines = append(lines, s)
			}
			sort.Strings(lines)
			hint = "Enter 建队"
			if p.id != 0 {
				hint = "X 离队"
			}
			lines = append(lines, "", "同图玩家")
			if p.id != 0 && p.leader == g.hero.id {
				hint = "↑↓ 选择   Enter 邀请   X 离队"
				active = g.cursor + len(lines)
			}
			for _, id := range g.candidates() {
				lines = append(lines, g.people[id].name)
			}
		}
	}
	if len(lines) == 0 {
		lines = []string{"暂无记录"}
	}
	rows := min(len(lines), c.h-7)
	start := max(0, min(active-rows+1, len(lines)-rows))
	x, y := c.box(68, rows+6, title+"    Esc 返回")
	for j, s := range lines[start : start+rows] {
		st := base
		if j+start == active {
			st = focus
		}
		c.bar(x, y+j+1, 64, st, "  "+s)
	}
	c.text(x, y+rows+2, 64, mint, hint)
	c.text(x, y+rows+3, 64, dim, g.notice)
}
