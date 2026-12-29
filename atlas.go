package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"reliquia/server/internal/dataspec"
	"reliquia/server/internal/next/night"
)

type point struct{ x, y int }

func (p point) dist(to point) int       { return max(p.x-to.x, to.x-p.x, p.y-to.y, to.y-p.y) }
func (p point) offset(dx, dy int) point { return point{p.x + dx, p.y + dy} }

type destination struct {
	label string
	point
	floor int
}

type atlas struct {
	*dataspec.NextPack
	items     map[int]dataspec.NextItem
	fixtures  map[string]map[point]string
	surfaces  map[point]string
	digest    map[string]string
	elevation string
}

func loadAtlas(root string) (*atlas, error) {
	pack, err := dataspec.CompileNext(filepath.Join(root, "settings", "dataspec_next"))
	if err != nil {
		return nil, err
	}
	a := &atlas{NextPack: pack, items: map[int]dataspec.NextItem{}, fixtures: map[string]map[point]string{}, surfaces: map[point]string{}, digest: map[string]string{}}
	for _, it := range pack.Items {
		a.items[it.ID] = it
	}
	for key := range pack.Terrain {
		a.fixtures[key] = map[point]string{}
		a.digest[key] = fmt.Sprintf("%x", sha256.Sum256(pack.FileBytes["terrain/"+key+".terrain"]))
	}
	// CompileNext has already validated all rectangles and marked occupancy.
	for _, row := range strings.Split(string(pack.FileBytes["maps/fixtures.txt"]), "\n") {
		row = strings.TrimSpace(row)
		if row == "" || strings.HasPrefix(row, "#") {
			continue
		}
		var key, kind string
		var x, y, r, h int
		if _, err := fmt.Sscan(row, &key, &kind, &x, &y, &r, &h); err != nil {
			return nil, err
		}
		for i := x - r; i <= x+r; i++ {
			for j := y; j < y+h; j++ {
				if kind != "gate" || i != x {
					a.fixtures[key][point{i, j}] = kind
				}
			}
		}
	}
	for _, m := range pack.Merchants {
		p := point{m.Path[0], m.Path[1]}
		if m.Key == "royalia.potion" {
			p = point{57, 29}
		}
		if m.Key == "royalia.smith" {
			p = point{27, 35}
		}
		a.fixtures[m.Map][p] = "merchant"
	}
	data, err := os.ReadFile(filepath.Join(root, "settings", "terrain3d", "royalia.json"))
	if err != nil {
		return nil, err
	}
	a.elevation = fmt.Sprintf("%x", sha256.Sum256(data))
	var patches []struct {
		Rect    [4]int
		Surface string
	}
	if err = json.Unmarshal(data, &patches); err != nil {
		return nil, err
	}
	for _, p := range patches {
		r := p.Rect
		if r[0] < 0 || r[1] < 0 || r[2] > 96 || r[3] > 64 {
			return nil, fmt.Errorf("王都地形超出边界")
		}
		for x := r[0]; x < r[2]; x++ {
			for y := r[1]; y < r[3]; y++ {
				a.surfaces[point{x, y}] = p.Surface
			}
		}
	}
	return a, nil
}

func (a *atlas) itemName(tpl int) string {
	if name := a.items[tpl].Name; name != "" {
		return name
	}
	return fmt.Sprintf("物品 #%d", tpl)
}

func zoneKey(key string, x int) string {
	if dataspec.Town(key) {
		return key + ".center"
	}
	if key == "maze" {
		return "maze.hall"
	}
	if key == "tower" {
		return "tower.camp"
	}
	return night.FieldZone(key, x/dataspec.FieldWidth)
}

func (a *atlas) location(key string, x int) string {
	if name, ok := dataspec.ZoneDisplay(zoneKey(key, x)); ok {
		return name
	}
	for _, m := range a.Atlas {
		if m.Key == key {
			return m.Name
		}
	}
	return key
}

func (g *game) placeName() string {
	if g.temple {
		return g.data.Temple.Name + " · Noa Titan"
	}
	if g.mazeFloor != 0 {
		m := g.data.Mazes[g.mazeTheme]
		return fmt.Sprintf("%s · %s %d/%d 层", m.Theme, m.Name, g.mazeFloor, g.mazeDepth)
	}
	return g.data.location(g.key, g.here.x)
}
func (g *game) terrain() *dataspec.TerrainGrid {
	if g.temple {
		return g.data.Temple.Grid
	}
	if g.mazeFloor != 0 {
		return g.data.Mazes[g.mazeTheme].Grid
	}
	return g.data.Terrain[g.key]
}
func (g *game) open(p point, floor int) bool {
	if floor == 1 {
		return g.hills && g.data.surfaces[p] == "deck"
	}
	return !g.terrain().BlockedAt(p.x, p.y) && !(g.hills && g.data.surfaces[p] == "water")
}

func (g *game) safe(p point) bool {
	if g.mazeFloor != 0 {
		return p.dist(point{6, 6}) <= 2
	}
	for _, s := range g.data.Safes {
		if s.Map == g.key && (s.Whole || p.dist(point{s.CX, s.CY}) <= s.R) {
			return true
		}
	}
	return false
}

// Exit coordinates are the final goal of a movement request. Merely passing
// through the exit during a longer route does not change maps.
func (g *game) exits() []destination {
	if g.mazeFloor != 0 {
		out := []destination{{"返回野外 · E", point{6, 6}, 0}}
		if g.mazeState == 1 || g.mazeState == 2 {
			label := "下一层 · E"
			if g.mazeState == 2 {
				label = "挑战迷宫之主 · E"
			}
			out = append(out, destination{label, point{58, 42}, 0})
		}
		return out
	}
	if dataspec.Town(g.key) {
		out := []destination{{"北门 · 出城", point{48, 57}, 0}}
		if g.key == "royalia" {
			return append(out, destination{"精灵主城", point{3, 28}, 0}, destination{"魔法城", point{92, 28}, 0})
		}
		return append(out, destination{"迈锡尼", point{48, 3}, 0})
	}
	out := []destination{{"西口 · 返回", point{3, 32}, 0}}
	if g.key != "wasteland" {
		out = append(out, destination{"东口 · 前进", point{g.data.Terrain[g.key].W - 4, 32}, 0})
	}
	if g.key == "greenmarch" {
		out = append(out, destination{"狼谷", point{dataspec.EastCamp, 37}, 0})
	}
	if g.key == "grassland" {
		out = append(out, destination{"荆棘林地", point{dataspec.FieldWidth + 8, 37}, 0})
	}
	if g.key == "sands" {
		out = append(out, destination{"荆棘林地", point{8, 27}, 0})
	}
	if g.key == "cave" {
		out = append(out, destination{"暮影荒原", point{8, 27}, 0})
	}
	return out
}

func (g *game) routes() []destination {
	out := append(g.exits(), g.portals...)
	if g.temple {
		return append(out, destination{"九头蛇", point{50, 34}, 0}, destination{"囚台 · Noa Titan · E 交谈", point{58, 42}, 0})
	}
	if g.mazeFloor != 0 {
		if len(out) == 1 {
			out = append(out, destination{"首领所在区域", point{58, 42}, 0})
		}
		return out
	}
	for _, it := range g.bag {
		if it.digMap == g.key {
			out = append(out, destination{"藏宝点 · 行囊挖掘", it.dig, 0})
		}
	}
	if dataspec.Town(g.key) {
		out = append(out, destination{"药商 · T 购药", point{56, 29}, 0}, destination{"铁匠 · I 修理", point{26, 35}, 0})
		if g.key == "royalia" {
			out = append(out, destination{"看板 · E 查看猎证", point{46, 33}, 0})
			if g.hills {
				out = append(out, destination{"桥面", point{48, 46}, 1}, destination{"桥下", point{48, 46}, 0})
			}
		}
	} else {
		if g.key == "grassland" {
			out = append(out, destination{"农田 · 乳狼", point{23, 32}, 0}, destination{"麦垛 · E 找兽牙", point{48, 46}, 0})
		}
		for x := 8; x < g.data.Terrain[g.key].W; x += dataspec.FieldWidth {
			out = append(out, destination{g.data.location(g.key, x) + " · 西营", point{x, 32}, 0})
		}
	}
	return out
}
