package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"sort"
	"strings"
	"time"

	"reliquia/server/internal/contract"
	"reliquia/server/internal/next/night"
	"reliquia/server/internal/wire"
)

func randomID() string {
	var buf [16]byte
	rand.Read(buf[:])
	return fmt.Sprintf("%x", buf)
}

func (g *game) login(register, quick bool) {
	if quick {
		g.account = "cui" + randomID()[:10]
		g.pass = randomID()
	}
	login, valid := contract.NormLogin(g.account)
	if !valid || g.pass == "" {
		g.notice = "请填写账号和口令"
		return
	}
	if register && !quick && g.pass != g.confirm {
		g.notice = "两次口令不一致"
		return
	}
	cfg, digest, password := g.config, g.data.RulesDigest, g.pass
	g.pass, g.confirm = "", ""
	if quick {
		g.account = ""
	}
	g.quick = quick
	g.page = "loading"
	g.notice = ""
	ctx, cancel := context.WithCancel(context.Background())
	reply := make(chan loginResult)
	g.join, g.cancel = reply, cancel
	go func() {
		l, err := connect(ctx, cfg.addr, cfg.world, digest, login, password, register)
		select {
		case reply <- loginResult{l, err}:
		case <-ctx.Done():
			if l != nil {
				l.close()
			}
		}
	}()
}

func (g *game) connected(result loginResult) {
	g.cancel()
	g.cancel = nil
	g.join = nil
	if result.err != nil {
		g.disconnect(result.err.Error())
		return
	}
	g.conn = result.link
	g.ping = time.Now()
}

func (g *game) requestRoster(page int) {
	var b wire.Builder
	b.Q(2, 0)
	b.U16(4, uint16(page))
	g.send(wire.MsgRoster, &b)
}

func (g *game) create() {
	name, ok := contract.NormChar(g.name)
	if !ok {
		g.notice = "角色名使用 1 至 16 个汉字、字母或数字"
		return
	}
	var b wire.Builder
	b.Str(1, randomID())
	b.Q(2, 0)
	b.Str(4, name)
	b.U8(5, contract.TrackNormal)
	b.U8(6, 0)
	// Look 1 is shared by the knight and wizard. Look 3 is the elf.
	look, sex := uint32(1), byte(1)
	if g.job == 3 {
		look, sex = 3, 2
	}
	b.U32(7, look)
	b.U8(8, sex)
	b.U32(9, uint32(g.job))
	g.page = "loading"
	g.send(wire.MsgCreate, &b)
}

func (g *game) enter(take bool) {
	if g.cursor >= len(g.roster) {
		return
	}
	var b wire.Builder
	b.Q(2, 0)
	b.Q(4, g.roster[g.cursor].id)
	var flag byte
	if take {
		flag = 1
	}
	b.U8(6, flag)
	g.page = "loading"
	g.send(wire.MsgSelect, &b)
}

func (g *game) leave() {
	var b wire.Builder
	b.Q(3, g.hero.id)
	g.panel = ""
	g.page = "loading"
	g.send(wire.MsgLeave, &b)
}

func (g *game) intent() wire.Builder {
	g.action++
	var b wire.Builder
	b.U32(1, g.scene)
	b.U32(2, g.action)
	return b
}

func (g *game) move(p point, floor int) {
	if !g.open(p, floor) {
		g.note("该处无法落脚")
		return
	}
	if p == g.here && floor == g.floor {
		g.note("已在目标位置")
		return
	}
	b := g.intent()
	b.U8(3, 2)
	b.U8(4, 0)
	b.U16(5, uint16(4*p.x+2))
	b.U16(6, uint16(4*p.y+2))
	b.U32(7, 0)
	b.U8(9, byte(floor))
	g.goal = p
	g.goalFloor = floor
	g.walking = true
	g.send(wire.MsgMove, &b)
}

func (g *game) halt(stop bool) {
	g.chase = false
	g.pickup = 0
	g.cast = 0
	g.retry = time.Time{}
	if stop && g.walking {
		b := g.intent()
		b.U8(3, 4)
		b.U8(4, 0)
		b.U16(5, 0)
		b.U16(6, 0)
		b.U32(7, 0)
		g.send(wire.MsgMove, &b)
	}
	g.walking = false
}

func (g *game) travel(to destination) {
	g.halt(true)
	g.panel = ""
	g.note("前往 %s  (%d,%d)  ·  X 停止", to.label, to.x, to.y)
	g.move(to.point, to.floor)
}

func (g *game) interact() {
	g.halt(true)
	if g.temple && g.here.dist(point{58, 42}) <= 1 {
		switch {
		case g.noa == 0:
			g.note("Noa Titan 被囚禁在这里。请先击败九头蛇。")
		case g.hero.job == 90:
			g.note("已获祝福，英灵保留自身职业。")
		case g.noa == 2:
			g.note("你已转为无职。")
		default:
			g.panel = "noa"
		}
		return
	}
	if g.key == "royalia" && g.here.dist(point{46, 34}) <= 2 && g.kills >= 10 && g.fangs >= 5 && g.books&2 == 0 {
		var b wire.Builder
		b.U32(1, g.scene)
		b.Str(2, "hunt")
		b.Q(3, 1)
		b.U32(5, 1)
		b.Q(6, 1)
		b.U8(8, 2)
		b.U32(9, 0)
		b.U32(10, 0)
		g.send(wire.MsgQuest, &b)
		return
	}
	b := g.intent()
	b.U32(3, 0)
	verb := byte(1)
	for _, gate := range g.portals {
		if g.here.dist(gate.point) <= 1 {
			verb = 13
			break
		}
	}
	if g.mazeFloor > 0 {
		verb = 13
		if g.here.dist(point{6, 6}) <= 1 {
			verb = 14
		}
	}
	b.U8(4, verb)
	g.send(wire.MsgInteract, &b)
}

func (g *game) selected() *monster {
	for i, m := range g.mobs {
		if m.id == g.target {
			return &g.mobs[i]
		}
	}
	return nil
}

func (g *game) cycle() {
	if len(g.mobs) == 0 {
		g.note("此处没有敌人")
		return
	}
	// Use stable spawn order after selecting the nearest enemy first.
	nearest := 0
	for i, m := range g.mobs {
		if m.id == g.target {
			g.target = g.mobs[(i+1)%len(g.mobs)].id
			return
		}
		if m.dist(g.here) < g.mobs[nearest].dist(g.here) {
			nearest = i
		}
	}
	g.target = g.mobs[nearest].id
}

func (g *game) attack(slot int) {
	if slot == 0 && g.chase {
		g.halt(true)
		g.note("已停止追击")
		return
	}
	if slot > 0 && g.known&(1<<(slot-1)) == 0 {
		g.note("还未学会这个技能")
		return
	}
	g.halt(true)
	if g.selected() == nil {
		g.cycle()
	}
	if g.selected() == nil {
		return
	}
	g.chase = true
	if slot > 0 {
		g.cast = g.hero.job*100 + slot
	}
}

func (g *game) tick(now time.Time) {
	if g.conn == nil {
		return
	}
	if now.Sub(g.ping) >= 10*time.Second {
		g.ping = now
		var b wire.Builder
		b.U32(1, uint32(now.Unix()))
		g.send(wire.MsgPing, &b)
	}
	if g.page != "play" {
		return
	}
	if g.pickup != 0 {
		for _, d := range g.drops {
			if d.id != g.pickup {
				continue
			}
			if d.dist(g.here) > 2 {
				if !g.walking {
					g.move(d.point, 0)
				}
				return
			}
			g.halt(true)
			var b wire.Builder
			b.U32(1, g.scene)
			b.Str(2, "pick")
			b.Q(3, 1)
			b.Q(5, 1)
			b.U32(7, 0)
			b.Q(8, d.id)
			b.Q(10, d.rev)
			g.send(wire.MsgPick, &b)
			return
		}
		g.halt(true)
	}
	if !g.chase {
		return
	}
	m := g.selected()
	if m == nil {
		g.halt(true)
		return
	}
	inRange := night.BasicReach(g.hero.job, m.x-g.here.x, m.y-g.here.y)
	if g.cast != 0 {
		skill, _ := night.SkillOf(g.cast)
		inRange = m.dist(g.here)*1000 <= skill.Reach
	}
	if !inRange || g.safe(g.here) {
		if !now.Before(g.retry) && (!g.walking || g.goal != m.point) {
			g.move(m.point, 0)
			g.retry = now.Add(400 * time.Millisecond)
		}
		return
	}
	skill := g.cast
	if g.walking {
		g.halt(true)
		g.chase = true
		g.cast = skill
	}
	if skill == 0 && now.Before(g.attackAt) {
		return
	}
	b := g.intent()
	b.U32(3, 1)
	b.U8(4, 1)
	b.U8(5, 1)
	b.U8(6, 0)
	b.U32(7, uint32(skill))
	b.U8(8, 0)
	b.U32(9, uint32(m.id))
	b.U16(10, 0)
	b.U16(11, 0)
	g.attackAt = now.Add(1050 * time.Millisecond)
	if skill != 0 {
		g.note("施放 %s", skills[g.hero.job][skill%100-1])
		g.chase = false
		g.cast = 0
	}
	g.send(wire.MsgAction, &b)
}

func potion(tpl int) byte {
	switch tpl {
	case 2100001, 2100002, 2100003:
		return 1
	case 2100011, 2100012, 2100013:
		return 2
	}
	return 0
}

var medicines = []int{2100001, 2100002, 2100003, 2100011, 2100012, 2100013}

func (g *game) drink(it item) {
	var b wire.Builder
	b.U32(1, g.scene)
	b.Str(2, "drink")
	b.Q(3, 1)
	b.Q(5, 1)
	b.U8(7, potion(it.tpl))
	b.Q(8, it.id)
	b.Q(10, it.rev)
	g.send(wire.MsgDrink, &b)
}

func (g *game) useMedicine(group byte) {
	for _, it := range g.bag {
		if it.box == 1 && potion(it.tpl) == group {
			g.drink(it)
			return
		}
	}
	g.note("没有这种药，可在城内按 G 前往药商")
}

func (g *game) use(it item) {
	var verb byte
	dst, slot := int64(1), 0
	switch it.box {
	case 1:
		if it.tpl == 2000051 {
			if it.digMap != g.key {
				g.note("请先前往 %s", g.data.location(it.digMap, it.dig.x))
				return
			}
			if g.here != it.dig {
				g.travel(destination{"藏宝点", it.dig, 0})
				return
			}
			verb = 16
			break
		}
		if it.tpl == 2000052 {
			verb = 17
			break
		}
		if potion(it.tpl) != 0 {
			g.drink(it)
			return
		}
		t := g.data.items[it.tpl]
		if t.Kind != 1 || t.Slot != 1 {
			g.note("只能装备主手武器或使用药品")
			return
		}
		verb, dst, slot = 2, 2, 1
	case 2:
		verb = 3
	case 3:
		verb = 10
	}
	var b wire.Builder
	b.U32(1, g.scene)
	b.Str(2, "item")
	b.Q(3, 1)
	b.Q(5, 1)
	b.U8(7, verb)
	b.Q(8, it.id)
	b.Q(10, it.rev)
	b.U32(12, 1)
	b.Q(13, int64(it.box))
	b.U32(15, uint32(it.slot))
	b.Q(16, 0)
	b.U8(18, 0)
	b.Q(19, dst)
	b.U32(21, uint32(slot))
	b.Q(22, 0)
	g.send(wire.MsgItem, &b)
}

func (g *game) ask(kind int, object int64, tpl int) {
	g.panel = "asking"
	g.offer = trade{kind: kind, object: object, label: []string{"", "购买", "出售", "修理"}[kind] + "  " + g.data.itemName(tpl)}
	npc := uint32(1)
	if kind == 3 {
		npc = 2
	}
	var b wire.Builder
	b.U32(1, uint32(g.conn.seq)+1)
	b.U32(2, g.scene)
	b.U8(3, byte(kind))
	b.U32(4, npc)
	b.Q(5, object)
	b.Q(7, 0)
	b.U32(9, 1)
	b.U32(10, 0)
	b.Q(11, 0)
	b.Q(13, 0)
	g.send(wire.MsgPrice, &b)
}

func (g *game) accept() {
	o := g.offer
	if o.id == 0 {
		return
	}
	g.panel = ""
	g.offer = trade{}
	var b wire.Builder
	b.U32(1, g.scene)
	b.Str(2, "")
	b.Q(3, 1)
	b.Q(5, 1)
	b.Q(7, o.id)
	b.Q(9, o.rev)
	b.Q(11, o.wallet)
	g.send(wire.MsgConfirm, &b)
}

func (g *game) sendChat() {
	text := strings.TrimSpace(g.chat)
	g.chat = ""
	g.panel = ""
	if text == "" {
		return
	}
	var b wire.Builder
	b.U32(1, uint32(g.conn.seq)+1)
	b.U32(2, g.scene)
	b.U8(3, 1)
	b.Q(4, 0)
	b.Str(6, text)
	b.Q(7, 0)
	g.send(wire.MsgChat, &b)
}

func (g *game) candidates() []int64 {
	var ids []int64
	for id := range g.people {
		if id > 0 && id != g.hero.id && g.group.names[id] == "" {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (g *game) partyAction(verb byte, who int64) {
	var b wire.Builder
	b.U32(1, g.scene)
	b.Str(2, "")
	b.Q(3, 1)
	b.Q(5, 0)
	b.Q(7, 0)
	b.U8(9, verb)
	b.Q(10, who)
	b.U32(12, 0)
	b.U8(13, 0)
	g.send(wire.MsgParty, &b)
}

// Mode 1 inspects. Mode 2 submits the complete proposed allocation.
func (g *game) statsRequest(mode byte) {
	var b wire.Builder
	b.U32(1, g.scene)
	b.Str(2, "")
	b.Q(3, 1)
	b.U8(5, mode)
	for i, v := range g.axes.invested {
		b.U16(byte(6+i), uint16(v+g.axes.draft[i]))
	}
	b.Q(10, 0)
	b.Q(12, 0)
	g.axes = stats{}
	g.send(wire.MsgStats, &b)
}
