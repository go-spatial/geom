package makevalid

import (
	"math/rand"
	"reflect"
	"sort"
	"testing"

	"github.com/go-spatial/geom"
)

func TestTrimRing(t *testing.T) {
	box := geom.NewExtent([2]float64{0, 0}, [2]float64{10, 10})
	tests := map[string]struct {
		ring [][2]float64
		want [][2]float64
	}{
		"all in the box": {
			ring: [][2]float64{{1, 1}, {9, 1}, {9, 9}, {1, 9}},
			want: [][2]float64{{1, 1}, {9, 1}, {9, 9}, {1, 9}},
		},
		"all left of the box": {
			ring: [][2]float64{{-5, 1}, {-3, 20}, {-4, -20}},
			want: nil,
		},
		"around the box": {
			ring: [][2]float64{{-5, -5}, {15, -5}, {15, 15}, {-5, 15}},
			want: [][2]float64{{-5, -5}, {15, -5}, {15, 15}, {-5, 15}},
		},
		"a long way round on the left": {
			ring: [][2]float64{{5, 5}, {-1, 4}, {-9, 3}, {-20, 30}, {-30, -40}, {-2, 6}, {5, 6}},
			want: [][2]float64{{5, 5}, {-1, 4}, {-2, 6}, {5, 6}},
		},
		"round a corner": {
			// left, then above: two runs, the corner point is in both sides
			ring: [][2]float64{{5, 5}, {-1, 5}, {-2, 6}, {-3, 12}, {4, 13}, {5, 14}, {6, 11}, {6, 5}},
			want: [][2]float64{{5, 5}, {-1, 5}, {-3, 12}, {4, 13}, {6, 11}, {6, 5}},
		},
		"run over the end of the ring": {
			ring: [][2]float64{{-3, 3}, {-4, 4}, {5, 5}, {-1, 1}, {-2, 2}},
			want: [][2]float64{{5, 5}, {-1, 1}, {-4, 4}},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := trimToBox(geom.MultiPolygon{{tc.ring}}, box)
			var ring [][2]float64
			if len(got) > 0 {
				ring = got[0][0]
			}
			if !reflect.DeepEqual(ring, tc.want) {
				t.Errorf("got %v, want %v", ring, tc.want)
			}
		})
	}
}

func TestTrimDropsPolygonWithItsHoles(t *testing.T) {
	box := geom.NewExtent([2]float64{0, 0}, [2]float64{10, 10})
	mp := geom.MultiPolygon{
		// outer ring left of the box, a hole (wrongly) in the box
		{{{-9, 0}, {-1, 0}, {-1, 9}, {-9, 9}}, {{2, 2}, {4, 2}, {4, 4}}},
		{{{1, 1}, {9, 1}, {9, 9}}, {{20, 20}, {30, 20}, {30, 30}}},
	}
	got := trimToBox(mp, box)
	want := geom.MultiPolygon{{{{1, 1}, {9, 1}, {9, 9}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestTrimKeepsTheBox checks on random rings and boxes what makevalid relies
// on: the trimmed ring has exactly the edges of the original that reach the
// box, and every point of the box is inside one exactly when it is inside the
// other.
func TestTrimKeepsTheBox(t *testing.T) {
	rounds := 3000
	if testing.Short() {
		rounds = 300
	}
	var trimmedPoints, points int
	for seed := 0; seed < rounds; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		// a walk with steps that are short next to the box, so that runs
		// outside it are long
		n := 3 + r.Intn(200)
		ring := make([][2]float64, 0, n)
		p := [2]float64{float64(r.Intn(64)), float64(r.Intn(64))}
		for i := 0; i < n; i++ {
			p[0] += float64(r.Intn(9) - 4)
			p[1] += float64(r.Intn(9) - 4)
			if r.Intn(40) == 0 {
				p = [2]float64{float64(r.Intn(64)), float64(r.Intn(64))}
			}
			ring = append(ring, p)
		}
		x, y := float64(r.Intn(56)), float64(r.Intn(56))
		box := geom.NewExtent([2]float64{x, y}, [2]float64{x + 1 + float64(r.Intn(12)), y + 1 + float64(r.Intn(12))})

		got := trimToBox(geom.MultiPolygon{{ring}}, box)
		var trimmed [][2]float64
		if len(got) > 0 {
			trimmed = got[0][0]
		}
		points += len(ring)
		trimmedPoints += len(trimmed)

		if a, b := edgesInBox(ring, box), edgesInBox(trimmed, box); !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %v: edges in the box differ\nring %v\nbox %v\ntrimmed %v\n%v\n%v", seed, ring, box, trimmed, a, b)
		}
		// points off the grid the ring is on, so never on an edge's end;
		// a point on an edge is skipped
		for k := 0; k < 50; k++ {
			pt := [2]float64{
				box.MinX() + (box.MaxX()-box.MinX())*r.Float64(),
				box.MinY() + (box.MaxY()-box.MinY())*r.Float64(),
			}
			a, okA := evenOdd(ring, pt)
			b, okB := evenOdd(trimmed, pt)
			if !okA || !okB {
				continue
			}
			if a != b {
				t.Fatalf("seed %v: point %v is inside %v before and %v after\nring %v\nbox %v\ntrimmed %v", seed, pt, a, b, ring, box, trimmed)
			}
		}
	}
	if trimmedPoints*2 > points {
		t.Errorf("the test rings were hardly trimmed: %v of %v points left", trimmedPoints, points)
	}
}

// edgesInBox returns the edges of the ring that reach the box, sorted.
func edgesInBox(ring [][2]float64, box *geom.Extent) [][2][2]float64 {
	var edges [][2][2]float64
	for i := range ring {
		a, b := ring[i], ring[(i+1)%len(ring)]
		if a == b {
			continue
		}
		if _, _, ok := clipSegment(a, b, box); !ok {
			continue
		}
		// a segment that only passes a corner of the box's lines without
		// reaching the box clips to a point outside it
		ca, cb, _ := clipSegment(a, b, box)
		if !box.ContainsPoint(ca) && !box.ContainsPoint(cb) {
			continue
		}
		edges = append(edges, [2][2]float64{a, b})
	}
	sort.Slice(edges, func(i, j int) bool {
		a, b := edges[i], edges[j]
		for k := 0; k < 2; k++ {
			for l := 0; l < 2; l++ {
				if a[k][l] != b[k][l] {
					return a[k][l] < b[k][l]
				}
			}
		}
		return false
	})
	return edges
}

// evenOdd reports whether the point is inside the ring. ok is false if the
// point is level with a ring point or on an edge, where the answer depends on
// conventions.
func evenOdd(ring [][2]float64, pt [2]float64) (inside, ok bool) {
	for i := range ring {
		a, b := ring[i], ring[(i+1)%len(ring)]
		if a[1] == pt[1] || b[1] == pt[1] {
			return false, false
		}
		if (a[1] > pt[1]) == (b[1] > pt[1]) {
			continue
		}
		x := a[0] + (pt[1]-a[1])/(b[1]-a[1])*(b[0]-a[0])
		if x == pt[0] {
			return false, false
		}
		if x > pt[0] {
			inside = !inside
		}
	}
	return inside, true
}
