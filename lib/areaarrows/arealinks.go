package areaarrows

import (
	"cmp"
	"fmt"
	killstorage "main/lib/killstorage-duckdb"
	"math"
	"slices"
	"strings"
)

// mapViewSize is the width and the height of the map in the svg view
const mapViewSize = 2048

const (
	// maxPieces is the limit for the hills of the density, before the merge
	maxPieces = 1000
	// maxAreas is the limit before the link cutoff
	maxAreas = 64
	maxLinks = 24
	minLink  = 5
	// boxMargin is the smallest distance from the box to a shape, in meters
	boxMargin = 5
	// two pieces have a clear valley between them when the density goes below this
	// share of the lower peak
	valley = 0.6
	// a merged shape is not longer than the map divided by maxShapeShare
	maxShapeShare = 8
)

// areaShape is a place where many kills have an end. x and z are its densest cell.
type areaShape struct {
	grid                   *cellGrid
	id                     uint16
	x, z                   int
	peak                   float32
	minX, maxX, minZ, maxZ int
}

func (a *areaShape) has(x, z int) bool { return a.grid.shapeAt(x, z) == a.id }

// outline gives the svg path around the shape, with the shape on the left
func (a *areaShape) outline(out *strings.Builder) {
	x, z := a.minX, a.minZ
	for !a.has(x, z) {
		x++
	}
	fmt.Fprintf(out, "M%d %d", x, z)
	startX, startZ, run := x, z, 0
	dx, dz := 1, 0
	for {
		x, z, run = x+dx, z+dz, run+1
		if x == startX && z == startZ {
			out.WriteString("z")
			return
		}
		turnX, turnZ := -dz, dx
		if a.has(x+(dx+turnX-1)/2, z+(dz+turnZ-1)/2) {
			turnX, turnZ = dz, -dx
			if !a.has(x+(dx+turnX-1)/2, z+(dz+turnZ-1)/2) {
				continue
			}
		}
		if dx != 0 {
			fmt.Fprintf(out, "h%d", run*dx)
		} else {
			fmt.Fprintf(out, "v%d", run*dz)
		}
		dx, dz, run = turnX, turnZ, 0
	}
}

const (
	blurReach = 5
	blockSize = 16
	// the window holds a block with the cells around it that its density needs
	windowMargin = blurReach + 1
	windowSize   = blockSize + 2*windowMargin
)

// densityBlock holds the density of a block of cells, and the piece of each cell
type densityBlock struct {
	density [blockSize * blockSize]float32
	piece   [blockSize * blockSize]uint16
}

// cellGrid sorts the ends of the kills by blocks of cells. Only the blocks that
// the search reads get a density, so a large map needs no large grid.
type cellGrid struct {
	ends          [][2]int16
	order         []int32
	starts        []int32
	columns, rows int
	blocks        []densityBlock
	// blockAt is the index in blocks plus 1
	blockAt []int32
	// shapes is the number of the shape for each piece. Piece 0 is no piece.
	shapes []uint16
	window [windowSize * windowSize]float32
}

// loadDensity fills the window around a block with the kills, blurred with a
// sigma of 2 cells, and it stores the block
func (g *cellGrid) loadDensity(block int) {
	kernel := [blurReach + 1]float32{1, 0.8825, 0.6065, 0.3247, 0.1353, 0.0439}
	g.window = [windowSize * windowSize]float32{}
	column, row := block%g.columns, block/g.columns
	x0, z0 := column*blockSize-windowMargin, row*blockSize-windowMargin
	for bz := max(row-1, 0); bz <= min(row+1, g.rows-1); bz++ {
		for bx := max(column-1, 0); bx <= min(column+1, g.columns-1); bx++ {
			near := bz*g.columns + bx
			for _, i := range g.order[g.starts[near]:g.starts[near+1]] {
				x, z := int(g.ends[i][0])-x0, int(g.ends[i][1])-z0
				if x >= 0 && z >= 0 && x < windowSize && z < windowSize {
					g.window[z*windowSize+x]++
				}
			}
		}
	}
	for _, step := range [2]int{1, windowSize} {
		in := g.window
		g.window = [windowSize * windowSize]float32{}
		for at, n := range in {
			if n == 0 {
				continue
			}
			pos := at / step % windowSize
			for i := max(pos-blurReach, 0); i <= min(pos+blurReach, windowSize-1); i++ {
				g.window[at+(i-pos)*step] += n * kernel[max(i-pos, pos-i)]
			}
		}
	}
	g.blocks = append(g.blocks, densityBlock{})
	g.blockAt[block] = int32(len(g.blocks))
	density := &g.blocks[len(g.blocks)-1].density
	for z := range blockSize {
		copy(density[z*blockSize:(z+1)*blockSize], g.window[(z+windowMargin)*windowSize+windowMargin:])
	}
}

// cell gives the density and the piece of a cell. It is nil outside of the map.
func (g *cellGrid) cell(x, z int) (density *float32, piece *uint16) {
	if x < 0 || z < 0 || x >= g.columns*blockSize || z >= g.rows*blockSize {
		return nil, nil
	}
	block := z/blockSize*g.columns + x/blockSize
	if g.blockAt[block] == 0 {
		g.loadDensity(block)
	}
	b, at := &g.blocks[g.blockAt[block]-1], z%blockSize*blockSize+x%blockSize
	return &b.density[at], &b.piece[at]
}

// shapeAt gives the number of the shape at a cell, and 0 for no shape
func (g *cellGrid) shapeAt(x, z int) uint16 {
	if x < 0 || z < 0 || x >= g.columns*blockSize || z >= g.rows*blockSize {
		return 0
	}
	block := g.blockAt[z/blockSize*g.columns+x/blockSize]
	if block == 0 {
		return 0
	}
	return g.shapes[g.blocks[block-1].piece[z%blockSize*blockSize+x%blockSize]]
}

// findShapes makes a piece from each hill of the density, from the densest peak
// down. A piece goes downhill over the connected cells with 30% of its peak or
// more. Then the pieces with no clear valley between them become one shape. No
// shape gets a cell of the box with its margin, given as the first and the last
// cell of its two axes.
func findShapes(ends [][2]int16, columns, rows int, boxX, boxZ [2]int) []areaShape {
	g := &cellGrid{
		ends:    ends,
		order:   make([]int32, len(ends)),
		columns: (columns-1)/blockSize + 1,
		rows:    (rows-1)/blockSize + 1,
	}
	blocks := g.columns * g.rows
	g.starts, g.blockAt = make([]int32, blocks+1), make([]int32, blocks)
	blockOf := func(end [2]int16) int { return int(end[1])/blockSize*g.columns + int(end[0])/blockSize }
	for _, end := range ends {
		g.starts[blockOf(end)]++
	}
	// a block with few kills cannot hold the peak of a key area
	least := max(slices.Max(g.starts)/25, 2)
	sum, full := int32(0), 0
	for i, n := range g.starts {
		if n >= least {
			full++
		}
		sum += n
		g.starts[i] = sum
	}
	for i, end := range ends {
		block := blockOf(end)
		g.starts[block]--
		g.order[g.starts[block]] = int32(i)
	}

	g.blocks = make([]densityBlock, 0, full+full/4)
	pieces := []areaShape{}
	around := [8]int{-windowSize - 1, -windowSize, -windowSize + 1, -1, 1, windowSize - 1, windowSize, windowSize + 1}
	for block := range blocks {
		if g.starts[block+1]-g.starts[block] < least {
			continue
		}
		g.loadDensity(block)
		for z := range blockSize {
			for x := range blockSize {
				at := (z+windowMargin)*windowSize + x + windowMargin
				density := g.window[at]
				if density > 0 && !slices.ContainsFunc(around[:], func(d int) bool { return g.window[at+d] > density }) {
					x, z := block%g.columns*blockSize+x, block/g.columns*blockSize+z
					pieces = append(pieces, areaShape{x: x, z: z, peak: density, minX: x, maxX: x, minZ: z, maxZ: z})
				}
			}
		}
	}
	slices.SortFunc(pieces, func(a, b areaShape) int {
		return cmp.Or(cmp.Compare(b.peak, a.peak), a.z-b.z, a.x-b.x)
	})

	// a border is between two cells of different pieces. Its density is the lower one.
	type border struct {
		a, b    uint16
		density float32
	}
	borders := []border{}
	queue := [][2]int{}
	sides := [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
	n := 0
	for _, p := range pieces {
		if n == maxPieces {
			break
		}
		if p.x >= boxX[0] && p.x <= boxX[1] && p.z >= boxZ[0] && p.z <= boxZ[1] {
			continue
		}
		_, piece := g.cell(p.x, p.z)
		if *piece != 0 {
			continue
		}
		pieces[n] = p
		n++
		id := uint16(n)
		*piece = id
		queue = append(queue[:0], [2]int{p.x, p.z})
		for i := 0; i < len(queue); i++ {
			x, z := queue[i][0], queue[i][1]
			from, _ := g.cell(x, z)
			density := *from
			for _, d := range sides {
				x, z := x+d[0], z+d[1]
				next, piece := g.cell(x, z)
				if next == nil || *piece == id || x >= boxX[0] && x <= boxX[1] && z >= boxZ[0] && z <= boxZ[1] {
					continue
				}
				if *piece != 0 {
					borders = append(borders, border{id, *piece, min(density, *next)})
				} else if *next >= 0.3*p.peak && *next <= 1.03*density {
					*piece = id
					queue = append(queue, [2]int{x, z})
				}
			}
		}
		for _, c := range queue {
			s := &pieces[n-1]
			s.minX, s.maxX, s.minZ, s.maxZ = min(s.minX, c[0]), max(s.maxX, c[0]), min(s.minZ, c[1]), max(s.maxZ, c[1])
		}
	}
	pieces = pieces[:n]

	// the highest borders merge first, so a shape that gets too long stops at its
	// deepest valley
	slices.SortStableFunc(borders, func(a, b border) int { return cmp.Compare(b.density, a.density) })
	g.shapes = make([]uint16, n+1)
	for i := range g.shapes {
		g.shapes[i] = uint16(i)
	}
	find := func(i uint16) uint16 {
		for g.shapes[i] != i {
			g.shapes[i] = g.shapes[g.shapes[i]]
			i = g.shapes[i]
		}
		return i
	}
	longest := max(columns, rows) / maxShapeShare
	for _, b := range borders {
		// the lower number has the higher peak
		high, low := find(b.a), find(b.b)
		if high == low {
			continue
		}
		high, low = min(high, low), max(high, low)
		a, l := &pieces[high-1], &pieces[low-1]
		minX, maxX, minZ, maxZ := min(a.minX, l.minX), max(a.maxX, l.maxX), min(a.minZ, l.minZ), max(a.maxZ, l.maxZ)
		if b.density < valley*l.peak || b.density < 0.3*a.peak || max(maxX-minX, maxZ-minZ) >= longest {
			continue
		}
		a.minX, a.maxX, a.minZ, a.maxZ = minX, maxX, minZ, maxZ
		g.shapes[low] = high
	}

	shapes := make([]areaShape, 0, min(n, maxAreas))
	for i := range pieces {
		id := uint16(i + 1)
		g.shapes[id] = find(id)
		if g.shapes[id] == id && len(shapes) < maxAreas {
			shapes = append(shapes, pieces[i])
			pieces[i].id = uint16(len(shapes))
		}
	}
	for i, id := range g.shapes[1:] {
		g.shapes[i+1] = pieces[id-1].id
	}
	for i := range shapes {
		shapes[i].grid, shapes[i].id = g, uint16(i+1)
	}
	return shapes
}

// areaLink holds the kills in both directions between the box and one shape.
// Its x and z add up the positions in the box, in meters on the map.
type areaLink struct {
	shape         *areaShape
	kills, deaths int
	x, z          int
}

type Arrows struct {
	// the box is in the units of the svg view
	box            [4]float64
	cell           int
	scaleX, scaleZ float64
	Links          []areaLink
}

// FindArrows gives the key links between the box and the rest of the map
func FindArrows(kills []killstorage.AreaKill, box [4]float64, mapW, mapH float64) Arrows {
	left, right := min(box[0], box[2]), max(box[0], box[2])
	top, bottom := min(box[1], box[3]), max(box[1], box[3])
	// the cells are 2 meters wide, and wider for a box above 500 meters
	cell := int(min(max(max((right-left)*mapW, (bottom-top)*mapH)/250, 2), 8))
	ret := Arrows{
		box:    [4]float64{left * mapViewSize, top * mapViewSize, right * mapViewSize, bottom * mapViewSize},
		cell:   cell,
		scaleX: float64(cell) / mapW * mapViewSize,
		scaleZ: float64(cell) / mapH * mapViewSize,
	}
	boxCells := func(from, to, size float64) [2]int {
		return [2]int{(int(math.Round(from*size)) - boxMargin) / cell, (int(math.Round(to*size)) - 1 + boxMargin) / cell}
	}
	boxX, boxZ := boxCells(left, right, mapW), boxCells(1-bottom, 1-top, mapH)
	kills = slices.DeleteFunc(kills, func(k killstorage.AreaKill) bool {
		x, z := int(k.Outside[0])/cell, int(k.Outside[1])/cell
		return x >= boxX[0] && x <= boxX[1] && z >= boxZ[0] && z <= boxZ[1]
	})
	if len(kills) == 0 {
		return ret
	}
	ends := make([][2]int16, len(kills))
	for i, k := range kills {
		ends[i] = [2]int16{k.Outside[0] / int16(cell), k.Outside[1] / int16(cell)}
	}
	shapes := findShapes(ends, int(mapW)/cell+1, int(mapH)/cell+1, boxX, boxZ)

	if len(shapes) == 0 {
		return ret
	}
	links := make([]areaLink, len(shapes))
	total := 0
	for i := range shapes {
		links[i].shape = &shapes[i]
	}
	for i, k := range kills {
		id := shapes[0].grid.shapeAt(int(ends[i][0]), int(ends[i][1]))
		if id == 0 {
			continue
		}
		l := &links[id-1]
		if k.Won {
			l.kills++
		} else {
			l.deaths++
		}
		l.x += int(k.Inside[0])
		l.z += int(k.Inside[1])
		total++
	}
	slices.SortStableFunc(links, func(a, b areaLink) int { return b.kills + b.deaths - a.kills - a.deaths })
	// the key set is the strongest links that hold 60% of the linked kills. Each
	// one has a third of the kills of the second link or more, so one large shape
	// does not hide the others.
	second := links[min(1, len(links)-1)]
	sum := 0
	for _, l := range links[:min(len(links), maxLinks)] {
		n := l.kills + l.deaths
		if n < max(minLink, (second.kills+second.deaths)/3) || sum*100 >= total*60 {
			break
		}
		sum += n
		ret.Links = append(ret.Links, l)
	}
	return ret
}

// ends gives the two ends of an arrow in the svg view. The arrow is on the line
// from the mean position of the kills in the box to the peak of the shape. It
// goes from the border of the box to the outline of the shape.
func (a *Arrows) ends(l areaLink) (x1, y1, x2, y2 float64) {
	n := float64(l.kills + l.deaths)
	x, z := (float64(l.x)/n+0.5)/float64(a.cell), (float64(l.z)/n+0.5)/float64(a.cell)
	dx, dz := float64(l.shape.x)+0.5-x, float64(l.shape.z)+0.5-z
	length := math.Hypot(dx, dz)
	dx, dz = dx/length, dz/length
	// the distances are in cells from the mean position in the box
	outline := max(length-float64(l.shape.maxX-l.shape.minX+l.shape.maxZ-l.shape.minZ)-1, 0)
	for outline < length && !l.shape.has(int(math.Floor(x+dx*outline)), int(math.Floor(z+dz*outline))) {
		outline += 0.25
	}
	borderX, borderZ := a.box[2]/a.scaleX, (mapViewSize-a.box[1])/a.scaleZ
	if dx < 0 {
		borderX = a.box[0] / a.scaleX
	}
	if dz < 0 {
		borderZ = (mapViewSize - a.box[3]) / a.scaleZ
	}
	border := math.Inf(1)
	if dx != 0 {
		border = (borderX - x) / dx
	}
	if dz != 0 {
		border = min(border, (borderZ-z)/dz)
	}
	// a shape next to the box leaves no space, so its arrow starts inside the box
	least := min(10, (a.box[2]-a.box[0])/a.scaleX/2, (a.box[3]-a.box[1])/a.scaleZ/2)
	border = min(border, outline-least)
	return (x + dx*border) * a.scaleX, mapViewSize - (z+dz*border)*a.scaleZ,
		(x + dx*outline) * a.scaleX, mapViewSize - (z+dz*outline)*a.scaleZ
}

// spread moves the sorted angles apart until no two are closer than least
func spread(angles []float64, least float64) []float64 {
	out := slices.Clone(angles)
	for range 200 {
		for i := range out {
			next, turn := i+1, 0.0
			if next == len(out) {
				next, turn = 0, 2*math.Pi
			}
			if push := (least - (out[next] + turn - out[i])) / 2; push > 0 && next != i {
				out[i] -= push
				out[next] += push
			}
		}
	}
	return out
}

// areaArrow is the arrow of one link, or of a group of links with no shape. The
// angle is the direction from the center of the box, and near is the distance from
// there to the start. The move of the start is in screen pixels.
type areaArrow struct {
	shape          *areaShape
	kills, deaths  int
	x1, y1, x2, y2 float64
	angle, near    float64
	moveX, moveY   float64
}

func (a *areaArrow) length() float64 { return math.Hypot(a.x2-a.x1, a.y2-a.y1) }

func (a *areaArrow) title(out *strings.Builder) {
	total := a.kills + a.deaths
	fmt.Fprintf(out, `<title>Groupable kill records between place/s: %d
Selected area killed %d (%.1f%%) to that direction
Selected area got killed from that direction %d (%.1f%%)</title>`,
		total, a.kills, float64(a.kills)/float64(total)*100, a.deaths, float64(a.deaths)/float64(total)*100)
}

// width has three steps, and most is the number of kills of the strongest arrow
func (a *areaArrow) width(most int) float64 {
	n := a.kills + a.deaths
	switch {
	case n*3 >= most*2:
		return 4
	case n*2 >= most:
		return 2.5
	}
	return 1.5
}

// draw writes the arrow for the styles, which make the sizes that do not change
// with the zoom. Each color with a count above 0 stays visible. In an exchange of
// 4 to 1 or more, only the larger color has a head.
func (a *areaArrow) draw(out *strings.Builder, class string, width, ring float64) {
	share := float64(a.kills) / float64(a.kills+a.deaths)
	// the smallest length of a color, in half heads
	least := min(a.kills, a.deaths, 1)
	if a.kills < 4*a.deaths && a.deaths < 4*a.kills {
		least = 2
	}
	sin, cos := math.Sincos(a.angle)
	fmt.Fprintf(out, `<g class="%s" style="--w:%v;--share:%.3f;--least:%d;--x1:%.2f;--y1:%.2f;--x2:%.2f;--y2:%.2f;--far:%.2f;--near:%.2f;--ring:%.1f;--cos:%.3f;--sin:%.3f;--move-x:%.1f;--move-y:%.1f">`,
		class, width, share, least, a.x1, a.y1, a.x2, a.y2, a.length(), a.near, ring, cos, sin, a.moveX, a.moveY)
	side := func(class string, n, other int) {
		if n == 0 {
			return
		}
		head := `<path class="head" d="M0 0L-2-.9V.9z"/>`
		if other >= 4*n {
			class, head = class+" tail", ""
		}
		fmt.Fprintf(out, `<g class="%s"><path class="line case" d="M0-.5H1V.5H0z"/><path class="line" d="M0-.5H1V.5H0z"/>%s</g>`, class, head)
	}
	side("kills", a.kills, a.deaths)
	side("deaths", a.deaths, a.kills)
	out.WriteString(`<path class="hover" d="M0-1H1V1H0z"/></g>`)
}

// the arrows of one group are in a sector of 20 degrees, and the longest one has
// 2 times the length of the shortest one or less
const (
	groupAngle = math.Pi / 9
	groupScale = math.Ln2
)

// groupArrows divides the arrows, which key puts in order, at the widest space
// between neighbors, until no group is wider than span
func groupArrows(groups [][]areaArrow, arrows []areaArrow, span float64, key func(*areaArrow) float64) [][]areaArrow {
	space := func(from, to int) float64 { return key(&arrows[to]) - key(&arrows[from]) }
	if space(0, len(arrows)-1) <= span {
		return append(groups, arrows)
	}
	cut := 1
	for i := 2; i < len(arrows); i++ {
		if space(i-1, i) > space(cut-1, cut) {
			cut = i
		}
	}
	return groupArrows(groupArrows(groups, arrows[:cut], span, key), arrows[cut:], span, key)
}

// hull gives the convex polygon around the points, and it sorts them
func hull(points [][2]float64) [][2]float64 {
	slices.SortFunc(points, func(a, b [2]float64) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	out := make([][2]float64, 0, 2*len(points))
	for range 2 {
		start := len(out)
		for _, p := range points {
			for len(out) >= start+2 {
				a, b := out[len(out)-2], out[len(out)-1]
				if (b[0]-a[0])*(p[1]-a[1])-(b[1]-a[1])*(p[0]-a[0]) > 0 {
					break
				}
				out = out[:len(out)-1]
			}
			out = append(out, p)
		}
		out = out[:len(out)-1]
		slices.Reverse(points)
	}
	return out
}

// SVG draws one arrow for each group of links in about the same direction. When
// the pointer is on a group, the styles show the arrow of each link in its place.
// Orange is the share of the kills from the box, and blue is the share of the
// deaths in the box. The head of a color is at its victims.
func (a *Arrows) SVG() string {
	if len(a.Links) == 0 {
		return ""
	}
	centerX, centerY := (a.box[0]+a.box[2])/2, (a.box[1]+a.box[3])/2
	most := a.Links[0].kills + a.Links[0].deaths
	arrows := make([]areaArrow, len(a.Links), 2*len(a.Links))
	for i, l := range a.Links {
		x1, y1, x2, y2 := a.ends(l)
		arrows[i] = areaArrow{
			shape: l.shape, kills: l.kills, deaths: l.deaths, x1: x1, y1: y1, x2: x2, y2: y2,
			angle: math.Atan2(y2-centerY, x2-centerX), near: math.Hypot(x1-centerX, y1-centerY),
		}
	}
	byAngle := func(a, b areaArrow) int { return cmp.Compare(a.angle, b.angle) }
	slices.SortFunc(arrows, byAngle)
	// the circle opens at its widest angle with no arrow
	first, widest := 0, arrows[0].angle+2*math.Pi-arrows[len(arrows)-1].angle
	for i := 1; i < len(arrows); i++ {
		if gap := arrows[i].angle - arrows[i-1].angle; gap > widest {
			first, widest = i, gap
		}
	}
	for _, l := range arrows[:first] {
		l.angle += 2 * math.Pi
		arrows = append(arrows, l)
	}
	// a close shape does not get a group with the far ones, as the merged arrow
	// stops at the nearest shape
	groups := [][]areaArrow{}
	for _, sector := range groupArrows(nil, arrows[first:], groupAngle, func(a *areaArrow) float64 { return a.angle }) {
		slices.SortFunc(sector, func(a, b areaArrow) int { return cmp.Compare(a.length(), b.length()) })
		groups = groupArrows(groups, sector, groupScale, func(a *areaArrow) float64 { return math.Log(max(a.length(), 1)) })
	}
	meanAngle := func(group []areaArrow) float64 {
		sum, n := 0.0, 0
		for _, l := range group {
			sum += l.angle * float64(l.kills+l.deaths)
			n += l.kills + l.deaths
		}
		return sum / float64(n)
	}
	slices.SortFunc(groups, func(a, b []areaArrow) int { return cmp.Compare(meanAngle(a), meanAngle(b)) })

	merged := make([]areaArrow, len(groups))
	mostMerged := 0
	for i, group := range groups {
		slices.SortFunc(group, byAngle)
		m := &merged[i]
		m.angle = meanAngle(group)
		for _, l := range group {
			m.kills += l.kills
			m.deaths += l.deaths
		}
		mostMerged = max(mostMerged, m.kills+m.deaths)
		sin, cos := math.Sincos(m.angle)
		// the arrow stops at the nearest shape of the group
		far := math.Inf(1)
		for _, l := range group {
			far = min(far, (l.x2-centerX)*cos+(l.y2-centerY)*sin)
		}
		border := min((a.box[2]-a.box[0])/2/math.Abs(cos), (a.box[3]-a.box[1])/2/math.Abs(sin), far/2)
		m.near = border
		m.x1, m.y1 = centerX+cos*border, centerY+sin*border
		m.x2, m.y2 = centerX+cos*far, centerY+sin*far
	}
	// the starts of the arrows are on a ring around the box, so that their heads
	// have space on the screen
	angles := make([]float64, 0, len(a.Links))
	makeRing := func(arrows []areaArrow, space float64) (ring float64) {
		least := min(0.42, 5.8/float64(len(arrows)))
		ring = space / least
		angles = angles[:0]
		for _, l := range arrows {
			angles = append(angles, l.angle)
		}
		for i, moved := range spread(angles, least) {
			l := &arrows[i]
			l.moveX = ring * (math.Cos(moved) - math.Cos(l.angle))
			l.moveY = ring * (math.Sin(moved) - math.Sin(l.angle))
		}
		return ring
	}
	mergedRing := makeRing(merged, 22)
	// a short arrow goes on top, as a long one can cross its shape
	order := make([]int, len(groups))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int { return cmp.Compare(merged[j].length(), merged[i].length()) })
	out := strings.Builder{}
	for _, i := range order {
		group, m := groups[i], &merged[i]
		ring := makeRing(group, 15)
		farthest := math.Hypot(m.moveX, m.moveY)
		points := [][2]float64{{m.x1, m.y1}, {m.x2, m.y2}}
		for _, l := range group {
			farthest = max(farthest, math.Hypot(l.moveX, l.moveY))
			points = append(points, [2]float64{l.x1, l.y1},
				[2]float64{(float64(l.shape.x) + 0.5) * a.scaleX, mapViewSize - (float64(l.shape.z)+0.5)*a.scaleZ})
		}
		slices.SortFunc(group, func(a, b areaArrow) int { return cmp.Compare(b.length(), a.length()) })

		out.WriteString(`<g class="areaGroup">`)
		m.title(&out)
		// the pointer can go across this polygon from one arrow of the group to the next
		fmt.Fprintf(&out, `<path class="reach" style="--margin:%.1f" d="`, farthest+14)
		for j, p := range hull(points) {
			fmt.Fprintf(&out, "%c%.2f %.2f", "ML"[min(j, 1)], p[0], p[1])
		}
		out.WriteString(`z"/>`)
		for j := range group {
			l := &group[j]
			out.WriteString(`<g class="areaLink">`)
			l.title(&out)
			fmt.Fprintf(&out, `<g transform="matrix(%g 0 0 %g 0 %d)">`, a.scaleX, -a.scaleZ, mapViewSize)
			shape := strings.Builder{}
			l.shape.outline(&shape)
			fmt.Fprintf(&out, `<path class="shape case" d="%[1]s"/><path class="shape" d="%[1]s"/></g>`, shape.String())
			l.draw(&out, "arrow", l.width(most), ring)
			out.WriteString(`</g>`)
		}
		// the merged arrow is on top, so the pointer on it always gets the sum of the group
		m.draw(&out, "arrow merged", 2*m.width(mostMerged), mergedRing)
		out.WriteString(`</g>`)
	}
	return out.String()
}
