package makevalid

import (
	"bufio"
	"context"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/go-spatial/geom"
	"github.com/go-spatial/geom/encoding/mvt"
	"github.com/go-spatial/geom/encoding/wkt"
	"github.com/go-spatial/geom/slippy"
)

func TestUnpinched(t *testing.T) {
	tests := map[string]struct {
		ring     [][2]float64
		ok       bool
		polygons int
		rings    int
		area     float64
	}{
		"simple ring":                    {[][2]float64{{0, 0}, {4, 0}, {4, 4}, {0, 4}}, false, 0, 0, 0},
		"two lobes":                      {[][2]float64{{0, 0}, {4, 0}, {4, 4}, {8, 4}, {8, 8}, {4, 8}, {4, 4}, {0, 4}}, true, 2, 2, 32},
		"three in a chain":               {[][2]float64{{0, 0}, {2, 0}, {2, 2}, {4, 2}, {4, 4}, {6, 4}, {6, 6}, {4, 6}, {4, 4}, {2, 4}, {2, 2}, {0, 2}}, true, 3, 3, 12},
		"lobe and a line":                {[][2]float64{{0, 0}, {4, 0}, {4, 4}, {6, 6}, {8, 8}, {6, 6}, {4, 4}, {0, 4}}, false, 0, 0, 0}, // cleaned to a simple ring before
		"bow tie through a shared point": {[][2]float64{{0, 0}, {2, 2}, {4, 0}, {4, 4}, {2, 2}, {0, 4}}, true, 2, 2, 8},
		"crossing at a shared point":     {[][2]float64{{0, 0}, {4, 0}, {2, 2}, {4, 4}, {6, 2}, {2, 2}, {0, 4}}, false, 0, 0, 0},
		"lobe inside, touching":          {[][2]float64{{0, 0}, {8, 0}, {8, 8}, {0, 8}, {0, 0}, {2, 1}, {3, 3}, {1, 2}}, false, 0, 0, 0},
		"same edge twice":                {[][2]float64{{0, 0}, {4, 0}, {4, 4}, {0, 0}, {4, 0}, {0, -4}}, false, 0, 0, 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := unpinched(tc.ring, 1)
			if ok != tc.ok {
				t.Fatalf("ok %v, want %v (%v)", ok, tc.ok, got)
			}
			if !ok {
				return
			}
			s := summary(&got)
			if s.polygons != tc.polygons || s.rings != tc.rings || s.area != tc.area || s.outer != tc.polygons {
				t.Errorf("got %+v %v", s, got)
			}
		})
	}
}

// TestPinchedAgree runs random rings on a small grid, where rings touch
// themselves all the time, with and without the short cuts.
func TestPinchedAgree(t *testing.T) {
	rounds := 60000
	if testing.Short() {
		rounds = 6000
	}
	defer func() { alwaysTriangulate = false }()
	var taken int
	for seed := 0; seed < rounds; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		// a walk on a small grid with short steps closes on itself often
		size := 4 + r.Intn(8)
		n := 4 + r.Intn(24)
		ring := make([][2]float64, 0, n)
		p := [2]int{r.Intn(size), r.Intn(size)}
		for i := 0; i < n; i++ {
			for k := 0; k < 2; k++ {
				p[k] += r.Intn(5) - 2
				if p[k] < 0 {
					p[k] = 0
				} else if p[k] >= size {
					p[k] = size - 1
				}
			}
			ring = append(ring, [2]float64{float64(p[0]), float64(p[1])})
		}
		mp := geom.MultiPolygon{{ring}}
		if c := cleanRings(mp); len(c) == 1 && !plainlyValid(c) {
			if _, ok := unpinched(c[0][0], 1); ok {
				taken++
			}
		}
		for _, order := range []bool{false, true} {
			mv := &Makevalid{}
			mv.Order.YPositiveDown = order
			alwaysTriangulate = false
			quick, _, err := mv.Makevalid(context.Background(), mp, nil)
			if err != nil {
				t.Fatalf("seed %v: %v", seed, err)
			}
			alwaysTriangulate = true
			slow, _, err := mv.Makevalid(context.Background(), mp, nil)
			if err != nil {
				t.Fatalf("seed %v: %v", seed, err)
			}
			if q, s := summary(quick), summary(slow); !agrees(q, s) {
				t.Fatalf("seed %v y down %v:\n%v\nshort cut %+v\n%v\ntriangulated %+v\n%v", seed, order, ring, q, quick, s, slow)
			}
		}
	}
	if taken < rounds/50 {
		t.Errorf("only %v of %v rings took the pinched short cut", taken, rounds)
	}
	t.Logf("%v of %v rings took the pinched short cut", taken, rounds)
}

// TestStressAgree runs real polygons tile by tile in tile coordinates, as
// TestStress does, with and without the short cuts, and compares the results.
// It uses the same files (MAKEVALID_STRESS_WKT).
func TestStressAgree(t *testing.T) {
	files := os.Getenv("MAKEVALID_STRESS_WKT")
	if files == "" {
		t.Skip("MAKEVALID_STRESS_WKT not set")
	}
	defer func() { alwaysTriangulate = false }()
	grid := slippy.NewGrid(3857, 0)
	clip := geom.NewExtent([2]float64{-64, -64}, [2]float64{4160, 4160})
	var runs, differ int
	for _, file := range strings.Split(files, ",") {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<28)
		line := 0
		for sc.Scan() {
			line++
			g, err := wkt.DecodeString(sc.Text())
			if err != nil {
				t.Fatal(err)
			}
			gext, err := geom.NewExtentFromGeometry(g)
			if err != nil {
				t.Fatal(err)
			}
			for _, z := range []slippy.Zoom{6, 8, 10, 12, 14} {
				tiles, err := slippy.FromBounds(grid, gext, z)
				if err != nil {
					t.Fatal(err)
				}
				for _, tile := range tiles {
					{
						ext, _ := slippy.Extent(grid, tile)
						x, y := tile.X, tile.Y
						pg := mvt.PrepareGeo(g, ext, 4096)
						if pg == nil {
							continue
						}
						mv := &Makevalid{}
						mv.Order.YPositiveDown = true
						alwaysTriangulate = false
						quick, _, err := mv.Makevalid(context.Background(), pg, clip)
						if err != nil {
							t.Fatal(err)
						}
						alwaysTriangulate = true
						slow, _, err := mv.Makevalid(context.Background(), pg, clip)
						if err != nil {
							t.Fatal(err)
						}
						runs++
						if q, s := summary(quick), summary(slow); !agrees(q, s) {
							differ++
							if differ <= 5 {
								t.Errorf("%v:%v z%v/%v/%v\n%v\nshort cut %+v\n%v\ntriangulated %+v\n%v", file, line, z, x, y, pg, q, quick, s, slow)
							}
						}
					}
				}
			}
		}
		f.Close()
	}
	t.Logf("runs %v, different %v", runs, differ)
	if differ > 0 {
		t.Errorf("%v of %v runs differ", differ, runs)
	}
}

// agrees compares the results of the two ways: the same area, and rings
// turning the same way. The number of polygons is not compared: where a ring
// runs along the same line twice the triangulation of the uncleaned ring
// leaves two polygons with that line between them, and the cleaned ring gives
// one.
func agrees(q, s shapeSummary) bool {
	abs := func(i int) int {
		if i < 0 {
			return -i
		}
		return i
	}
	if math.Abs(q.area-s.area) > 1e-9*math.Max(1, math.Abs(s.area)) {
		return false
	}
	for _, v := range []shapeSummary{q, s} {
		if abs(v.outer) != v.polygons || abs(v.holes) != v.rings-v.polygons {
			return false
		}
	}
	if q.polygons > 0 && s.polygons > 0 && (q.outer > 0) != (s.outer > 0) {
		return false
	}
	return true
}
