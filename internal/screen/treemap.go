package screen

import "sort"

// Tile is one area of a treemap.
type Tile struct {
	Rect
	Index int // the item's place in the list given to Treemap
}

// Treemap lays out items with these weights in r, as rectangles with areas in
// proportion to them and sides as even as the weights allow (the squarified
// layout). A cell is about half as wide as it is tall, so the layout works in
// units where a cell is half a unit wide.
func Treemap(r Rect, weights []float64) []Tile {
	type item struct {
		area float64
		i    int
	}
	var items []item
	total := 0.0
	for _, w := range weights {
		total += max(0, w)
	}
	if total <= 0 || r.W <= 0 || r.H <= 0 {
		return nil
	}
	x, y, w, h := 0.0, 0.0, float64(r.W)/2, float64(r.H)
	for i, wt := range weights {
		if wt > 0 {
			items = append(items, item{wt / total * w * h, i})
		}
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].area > items[b].area })
	var tiles []Tile
	place := func(i int, tx, ty, tw, th float64) {
		tiles = append(tiles, Tile{snap(float64(r.X)+tx*2, float64(r.Y)+ty, tw*2, th), i})
	}
	for len(items) > 0 {
		side := min(w, h)
		worst := func(row []item) float64 {
			s, most, least := 0.0, 0.0, 1e300
			for _, it := range row {
				s += it.area
				most, least = max(most, it.area), min(least, it.area)
			}
			return max(side*side*most/(s*s), s*s/(side*side*least))
		}
		n := 1
		for n < len(items) && worst(items[:n+1]) <= worst(items[:n]) {
			n++
		}
		row := items[:n]
		s := 0.0
		for _, it := range row {
			s += it.area
		}
		last := n == len(items)
		if w >= h {
			// A column at the left.
			cw := s / h
			if last {
				cw = w
			}
			oy := y
			for k, it := range row {
				ch := it.area / s * h
				if k == len(row)-1 {
					ch = y + h - oy
				}
				place(it.i, x, oy, cw, ch)
				oy += ch
			}
			x, w = x+cw, w-cw
		} else {
			// A row along the top.
			rh := s / w
			if last {
				rh = h
			}
			ox := x
			for k, it := range row {
				cw := it.area / s * w
				if k == len(row)-1 {
					cw = x + w - ox
				}
				place(it.i, ox, y, cw, rh)
				ox += cw
			}
			y, h = y+rh, h-rh
		}
		items = items[n:]
	}
	return tiles
}

// snap rounds a rectangle to whole cells, so neighbors meet without gaps.
func snap(x, y, w, h float64) Rect {
	x0, y0 := int(x+0.5), int(y+0.5)
	x1, y1 := int(x+w+0.5), int(y+h+0.5)
	return Rect{x0, y0, x1 - x0, y1 - y0}
}
