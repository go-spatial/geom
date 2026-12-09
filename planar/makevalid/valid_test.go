package makevalid

import (
	"context"
	"math"
	"math/rand"
	"testing"

	"github.com/go-spatial/geom"
)

func TestPlainlyValid(t *testing.T) {
	sq := func(x, y, s float64) [][2]float64 {
		return [][2]float64{{x, y}, {x + s, y}, {x + s, y + s}, {x, y + s}}
	}
	tests := map[string]struct {
		mp   geom.MultiPolygon
		want bool
	}{
		"triangle":                 {geom.MultiPolygon{{{{0, 0}, {4, 0}, {0, 4}}}}, true},
		"square":                   {geom.MultiPolygon{{sq(0, 0, 4)}}, true},
		"square clockwise":         {geom.MultiPolygon{{{{0, 0}, {0, 4}, {4, 4}, {4, 0}}}}, true},
		"point on a straight side": {geom.MultiPolygon{{{{0, 0}, {2, 0}, {4, 0}, {4, 4}, {0, 4}}}}, true},
		"hole":                     {geom.MultiPolygon{{sq(0, 0, 10), sq(2, 2, 3)}}, true},
		"two holes":                {geom.MultiPolygon{{sq(0, 0, 10), sq(1, 1, 2), sq(5, 5, 2)}}, true},
		"island in a hole":         {geom.MultiPolygon{{sq(0, 0, 10), sq(2, 2, 6)}, {sq(4, 4, 2)}}, true},
		"two apart":                {geom.MultiPolygon{{sq(0, 0, 2)}, {sq(5, 5, 2)}}, true},

		"two points":                  {geom.MultiPolygon{{{{0, 0}, {4, 0}}}}, false},
		"flat triangle":               {geom.MultiPolygon{{{{0, 0}, {2, 0}, {4, 0}}}}, false},
		"repeated point":              {geom.MultiPolygon{{{{0, 0}, {4, 0}, {4, 0}, {0, 4}}}}, false},
		"bow tie":                     {geom.MultiPolygon{{{{0, 0}, {4, 4}, {4, 0}, {0, 4}}}}, false},
		"spike":                       {geom.MultiPolygon{{{{0, 0}, {4, 0}, {4, 4}, {4, 8}, {4, 4}, {0, 4}}}}, false},
		"spike at the first point":    {geom.MultiPolygon{{{{4, 8}, {4, 4}, {0, 4}, {0, 0}, {4, 0}, {4, 4}}}}, false},
		"ring touches itself":         {geom.MultiPolygon{{{{0, 0}, {4, 0}, {2, 2}, {4, 4}, {0, 4}, {2, 2}}}}, false},
		"point on another edge":       {geom.MultiPolygon{{{{0, 0}, {4, 0}, {4, 4}, {2, 0}, {0, 4}}}}, false},
		"hole outside":                {geom.MultiPolygon{{sq(0, 0, 4), sq(6, 6, 2)}}, false},
		"hole touches the outer ring": {geom.MultiPolygon{{sq(0, 0, 10), sq(0, 2, 3)}}, false},
		"hole crosses the outer ring": {geom.MultiPolygon{{sq(0, 0, 10), sq(8, 8, 4)}}, false},
		"hole in a hole":              {geom.MultiPolygon{{sq(0, 0, 10), sq(1, 1, 8), sq(3, 3, 2)}}, false},
		"holes share an edge":         {geom.MultiPolygon{{sq(0, 0, 10), sq(1, 1, 2), sq(3, 1, 2)}}, false},
		"polygons overlap":            {geom.MultiPolygon{{sq(0, 0, 4)}, {sq(2, 2, 4)}}, false},
		"polygon in a polygon":        {geom.MultiPolygon{{sq(0, 0, 10)}, {sq(2, 2, 2)}}, false},
		"polygons touch at a corner":  {geom.MultiPolygon{{sq(0, 0, 2)}, {sq(2, 2, 2)}}, false},
		"polygons share an edge":      {geom.MultiPolygon{{sq(0, 0, 2)}, {sq(2, 0, 2)}}, false},
		"no rings":                    {geom.MultiPolygon{{}}, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := plainlyValid(tc.mp); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestShortCutsAgree runs random multipolygons, most of them valid, with and
// without the short cuts and compares the results: the same area, the same
// number of polygons and rings, and rings turning the same way.
func TestShortCutsAgree(t *testing.T) {
	rounds := 4000
	if testing.Short() {
		rounds = 400
	}
	defer func() { alwaysTriangulate = false }()
	var taken int
	for seed := 0; seed < rounds; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		mp := randomShapes(r)
		ext, _ := geom.NewExtentFromGeometry(mp)
		boxes := []*geom.Extent{nil, ext.ExpandBy(2), geom.NewExtent([2]float64{8, 8}, [2]float64{40, 40})}
		for _, order := range []bool{false, true} {
			mv := &Makevalid{}
			mv.Order.YPositiveDown = order
			for bi, box := range boxes {
				alwaysTriangulate = false
				quick, _, err := mv.Makevalid(context.Background(), mp, box)
				if err != nil {
					t.Fatalf("seed %v: %v", seed, err)
				}
				if bi == 0 && plainlyValid(mp) {
					taken++
				}
				alwaysTriangulate = true
				slow, _, err := mv.Makevalid(context.Background(), mp, box)
				if err != nil {
					t.Fatalf("seed %v: %v", seed, err)
				}
				q, s := summary(quick), summary(slow)
				if !q.same(s) {
					t.Fatalf("seed %v box %v y down %v:\n%v\nshort cut %+v\n%v\ntriangulated %+v\n%v", seed, box, order, mp, q, quick, s, slow)
				}
			}
		}
	}
	if taken < rounds/3 {
		t.Errorf("only %v of %v shapes took the short cut", taken, rounds)
	}
}

type shapeSummary struct {
	polygons, rings int
	area            float64
	outer, holes    int // sum of the signs of the ring areas
}

func summary(g geom.Geometry) (s shapeSummary) {
	mp, _ := g.(*geom.MultiPolygon)
	if mp == nil {
		return s
	}
	for _, ply := range *mp {
		if len(ply) > 0 {
			// the triangulation of a ring that runs along one line twice
			// can leave a polygon without area there: not counted
			var a float64
			for k := range ply[0] {
				p, q := ply[0][k], ply[0][(k+1)%len(ply[0])]
				a += p[0]*q[1] - q[0]*p[1]
			}
			if math.Abs(a) < 1e-9 {
				continue
			}
		}
		s.polygons++
		for j, ring := range ply {
			s.rings++
			var a float64
			for k := range ring {
				p, q := ring[k], ring[(k+1)%len(ring)]
				a += p[0]*q[1] - q[0]*p[1]
			}
			sign := 1
			if a < 0 {
				sign = -1
			}
			if j == 0 {
				s.area += math.Abs(a) / 2
				s.outer += sign
			} else {
				s.area -= math.Abs(a) / 2
				s.holes += sign
			}
		}
	}
	return s
}

// randomShapes makes a few polygons on a whole number grid: convex rings with
// a hole now and then, sometimes placed so that they meet, and sometimes with
// a point moved so that the ring crosses itself.
func randomShapes(r *rand.Rand) geom.MultiPolygon {
	ring := func(cx, cy, rad float64, n int) [][2]float64 {
		pts := make([][2]float64, 0, n)
		for i := 0; i < n; i++ {
			a := 2 * math.Pi * float64(i) / float64(n)
			p := [2]float64{math.Round(cx + rad*math.Cos(a)), math.Round(cy + rad*math.Sin(a))}
			if len(pts) > 0 && (p == pts[len(pts)-1] || p == pts[0]) {
				continue
			}
			pts = append(pts, p)
		}
		if r.Intn(2) == 0 {
			for a, b := 0, len(pts)-1; a < b; a, b = a+1, b-1 {
				pts[a], pts[b] = pts[b], pts[a]
			}
		}
		return pts
	}
	var mp geom.MultiPolygon
	x := 6.0
	for np := 1 + r.Intn(3); np > 0; np-- {
		rad := float64(3 + r.Intn(10))
		cx, cy := x+rad, 6+rad+float64(r.Intn(12))
		p := geom.Polygon{ring(cx, cy, rad, 3+r.Intn(9))}
		if rad > 5 && r.Intn(2) == 0 {
			p = append(p, ring(cx, cy, rad/3, 3+r.Intn(4)))
		}
		if len(p[0]) < 3 || (len(p) > 1 && len(p[1]) < 3) {
			continue
		}
		mp = append(mp, p)
		// the next one apart, or (one in five) over this one
		if r.Intn(5) == 0 {
			x += rad
		} else {
			x += 2*rad + 2 + float64(r.Intn(4))
		}
	}
	if len(mp) > 0 && r.Intn(6) == 0 {
		ring := mp[0][0]
		ring[r.Intn(len(ring))] = [2]float64{float64(r.Intn(40)), float64(r.Intn(40))}
	}
	return mp
}

// same compares two summaries, the areas to within rounding: the polygons
// come in a different order, so the sums differ in the last bits.
func (s shapeSummary) same(o shapeSummary) bool {
	if math.Abs(s.area-o.area) > 1e-9*math.Max(1, math.Abs(s.area)) {
		return false
	}
	s.area, o.area = 0, 0
	return s == o
}
