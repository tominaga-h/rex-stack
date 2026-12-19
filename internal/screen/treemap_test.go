package screen

import "testing"

func TestTreemapCoversTheArea(t *testing.T) {
	r := Rect{X: 3, Y: 2, W: 80, H: 14}
	for _, weights := range [][]float64{
		{5300, 18, 3},
		{10, 10, 10, 10, 10, 10},
		{1},
		{900, 400, 200, 100, 50, 25, 12, 6},
	} {
		tiles := Treemap(r, weights)
		if len(tiles) != len(weights) {
			t.Fatalf("%v: %d tiles", weights, len(tiles))
		}
		seen := map[[2]int]int{}
		for _, tile := range tiles {
			for y := tile.Y; y < tile.Y+tile.H; y++ {
				for x := tile.X; x < tile.X+tile.W; x++ {
					seen[[2]int{x, y}]++
				}
			}
		}
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				if seen[[2]int{x, y}] != 1 {
					t.Fatalf("%v: cell %d,%d is covered %d times", weights, x, y, seen[[2]int{x, y}])
				}
			}
		}
		if len(seen) != r.W*r.H {
			t.Fatalf("%v: tiles leave the area", weights)
		}
	}
}
