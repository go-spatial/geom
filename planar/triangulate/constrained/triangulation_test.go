package constrained

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"testing"
)

// check verifies the structure of a triangulation: neighbour links agree,
// every triangle is counter clockwise, the triangles tile the frame, and
// every edge that is not a constraint is locally Delaunay.
func check(tr *Triangulation) error {
	if len(tr.tris) == 0 {
		return nil
	}
	area := 0.0
	for ti := range tr.tris {
		t := &tr.tris[ti]
		a, b, c := tr.pts[t.v[0]], tr.pts[t.v[1]], tr.pts[t.v[2]]
		if Orient(a, b, c) <= 0 {
			return fmt.Errorf("triangle %v is not counter clockwise: %v %v %v", ti, a, b, c)
		}
		area += ((b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])) / 2
		for i := 0; i < 3; i++ {
			u := t.n[i]
			if u == none {
				if t.v[(i+1)%3] >= frameVertex || t.v[(i+2)%3] >= frameVertex {
					return fmt.Errorf("triangle %v edge %v has no neighbour and is not a frame edge", ti, i)
				}
				continue
			}
			ou := &tr.tris[u]
			ui := -1
			for k := 0; k < 3; k++ {
				if ou.n[k] == int32(ti) {
					ui = k
				}
			}
			if ui < 0 {
				return fmt.Errorf("triangle %v edge %v: neighbour %v does not point back", ti, i, u)
			}
			if ou.v[(ui+1)%3] != t.v[(i+2)%3] || ou.v[(ui+2)%3] != t.v[(i+1)%3] {
				return fmt.Errorf("triangle %v edge %v: neighbour %v shares a different edge", ti, i, u)
			}
			if ou.c[ui] != t.c[i] {
				return fmt.Errorf("triangle %v edge %v: constraint flag differs across the edge", ti, i)
			}
			if !t.c[i] && InCircle(a, b, c, tr.pts[ou.v[ui]]) > 0 {
				return fmt.Errorf("triangle %v edge %v is not Delaunay", ti, i)
			}
		}
	}
	f0, f2 := tr.pts[0], tr.pts[2]
	want := (f2[0] - f0[0]) * (f2[1] - f0[1])
	if math.Abs(area-want) > 1e-9*want {
		return fmt.Errorf("triangles cover %v of a frame of %v", area, want)
	}
	for v := range tr.pts {
		t := &tr.tris[tr.vtri[v]]
		if t.v[0] != int32(v) && t.v[1] != int32(v) && t.v[2] != int32(v) {
			return fmt.Errorf("vertex %v points at a triangle that does not use it", v)
		}
	}
	return nil
}

// checkConstraint verifies that the segment is present as a chain of
// constrained edges through every vertex that lies exactly on it.
func checkConstraint(tr *Triangulation, c [2][2]float64) error {
	a, b := norm(c[0]), norm(c[1])
	if a == b {
		return nil
	}
	var on []int32
	for v := frameVertex; v < len(tr.pts); v++ {
		p := tr.pts[v]
		if Orient(a, b, p) != 0 {
			continue
		}
		if p[0] < math.Min(a[0], b[0]) || p[0] > math.Max(a[0], b[0]) || p[1] < math.Min(a[1], b[1]) || p[1] > math.Max(a[1], b[1]) {
			continue
		}
		on = append(on, int32(v))
	}
	key := func(v int32) float64 {
		p := tr.pts[v]
		return (p[0]-a[0])*(b[0]-a[0]) + (p[1]-a[1])*(b[1]-a[1])
	}
	sort.Slice(on, func(i, j int) bool { return key(on[i]) < key(on[j]) })
	for i := 1; i < len(on); i++ {
		t, k, ok := tr.findEdge(on[i-1], on[i])
		if !ok {
			return fmt.Errorf("constraint %v: no edge %v to %v", c, tr.pts[on[i-1]], tr.pts[on[i]])
		}
		if !tr.tris[t].c[(k+2)%3] {
			return fmt.Errorf("constraint %v: edge %v to %v is not marked", c, tr.pts[on[i-1]], tr.pts[on[i]])
		}
	}
	return nil
}

func TestNew(t *testing.T) {
	type tcase struct {
		points      [][2]float64
		constraints [][2][2]float64
		// crossing is set when constraints cross away from vertices; the
		// crossing point is rounded, so the pieces are not exactly on the input
		crossing bool
	}
	tests := map[string]tcase{
		"empty":      {},
		"one point":  {points: [][2]float64{{1, 1}}},
		"same point": {points: [][2]float64{{1, 1}, {1, 1}, {1, 1}}},
		"negative zero": {
			points:      [][2]float64{{0, 0}, {math.Copysign(0, -1), 0}, {1, 1}},
			constraints: [][2][2]float64{{{math.Copysign(0, -1), math.Copysign(0, -1)}, {1, 1}}},
		},
		"collinear points": {points: [][2]float64{{0, 0}, {1, 0}, {2, 0}, {3, 0}, {4, 0}}},
		"collinear constraint": {
			points:      [][2]float64{{0, 0}, {1, 0}, {2, 0}, {3, 0}, {4, 0}, {2, 1}, {2, -1}},
			constraints: [][2][2]float64{{{0, 0}, {4, 0}}},
		},
		"zero length constraint": {constraints: [][2][2]float64{{{1, 1}, {1, 1}}, {{0, 0}, {2, 2}}}},
		"square with diagonal against delaunay": {
			points:      [][2]float64{{0, 0}, {10, 0}, {10, 1}, {0, 1}, {5, -3}, {5, 4}},
			constraints: [][2][2]float64{{{0, 0}, {10, 1}}, {{0, 0}, {10, 0}}, {{10, 0}, {10, 1}}, {{10, 1}, {0, 1}}, {{0, 1}, {0, 0}}},
		},
		"grid cut by a long constraint": func() tcase {
			var tc tcase
			for x := 0; x < 12; x++ {
				for y := 0; y < 12; y++ {
					tc.points = append(tc.points, [2]float64{float64(x), float64(y)})
				}
			}
			tc.constraints = [][2][2]float64{{{0, 0}, {11, 7}}, {{0, 11}, {11, 0}}, {{3, 0}, {3, 11}}, {{0, 5}, {11, 5}}}
			tc.crossing = true
			return tc
		}(),
		"overlapping constraints": {
			constraints: [][2][2]float64{{{0, 0}, {10, 0}}, {{2, 0}, {6, 0}}, {{4, 0}, {12, 0}}, {{6, 0}, {2, 0}}},
		},
		"crossing constraints": {
			constraints: [][2][2]float64{{{0, 0}, {10, 10}}, {{0, 10}, {10, 0}}, {{0, 3}, {10, 4}}, {{1, 0}, {2, 10}}},
			crossing:    true,
		},
		"crossing at a point that does not round": {
			constraints: [][2][2]float64{{{0, 0}, {3, 1}}, {{0, 1}, {7, -2}}, {{1, -5}, {1.1, 9}}},
			crossing:    true,
		},
		"large coordinates": {
			points: [][2]float64{{-11690456.464061163, 4827002.654796481}, {-11690455.862935912, 4827009.67515972},
				{-11690454.126351856, 4827010.529183627}, {-11690451.142989501, 4827009.906759417}},
			constraints: [][2][2]float64{{{-11690456.464061163, 4827002.654796481}, {-11690454.126351856, 4827010.529183627}}},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tr, err := New(context.Background(), tc.points, tc.constraints)
			if err != nil {
				t.Fatal(err)
			}
			if err := check(tr); err != nil {
				t.Fatal(err)
			}
			if tc.crossing {
				return
			}
			for _, c := range tc.constraints {
				if err := checkConstraint(tr, c); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

func TestNotFinite(t *testing.T) {
	if _, err := New(context.Background(), [][2]float64{{0, math.NaN()}}, nil); err != ErrNotFinite {
		t.Errorf("error, expected %v got %v", ErrNotFinite, err)
	}
	if _, err := New(context.Background(), nil, [][2][2]float64{{{0, 0}, {math.Inf(1), 0}}}); err != ErrNotFinite {
		t.Errorf("error, expected %v got %v", ErrNotFinite, err)
	}
}

// TestRandom triangulates random input of the kinds that break tolerance
// based code: points on a small integer grid (many collinear and cocircular),
// points a few ulps apart, and constraints that touch, overlap and cross.
func TestRandom(t *testing.T) {
	rounds := 300
	if testing.Short() {
		rounds = 40
	}
	type gen func(r *rand.Rand) [2]float64
	gens := map[string]gen{
		"grid":    func(r *rand.Rand) [2]float64 { return [2]float64{float64(r.Intn(12)), float64(r.Intn(12))} },
		"uniform": func(r *rand.Rand) [2]float64 { return [2]float64{r.Float64() * 100, r.Float64() * 100} },
		"mercator": func(r *rand.Rand) [2]float64 {
			return [2]float64{-11690456 + r.Float64()*50, 4827002 + r.Float64()*50}
		},
		"ulps": func(r *rand.Rand) [2]float64 {
			x, y := 1e7, 4e6
			for i := r.Intn(6); i > 0; i-- {
				x = math.Nextafter(x, 2e7)
			}
			for i := r.Intn(6); i > 0; i-- {
				y = math.Nextafter(y, 2e7)
			}
			return [2]float64{x, y}
		},
		"line": func(r *rand.Rand) [2]float64 { v := float64(r.Intn(40)); return [2]float64{v, 2 * v} },
	}
	for name, g := range gens {
		for _, crossing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%v crossing=%v", name, crossing), func(t *testing.T) {
				for seed := 0; seed < rounds; seed++ {
					r := rand.New(rand.NewSource(int64(seed)))
					var pts [][2]float64
					for n := 3 + r.Intn(60); n > 0; n-- {
						pts = append(pts, g(r))
					}
					var cons [][2][2]float64
					for n := r.Intn(25); n > 0; n-- {
						c := [2][2]float64{pts[r.Intn(len(pts))], pts[r.Intn(len(pts))]}
						if !crossing && crossesAny(c, cons) {
							continue
						}
						cons = append(cons, c)
					}
					tr, err := New(context.Background(), pts, cons)
					if err != nil {
						t.Fatalf("seed %v: %v\npoints %v\nconstraints %v", seed, err, pts, cons)
					}
					if err := check(tr); err != nil {
						t.Fatalf("seed %v: %v\npoints %v\nconstraints %v", seed, err, pts, cons)
					}
					if crossing {
						continue
					}
					for _, c := range cons {
						if err := checkConstraint(tr, c); err != nil {
							t.Fatalf("seed %v: %v\npoints %v\nconstraints %v", seed, err, pts, cons)
						}
					}
				}
			})
		}
	}
}

// crossesAny reports whether c properly crosses one of the segments, or
// overlaps one along a line. Touching at a point is not a crossing.
func crossesAny(c [2][2]float64, segs [][2][2]float64) bool {
	for _, s := range segs {
		d1, d2 := Orient(c[0], c[1], s[0]), Orient(c[0], c[1], s[1])
		d3, d4 := Orient(s[0], s[1], c[0]), Orient(s[0], s[1], c[1])
		if d1*d2 < 0 && d3*d4 < 0 {
			return true
		}
	}
	return false
}

func BenchmarkNew(b *testing.B) {
	r := rand.New(rand.NewSource(1))
	// a ring of 5000 points with every edge a constraint
	var pts [][2]float64
	var cons [][2][2]float64
	for i := 0; i < 5000; i++ {
		a := 2 * math.Pi * float64(i) / 5000
		rad := 1000 + 200*r.Float64()
		pts = append(pts, [2]float64{rad * math.Cos(a), rad * math.Sin(a)})
	}
	for i := range pts {
		cons = append(cons, [2][2]float64{pts[i], pts[(i+1)%len(pts)]})
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := New(context.Background(), nil, cons); err != nil {
			b.Fatal(err)
		}
	}
}
