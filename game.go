package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"reliquia/server/internal/contract"
	"reliquia/server/internal/wire"
)

type character struct {
	id               int64
	name             string
	job, level, look int
	town             string
	noa              int
}

// Card numbers are one-based UI choices, not wire job IDs.
var starters = [...]struct {
	title, town string
	job, look   uint32
	sex         byte
}{
	{"圣骑士", "迈锡尼", 1, 1, 1},
	{"法师", "奥瑟兰", 2, 1, 1},
	{"精灵弓手", "艾露森", 3, 3, 2},
	{"神官", "迈锡尼", 4, 2, 2},
	{"刺客", "艾露森", 5, 1, 1},
	{"女剑士", "迈锡尼", 1, 2, 2},
}

var skills = map[int][6]string{
	1:  {"裂斩", "旋风扫", "跃斩", "战吼", "裂地斩", "圣裁"},
	2:  {"火球", "雷爆", "流星", "冰陨", "烈焰风暴", "霜之新星"},
	3:  {"穿云箭", "箭雨", "凝神射击", "风之步", "贯心箭", "疾风连射"},
	4:  {"圣击", "守护契约", "净水", "庇护", "晨祷", "群体祝福"},
	5:  {"划影", "烟幕", "错步", "追记", "断章", "归鞘"},
	90: {"连斩", "穿步", "回锋", "月弧", "返身", "星辉觉醒"},
}

type peer struct {
	point
	name  string
	floor int
}

type monster struct {
	point
	id, hp, full, wind, level int
	name                      string
	elite                     bool
}

type drop struct {
	point
	id, rev    int64
	tpl, coins int
}

func (d drop) label(a *atlas) string {
	if d.coins > 0 {
		return fmt.Sprintf("%d AQUA", d.coins)
	}
	return a.itemName(d.tpl)
}

type item struct {
	digMap                                string
	dig                                   point
	id, rev                               int64
	box, slot, tpl, qty, dur, full, bound int
}

type snapshot struct {
	temple                                     bool
	noa                                        int
	mazeFloor, mazeDepth, mazeTheme, mazeState int
	portals                                    []destination
	key                                        string
	here                                       point
	hills                                      bool
	floor, level                               int
	hp, maxHP, mp, maxMP                       int
	kills, fangs, known, books, bonus, board   int
	xp, need, coins, wallet                    int64
	bag                                        []item
	people                                     map[int64]peer
}

type batch struct {
	snapshot
	num, pages, index int
	self, objective   bool
}

type party struct {
	id, rev, leader int64
	invited         bool
	names           map[int64]string
}

type trade struct {
	kind                           int
	object, id, rev, price, wallet int64
	label                          string
}

type stats struct {
	value, invested, draft [4]int
	seen, free             int
}

func (a stats) remaining() int {
	n := a.free
	for _, d := range a.draft {
		n -= d
	}
	return n
}

type rescueSite struct {
	point
	phase, guards, seconds int
	captive                string
}

func (g *game) localRescue() rescueSite {
	for i, key := range []string{"grassland", "greenmarch", "shadowmoor"} {
		r := g.rescues[i]
		if g.key == key && (r.phase == 1 || r.phase == 2 || r.phase == 5) || g.key == [3]string{"royalia", "sylvan", "arcana"}[i] && r.phase == 3 {
			return r
		}
	}
	return rescueSite{}
}

type playState struct {
	rescues [3]rescueSite
	axes    stats
	snapshot
	pending         *batch
	scene, action   uint32
	hero            character
	mobs            []monster
	drops           []drop
	group           party
	target          int
	chase           bool
	cast            int
	pickup          int64
	walking         bool
	goal            point
	goalFloor       int
	retry, attackAt time.Time
	offer           trade
}

type config struct{ addr, world, mode string }
type game struct {
	config
	data   *atlas
	conn   *link
	join   <-chan loginResult
	cancel context.CancelFunc
	playState
	roster                             []character
	quick                              bool
	created                            int64
	page, panel, notice                string
	cursor                             int
	aim                                point
	aimFloor                           int
	account, pass, confirm, name, chat string
	job                                int
	log                                []string
	quit                               bool
	ping                               time.Time
}

func newGame(cfg config, data *atlas) *game {
	return &game{config: cfg, data: data, page: "home", job: 1}
}

func (g *game) note(s string, args ...any) {
	if len(args) > 0 {
		s = fmt.Sprintf(s, args...)
	}
	g.notice = s
	g.log = append(g.log, s)
	if len(g.log) > 80 {
		g.log = g.log[len(g.log)-80:]
	}
}

func (g *game) disconnect(msg string) {
	if g.cancel != nil {
		g.cancel()
	}
	if g.conn != nil {
		g.conn.close()
	}
	cfg, data, acct := g.config, g.data, g.account
	*g = *newGame(cfg, data)
	g.account = acct
	g.notice = msg
}

func (g *game) send(id uint16, b *wire.Builder) {
	if g.conn == nil {
		return
	}
	if err := g.conn.write(id, b); err != nil {
		g.disconnect("发送失败，请重新登录")
	}
}

func (g *game) update(m message) {
	if m.err != nil {
		g.disconnect("连接已断开，请重新登录")
		return
	}
	f := m.f
	switch m.id {
	case wire.MsgReject:
		if g.page == "loading" && g.scene == 0 {
			g.page = "roster"
			g.quick = false
			g.cursor = 0
		}
		g.offer = trade{}
		if g.panel == "quote" || g.panel == "asking" {
			g.panel = ""
		}
		if g.panel == "stats" {
			g.panel = ""
		}
		if g.scene != 0 && f.n(1) == int(g.action) {
			g.halt(true)
		}
		if f.n(3) == contract.CodeBusy && g.page == "roster" {
			g.note("该角色还在线，按 T 查看接管选项")
		} else {
			g.note(reason(f.n(3)))
		}
	case wire.MsgKick, wire.MsgError, wire.MsgRedirect:
		g.disconnect("会话结束，请重新登录")
	case wire.MsgReceipt:
		if f.n(4) != 1 || f.q(6) == 0 {
			g.page = "roster"
			g.note("创建失败")
			return
		}
		g.created = f.q(6)
		g.requestRoster(0)
	case wire.MsgPerson:
		if f.n(5) == 0 {
			g.roster = nil
		}
		if f.n(4) > contract.RosterCap || f.n(5) != len(g.roster) {
			g.disconnect("名册分页不完整")
			return
		}
		if f.n(6) == 1 {
			g.roster = append(g.roster, character{f.q(7), f.str(9), f.n(14), f.n(15), f.n(12), f.str(18), f.n(23)})
		}
		if f.n(5)+1 < f.n(4) {
			g.requestRoster(f.n(5) + 1)
			return
		}
		g.page = "roster"
		g.cursor = 0
		g.notice = ""
		for i, c := range g.roster {
			if c.id == g.created {
				g.cursor = i
			}
		}
		if g.quick {
			if len(g.roster) == 0 {
				g.name = "行者" + randomID()[:8]
				g.create()
			} else {
				g.quick = false
				g.enter(false)
			}
		}
	case wire.MsgPresence:
		g.playState = playState{}
		g.log = nil
		g.panel = ""
		g.notice = ""
		g.cursor = 0
		g.page = "loading"
		if f.n(2) == contract.StateLive {
			for _, c := range g.roster {
				if c.id == f.q(3) {
					g.hero = c
				}
			}
			g.scene = uint32(f.n(5))
			if g.hero.id == 0 || g.scene == 0 {
				g.disconnect("无法识别角色，请重新登录")
			} else {
				var request wire.Builder
				request.U32(1, g.scene)
				request.U8(2, 0)
				request.U32(3, 0)
				g.send(wire.MsgRescue, &request)
			}
		} else {
			g.requestRoster(0)
		}
	case wire.MsgBegin, wire.MsgEnd, wire.MsgScene, wire.MsgSelf, wire.MsgEntity, wire.MsgCell, wire.MsgObjective:
		if g.scene == 0 || uint32(f.n(1)) != g.scene || f.q(3) != g.hero.id {
			return
		}
		if err := g.pageData(m.id, f); err != nil {
			g.disconnect(err.Error())
		}
	default:
		if g.scene != 0 && uint32(f.n(1)) == g.scene {
			g.liveMessage(m.id, f)
		}
	}
}

func (s *snapshot) entity(f fields) {
	if f.n(8) == 0 {
		delete(s.people, f.q(16))
		return
	}
	if s.people != nil {
		s.people[f.q(16)] = peer{point{f.n(11) / 4, f.n(12) / 4}, f.str(10), f.n(20)}
	}
}

// Only publish a complete, ordered batch. Standalone entity updates arrive
// between batches when another player walks, travels or disconnects.
func (g *game) pageData(id uint16, f fields) error {
	if id == wire.MsgBegin {
		g.pending = &batch{num: f.n(5), pages: f.n(10)}
		g.pending.people = make(map[int64]peer)
		return nil
	}
	b := g.pending
	if b == nil && id == wire.MsgEntity {
		g.entity(f)
		return nil
	}
	if b == nil || f.n(5) != b.num {
		return fmt.Errorf("快照批次错误")
	}
	if id == wire.MsgEnd {
		if !b.self || !b.objective || b.key == "" || b.index != b.pages || b.index != f.n(8) {
			return fmt.Errorf("快照缺页")
		}
		g.pending = nil
		g.publish(b.snapshot)
		return nil
	}
	if f.n(6) != b.index || b.index >= b.pages {
		return fmt.Errorf("快照页序错误")
	}
	b.index++
	switch id {
	case wire.MsgScene:
		b.key = f.str(7)
		b.temple, b.noa = b.key == "maze" && f.n(41) == 1, f.n(42)
		b.here = point{f.n(13) / 4, f.n(14) / 4}
		b.floor = f.n(25)
		for _, row := range strings.Split(f.str(33), ";") {
			var x, y, n int
			if _, err := fmt.Sscanf(row, "%d,%d,%d", &x, &y, &n); err == nil {
				b.portals = append(b.portals, destination{fmt.Sprintf("迷宫 %d 层 · E 进入", n), point{x, y}, 0})
			}
		}
		grid := g.data.Terrain[b.key]
		digest := g.data.digest[b.key]
		if b.key == "maze" {
			b.mazeFloor, b.mazeDepth, b.mazeTheme, b.mazeState = f.n(34), f.n(35), f.n(36), f.n(39)
			if b.mazeFloor < 1 || b.mazeFloor > b.mazeDepth || b.mazeTheme >= len(g.data.Mazes) {
				return fmt.Errorf("迷宫层数或主题无效")
			}
			m := g.data.Mazes[b.mazeTheme]
			if b.temple {
				m = g.data.Temple
			}
			digest = fmt.Sprintf("%x", sha256.Sum256([]byte(m.Mask)))
			grid = m.Grid
		}
		b.hills = f.str(26) != ""
		if grid == nil || grid.W != f.n(17) || grid.H != f.n(18) || digest != f.str(19) ||
			(b.hills && g.data.elevation != f.str(26)) {
			return fmt.Errorf("地图与服务端不一致，请同步地图文件")
		}
	case wire.MsgSelf:
		b.self = f.q(7) == g.hero.id
		b.level, b.xp, b.need = f.n(11), f.q(13), f.q(15)
		b.hp, b.maxHP, b.mp, b.maxMP = f.n(17), f.n(18), f.n(19), f.n(20)
		b.coins, b.wallet = f.q(21), f.q(23)
		b.kills, b.fangs, b.known, b.books, b.bonus = f.n(30), f.n(31), f.n(32), f.n(33), f.n(34)
	case wire.MsgCell:
		b.bag = append(b.bag, item{f.str(26), point{f.n(27), f.n(28)}, f.q(11), f.q(13), int(f.q(7)), f.n(9), f.n(15), f.n(17), f.n(19), f.n(20), f.n(22)})
	case wire.MsgEntity:
		b.entity(f)
	case wire.MsgObjective:
		b.objective = true
		b.board = f.n(9)
	}
	return nil
}

func (g *game) publish(s snapshot) {
	old := g.snapshot
	g.snapshot = s
	if g.key != old.key || g.mazeFloor != old.mazeFloor {
		g.page = "play"
		g.panel = ""
		g.mobs = nil
		g.drops = nil
		g.target = 0
		g.halt(false)
		g.note("抵达 %s  ·  G 选择去处，? 查看按键", g.placeName())
	} else {
		if old.here.dist(g.here) > 2 {
			g.halt(false)
			g.note("已返回营地")
		}
		if old.kills < g.kills {
			g.note("击杀成功  ·  F 拾取掉落")
		}
		if g.level > old.level {
			g.note("升至 Lv.%d", g.level)
		}
		if g.hp < old.hp {
			g.note("受到 %d 点伤害", old.hp-g.hp)
		}
		if old.coins != g.coins {
			g.note("AQUA %+d  ·  余额 %d", g.coins-old.coins, g.coins)
		}
		if g.board > old.board {
			g.note("猎证已登记，击杀 10 只魔兽并收集 5 枚兽牙")
		}
		if g.noa != old.noa && g.noa == 1 {
			g.note("获得 Noa Titan 的祝福 · G 前往囚台")
		}
		if old.books != g.books {
			g.note("技能书已取得")
		}
		if g.walking && g.here == g.goal && g.floor == g.goalFloor {
			g.walking = false
		}
		if g.panel == "bag" {
			g.cursor = max(0, min(g.cursor, len(g.bag)-1))
		}
	}
}

func (g *game) liveMessage(id uint16, f fields) {
	switch id {
	case wire.MsgAxes:
		idx := f.n(7)
		if idx >= 4 {
			return
		}
		g.axes.seen |= 1 << idx
		g.axes.value[idx] = f.n(13)
		g.axes.invested[idx] = f.n(10)
		g.axes.free = f.n(14)
	case wire.MsgRescueView:
		if len(f) != 24 {
			return
		}
		for i, name := range []string{"女骑士", "精灵", "女法师"} {
			t := byte(4 + 6*i)
			g.rescues[i] = rescueSite{point{f.n(t + 1), f.n(t + 2)}, f.n(t), f.n(t + 3), f.n(byte(22 + i)), name}
		}
	case wire.MsgMobView:
		if f.str(3) != zoneKey(g.key, g.here.x) {
			return
		}
		list := []monster{}
		for i := 0; i < f.n(4); i++ {
			row := strings.Split(f.str(byte(5+i)), ",")
			if len(row) < 10 {
				return
			}
			var v [7]int
			for j := range v {
				n, e := strconv.Atoi(row[j])
				if e != nil {
					return
				}
				v[j] = n
			}
			list = append(list, monster{point{v[1], v[2]}, v[0], v[3], v[4], v[5], v[6], row[9], row[8] == "true"})
		}
		g.mobs = list
		if g.target != 0 && g.selected() == nil {
			g.target = 0
			if g.chase {
				g.halt(true)
			}
		}
	case wire.MsgGroundList:
		if f.str(2) != g.key {
			return
		}
		var list []drop
		for i := 0; i < f.n(3); i++ {
			row := strings.Split(f.str(byte(4+i)), ",")
			if len(row) != 5 && len(row) != 6 {
				return
			}
			var nums [6]int64
			for j, s := range row {
				n, e := strconv.ParseInt(s, 10, 64)
				if e != nil {
					return
				}
				nums[j] = n
			}
			list = append(list, drop{point{int(nums[3]), int(nums[4])}, nums[0], nums[1], int(nums[2]), int(nums[5])})
		}
		g.drops = list
	case wire.MsgPicked:
		g.drops = slices.DeleteFunc(g.drops, func(d drop) bool { return d.id == f.q(2) })
		label := drop{tpl: f.n(4), coins: f.n(5)}.label(g.data)
		if f.n(6) == 3 {
			g.note("%s 已暂存，按 I 选择暂存物后按 Enter 取回", label)
		} else {
			g.note("拾取  %s", label)
		}
	case wire.MsgHit:
		g.hp = f.n(11)
		if f.n(8) != 0 {
			g.note("未命中")
			return
		}
		hit := "命中"
		if f.n(12) == 1 {
			hit = "暴击"
		}
		g.note("%s  ·  造成 %d 点伤害", hit, f.q(9))
	case wire.MsgText:
		g.note("%s  ›  %s", f.str(5), f.str(6))
	case wire.MsgMember:
		g.membership(f)
	case wire.MsgQuote:
		if g.panel == "asking" && g.offer.kind == f.n(11) && g.offer.object == f.q(12) {
			g.offer.id, g.offer.rev, g.offer.price, g.offer.wallet = f.q(7), f.q(9), f.q(19), g.wallet
			g.panel = "quote"
		}
	}
}

func (g *game) membership(f fields) {
	who, pid, rev, state := f.q(7), f.q(9), f.q(11), f.n(16)
	if (state == 0 || state == 3) && who == g.hero.id {
		g.group = party{}
		g.note("已离开队伍")
		return
	}
	p := &g.group
	if p.id == pid && rev < p.rev {
		return
	}
	if p.id != pid || rev > p.rev {
		*p = party{id: pid, rev: rev, names: map[int64]string{}}
	}
	if state == 2 && who == g.hero.id {
		p.invited = true
		g.note("收到组队邀请，按 P 查看")
	}
	if state == 1 {
		p.names[who] = f.str(13)
		if f.n(14) == 1 {
			p.leader = who
		}
		if who == g.hero.id {
			p.invited = false
		}
	}
	if state == 0 || state == 3 {
		delete(p.names, who)
	}
}
