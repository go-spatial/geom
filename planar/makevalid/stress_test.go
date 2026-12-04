package makevalid

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-spatial/geom"
	"github.com/go-spatial/geom/encoding/mvt"
	"github.com/go-spatial/geom/encoding/wkt"
	"github.com/go-spatial/geom/planar/triangulate/constrained"
	"github.com/go-spatial/geom/slippy"
)

// TestStress runs makevalid over real polygons, tile by tile, the way a tile
// server does, and checks every result against an independent clip.
//
//	MAKEVALID_STRESS_WKT   comma separated files, one EPSG:3857 WKT polygon or multipolygon per line
//	MAKEVALID_STRESS_ZOOMS comma separated zooms (default 8,10,12,14)
//	MAKEVALID_STRESS_MAX   geometries per file (default all)
//
// Each tile is run twice: in web mercator coordinates, and in tile pixel
// coordinates after mvt.PrepareGeo (what tegola encodes).
func TestStress(t *testing.T) {
	files := os.Getenv("MAKEVALID_STRESS_WKT")
	if files == "" {
		t.Skip("MAKEVALID_STRESS_WKT not set")
	}
	zooms := []slippy.Zoom{8, 10, 12, 14}
	if zs := os.Getenv("MAKEVALID_STRESS_ZOOMS"); zs != "" {
		zooms = zooms[:0]
		for _, s := range strings.Split(zs, ",") {
			z, err := strconv.Atoi(s)
			if err != nil {
				t.Fatal(err)
			}
			zooms = append(zooms, slippy.Zoom(z))
		}
	}
	max := 0
	if ms := os.Getenv("MAKEVALID_STRESS_MAX"); ms != "" {
		max, _ = strconv.Atoi(ms)
	}
	grid := slippy.NewGrid(3857, 0)
	st := &stressStats{fails: map[string]int{}}

	for _, file := range strings.Split(files, ",") {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<28)
		n := 0
		for sc.Scan() {
			if max > 0 && n >= max {
				break
			}
			n++
			g, err := wkt.NewDecoder(strings.NewReader(sc.Text())).Decode()
			if err != nil {
				t.Fatalf("%v line %v: %v", file, n, err)
			}
			var mp geom.MultiPolygon
			switch g := g.(type) {
			case geom.Polygon:
				mp = geom.MultiPolygon{g}
			case geom.MultiPolygon:
				mp = g
			default:
				continue
			}
			ext, err := geom.NewExtentFromGeometry(mp)
			if err != nil {
				continue
			}
			for _, z := range zooms {
				tiles, err := slippy.FromBounds(grid, ext, z)
				if err != nil {
					t.Fatal(err)
				}
				if len(tiles) > 64 {
					tiles = tiles[:64]
				}
				for _, tile := range tiles {
					text, err := slippy.Extent(grid, tile)
					if err != nil {
						t.Fatal(err)
					}
					name := fmt.Sprintf("%v:%v z%v/%v/%v", file[strings.LastIndex(file, "/")+1:], n, tile.Z, tile.X, tile.Y)

					// web mercator, clip box is the tile with a 64/4096 buffer
					buf := (text.MaxX() - text.MinX()) * 64 / 4096
					st.run(t, name+" merc", mp, text.ExpandBy(buf))

					// tile pixels, as tegola does it
					pg := mvt.PrepareGeo(mp, text, float64(mvt.DefaultExtent))
					pmp, ok := pg.(geom.MultiPolygon)
					if !ok {
						continue
					}
					st.run(t, name+" px", pmp, geom.NewExtent([2]float64{-64, -64}, [2]float64{4096 + 64, 4096 + 64}))
				}
			}
		}
		f.Close()
	}
	keys := make([]string, 0, len(st.fails))
	for k := range st.fails {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	t.Logf("runs %v, ok %v, slowest %v (%v)", st.runs, st.ok, st.slowest, st.slowestName)
	for _, k := range keys {
		t.Logf("  %-22v %v", k, st.fails[k])
	}
}

type stressStats struct {
	runs, ok    int
	fails       map[string]int
	slowest     time.Duration
	slowestName string
}

func (st *stressStats) fail(t *testing.T, kind, name, format string, args ...interface{}) {
	st.fails[kind]++
	if st.fails[kind] <= 5 {
		t.Errorf("%v: %v: %v", kind, name, fmt.Sprintf(format, args...))
	}
}

func (st *stressStats) run(t *testing.T, name string, mp geom.MultiPolygon, clip *geom.Extent) {
	st.runs++
	want, exact := evenOddArea(mp, clip)
	if !exact {
		want = clippedArea(mp, clip)
	}

	type result struct {
		g   geom.Geometry
		err error
		pnc interface{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch := make(chan result, 1)
	start := time.Now()
	go func() {
		var r result
		defer func() {
			if p := recover(); p != nil {
				r.pnc = p
			}
			ch <- r
		}()
		mv := &Makevalid{}
		in := mp
		r.g, _, r.err = mv.Makevalid(ctx, in, clip)
	}()
	var r result
	select {
	case r = <-ch:
	case <-time.After(30 * time.Second):
		st.fail(t, "hang", name, "no return 10s after the context deadline")
		return
	}
	if d := time.Since(start); d > st.slowest {
		st.slowest, st.slowestName = d, name
	}
	if r.pnc != nil {
		st.fail(t, "panic", name, "%v", r.pnc)
		return
	}
	if r.err != nil {
		st.fail(t, "error", name, "%v", r.err)
		return
	}
	var got geom.MultiPolygon
	switch g := r.g.(type) {
	case nil:
	case *geom.MultiPolygon:
		if g != nil {
			got = *g
		}
	case geom.MultiPolygon:
		got = g
	default:
		st.fail(t, "type", name, "%T", r.g)
		return
	}
	ga := 0.0
	for _, p := range got {
		for i, ring := range p {
			a := math.Abs(ringArea(ring))
			if i == 0 {
				ga += a
			} else {
				ga -= a
			}
		}
	}
	// tolerance: a part in 1e6 of the clip box, or of the expected area
	tol := 1e-6 * math.Max(want, (clip.MaxX()-clip.MinX())*(clip.MaxY()-clip.MinY())*1e-3)
	if math.Abs(ga-want) > tol {
		st.fail(t, "area", name, "want %g got %g (%+.3g%%)", want, ga, 100*(ga-want)/math.Max(want, 1e-300))
		return
	}
	if msg := invalidRings(got); msg != "" {
		st.fail(t, "invalid", name, "%v", msg)
		return
	}
	st.ok++
}

// ringArea is the signed area of the ring. Coordinates are taken relative to
// the first point: with web mercator values the products otherwise lose
// several digits.
func ringArea(r [][2]float64) float64 {
	if len(r) == 0 {
		return 0
	}
	o := r[0]
	a := 0.0
	for i := range r {
		j := (i + 1) % len(r)
		a += (r[i][0]-o[0])*(r[j][1]-o[1]) - (r[j][0]-o[0])*(r[i][1]-o[1])
	}
	return a / 2
}

// clippedArea is the independent reference: each ring is clipped to the box
// with Sutherland-Hodgman and its area taken; holes subtract. Correct for
// input whose rings do not cross themselves or each other.
func clippedArea(mp geom.MultiPolygon, clip *geom.Extent) float64 {
	total := 0.0
	for _, p := range mp {
		for i, ring := range p {
			a := math.Abs(ringArea(clipRing(ring, clip)))
			if i == 0 {
				total += a
			} else {
				total -= a
			}
		}
	}
	return total
}

func clipRing(ring [][2]float64, c *geom.Extent) [][2]float64 {
	type side struct {
		axis int
		v    float64
		keep func(a, v float64) bool
	}
	ge := func(a, v float64) bool { return a >= v }
	le := func(a, v float64) bool { return a <= v }
	sides := []side{{0, c.MinX(), ge}, {0, c.MaxX(), le}, {1, c.MinY(), ge}, {1, c.MaxY(), le}}
	out := ring
	for _, s := range sides {
		in := out
		out = nil
		for i := range in {
			a, b := in[i], in[(i+1)%len(in)]
			ain, bin := s.keep(a[s.axis], s.v), s.keep(b[s.axis], s.v)
			if ain {
				out = append(out, a)
			}
			if ain != bin {
				t := (s.v - a[s.axis]) / (b[s.axis] - a[s.axis])
				p := [2]float64{a[0] + t*(b[0]-a[0]), a[1] + t*(b[1]-a[1])}
				p[s.axis] = s.v
				out = append(out, p)
			}
		}
	}
	return out
}

// invalidRings reports a ring that is too short, has a repeated consecutive
// point, or has two edges that properly cross.
func invalidRings(mp geom.MultiPolygon) string {
	type seg struct{ a, b [2]float64 }
	var segs []seg
	for pi, p := range mp {
		for ri, ring := range p {
			if len(ring) < 3 {
				return fmt.Sprintf("polygon %v ring %v has %v points", pi, ri, len(ring))
			}
			for i := range ring {
				j := (i + 1) % len(ring)
				if ring[i] == ring[j] {
					return fmt.Sprintf("polygon %v ring %v repeats point %v", pi, ri, ring[i])
				}
				segs = append(segs, seg{ring[i], ring[j]})
			}
		}
	}
	if len(segs) > 4000 {
		return ""
	}
	orient := func(a, b, c [2]float64) int { return constrained.Orient(a, b, c) }
	for i := range segs {
		for j := i + 1; j < len(segs); j++ {
			s, u := segs[i], segs[j]
			d1, d2 := orient(s.a, s.b, u.a), orient(s.a, s.b, u.b)
			d3, d4 := orient(u.a, u.b, s.a), orient(u.a, u.b, s.b)
			if ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0)) {
				return fmt.Sprintf("edges cross: %v-%v and %v-%v", s.a, s.b, u.a, u.b)
			}
		}
	}
	return ""
}

// evenOddArea is the reference area of a multipolygon in a box when rings
// cross themselves or each other. A point is inside if it is inside one of
// the polygons: inside the outer ring and in none of the holes, each by the
// even-odd rule. The plane is cut into horizontal strips at every vertex and
// every crossing of two edges; inside a strip no edges cross, so the covered
// width is linear in y and the area of the strip is its width at mid height
// times its height. ok is false if there are too many edges to do this.
func evenOddArea(mp geom.MultiPolygon, clip *geom.Extent) (area float64, ok bool) {
	type edge struct {
		a, b       [2]float64
		poly, ring int
	}
	var edges []edge
	var ys []float64
	for pi, p := range mp {
		for ri, ring := range p {
			cr := clipRing(ring, clip)
			for i := range cr {
				a, b := cr[i], cr[(i+1)%len(cr)]
				ys = append(ys, a[1])
				if a[1] != b[1] {
					edges = append(edges, edge{a, b, pi, ri})
				}
			}
		}
	}
	if len(edges) > 3000 {
		return 0, false
	}
	for i := range edges {
		for j := i + 1; j < len(edges); j++ {
			e, f := edges[i], edges[j]
			d := (e.b[0]-e.a[0])*(f.b[1]-f.a[1]) - (e.b[1]-e.a[1])*(f.b[0]-f.a[0])
			if d == 0 {
				continue
			}
			t := ((f.a[0]-e.a[0])*(f.b[1]-f.a[1]) - (f.a[1]-e.a[1])*(f.b[0]-f.a[0])) / d
			u := ((f.a[0]-e.a[0])*(e.b[1]-e.a[1]) - (f.a[1]-e.a[1])*(e.b[0]-e.a[0])) / d
			if t > 0 && t < 1 && u > 0 && u < 1 {
				ys = append(ys, e.a[1]+t*(e.b[1]-e.a[1]))
			}
		}
	}
	sort.Float64s(ys)
	type event struct {
		x          float64
		poly, ring int
	}
	parity := make([][]bool, len(mp))
	for i := range mp {
		parity[i] = make([]bool, len(mp[i]))
	}
	in := func(pi int) bool {
		if len(parity[pi]) == 0 || !parity[pi][0] {
			return false
		}
		for _, h := range parity[pi][1:] {
			if h {
				return false
			}
		}
		return true
	}
	var events []event
	for s := 1; s < len(ys); s++ {
		y0, y1 := ys[s-1], ys[s]
		if y0 == y1 {
			continue
		}
		ym := (y0 + y1) / 2
		events = events[:0]
		for _, e := range edges {
			if (e.a[1] > ym) != (e.b[1] > ym) {
				x := e.a[0] + (ym-e.a[1])/(e.b[1]-e.a[1])*(e.b[0]-e.a[0])
				events = append(events, event{x, e.poly, e.ring})
			}
		}
		sort.Slice(events, func(i, j int) bool { return events[i].x < events[j].x })
		for i := range parity {
			for j := range parity[i] {
				parity[i][j] = false
			}
		}
		covered, width := 0, 0.0
		for i, ev := range events {
			if covered > 0 {
				width += ev.x - events[i-1].x
			}
			was := in(ev.poly)
			parity[ev.poly][ev.ring] = !parity[ev.poly][ev.ring]
			if now := in(ev.poly); now != was {
				if now {
					covered++
				} else {
					covered--
				}
			}
		}
		area += width * (y1 - y0)
	}
	return area, true
}
