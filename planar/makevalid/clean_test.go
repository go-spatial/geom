package makevalid

import (
	"math"
	"math/rand"
	"reflect"
	"testing"

	"github.com/go-spatial/geom"
)

func TestCleanRing(t *testing.T) {
	tests := map[string]struct {
		ring [][2]float64
		want [][2]float64
	}{
		"nothing to do":            {[][2]float64{{0, 0}, {4, 0}, {4, 4}}, [][2]float64{{0, 0}, {4, 0}, {4, 4}}},
		"point on a straight side": {[][2]float64{{0, 0}, {2, 0}, {4, 0}, {4, 4}}, [][2]float64{{0, 0}, {4, 0}, {4, 4}}},
		"repeated point":           {[][2]float64{{0, 0}, {4, 0}, {4, 0}, {4, 4}}, [][2]float64{{0, 0}, {4, 0}, {4, 4}}},
		"repeated first point":     {[][2]float64{{0, 0}, {0, 0}, {4, 0}, {4, 4}}, [][2]float64{{0, 0}, {4, 0}, {4, 4}}},
		"closed ring":              {[][2]float64{{0, 0}, {4, 0}, {4, 4}, {0, 0}}, [][2]float64{{0, 0}, {4, 0}, {4, 4}}},
		"spike":                    {[][2]float64{{0, 0}, {4, 0}, {4, 4}, {4, 8}, {4, 4}, {0, 4}}, [][2]float64{{0, 0}, {4, 0}, {4, 4}, {0, 4}}},
		"spike past its base":      {[][2]float64{{0, 0}, {4, 0}, {4, 4}, {4, 8}, {4, 2}, {0, 4}}, [][2]float64{{0, 0}, {4, 0}, {4, 2}, {0, 4}}},
		"spike at the first point": {[][2]float64{{4, 8}, {4, 4}, {0, 4}, {0, 0}, {4, 0}, {4, 4}}, [][2]float64{{4, 4}, {0, 4}, {0, 0}, {4, 0}}},
		"straight at the start":    {[][2]float64{{2, 0}, {4, 0}, {4, 4}, {0, 0}}, [][2]float64{{4, 0}, {4, 4}, {0, 0}}},
		"all on one line":          {[][2]float64{{0, 0}, {2, 0}, {4, 0}, {1, 0}}, nil},
		"out and back":             {[][2]float64{{0, 0}, {4, 4}, {0, 0}, {4, 4}}, nil},
		"two points":               {[][2]float64{{0, 0}, {4, 4}}, nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := cleanRing(tc.ring); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCleanRingsDropsAndShares(t *testing.T) {
	keep := [][2]float64{{0, 0}, {9, 0}, {9, 9}}
	mp := geom.MultiPolygon{
		{keep, {{1, 1}, {2, 1}, {3, 1}}},                           // hole on a line: dropped
		{{{20, 0}, {22, 0}, {24, 0}}, {{21, 0}, {22, 0}, {22, 1}}}, // outer ring on a line: polygon dropped
		{keep},
	}
	got := cleanRings(mp)
	want := geom.MultiPolygon{{keep}, {keep}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	same := geom.MultiPolygon{{keep}}
	if got := cleanRings(same); &got[0][0][0] != &same[0][0][0] {
		t.Errorf("a clean multipolygon was copied")
	}
}

// TestCleanRingKeepsTheInside checks on random rings on a coarse grid that a
// point is inside the cleaned ring exactly when it is inside the original
// one, and that nothing more can be cleaned.
func TestCleanRingKeepsTheInside(t *testing.T) {
	rounds := 20000
	if testing.Short() {
		rounds = 2000
	}
	var shorter int
	for seed := 0; seed < rounds; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		n := 3 + r.Intn(14)
		ring := make([][2]float64, n)
		for i := range ring {
			ring[i] = [2]float64{float64(r.Intn(6)), float64(r.Intn(6))}
			if i > 0 && r.Intn(6) == 0 {
				ring[i] = ring[i-1]
			}
		}
		cleaned := cleanRing(ring)
		if len(cleaned) < len(ring) {
			shorter++
		}
		if len(cleaned) > 0 {
			if again := cleanRing(cleaned); len(again) != len(cleaned) {
				t.Fatalf("seed %v: %v cleaned to %v can be cleaned again to %v", seed, ring, cleaned, again)
			}
		}
		// points off the grid, so never on an edge's end
		for k := 0; k < 40; k++ {
			pt := [2]float64{r.Float64() * 5, math.Floor(r.Float64()*5) + 0.25 + r.Float64()/2}
			a, okA := evenOdd(ring, pt)
			b, okB := true, true
			if len(cleaned) == 0 {
				b = false
			} else {
				b, okB = evenOdd(cleaned, pt)
			}
			if !okA || !okB {
				continue
			}
			if a != b {
				t.Fatalf("seed %v: point %v is inside %v before and %v after\nring %v\ncleaned %v", seed, pt, a, b, ring, cleaned)
			}
		}
	}
	if shorter < rounds/2 {
		t.Errorf("only %v of %v rings had anything to clean", shorter, rounds)
	}
}
