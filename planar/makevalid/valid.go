package makevalid

import (
	"github.com/go-spatial/geom"
	"github.com/go-spatial/geom/planar/triangulate/constrained"
)

// maxValidCheckPoints is the most points a multipolygon may have for
// plainlyValid to look at it. The check compares every pair of edges, so it
// only pays against a triangulation for small geometries; most of the
// features of a tile are small.
const maxValidCheckPoints = 160

// plainlyValid reports whether the multipolygon is valid in a strict sense
// that is cheap to decide exactly:
//
//   - every ring is a simple closed curve with an inside (no repeated point,
//     no edge touching or crossing another edge of the ring, no spike),
//   - no ring touches or crosses another ring, of the same or another polygon,
//   - every hole is inside the outer ring of its polygon and not inside
//     another hole of it,
//   - no polygon is inside another polygon, other than in one of its holes.
//
// A multipolygon like that is what makevalid would return for it, so the
// triangulation can be left out. Valid geometries whose rings touch at a
// point are not plainlyValid, nor is anything with more than
// maxValidCheckPoints points; they go the long way.
//
// All tests are exact.
func plainlyValid(mp geom.MultiPolygon) bool {
	n := 0
	for _, ply := range mp {
		if len(ply) == 0 {
			return false
		}
		for _, ring := range ply {
			if len(ring) < 3 {
				return false
			}
			n += len(ring)
		}
	}
	if n == 0 || n > maxValidCheckPoints {
		return false
	}

	// the edges of all rings, with their bounding boxes
	type edge struct {
		a, b                   [2]float64
		minx, miny, maxx, maxy float64
		ring                   int // index of the ring over all polygons
		i, n                   int // index in the ring, and the ring's length
	}
	var buf [maxValidCheckPoints]edge
	edges := buf[:0]
	ringNo := 0
	for _, ply := range mp {
		for _, ring := range ply {
			for i := range ring {
				a, b := ring[i], ring[(i+1)%len(ring)]
				if a == b {
					return false
				}
				e := edge{a: a, b: b, ring: ringNo, i: i, n: len(ring)}
				e.minx, e.maxx = a[0], b[0]
				if e.minx > e.maxx {
					e.minx, e.maxx = e.maxx, e.minx
				}
				e.miny, e.maxy = a[1], b[1]
				if e.miny > e.maxy {
					e.miny, e.maxy = e.maxy, e.miny
				}
				edges = append(edges, e)
			}
			ringNo++
		}
	}
	for i := range edges {
		e := &edges[i]
		for j := i + 1; j < len(edges); j++ {
			f := &edges[j]
			if e.maxx < f.minx || f.maxx < e.minx || e.maxy < f.miny || f.maxy < e.miny {
				continue
			}
			if e.ring == f.ring && (f.i == e.i+1 || (e.i == 0 && f.i == e.n-1)) {
				// neighbours share one end; they may not fold back on
				// each other
				var p, mid, q [2]float64
				if f.i == e.i+1 {
					p, mid, q = e.a, e.b, f.b // e then f
				} else {
					p, mid, q = f.a, f.b, e.b // f is the last edge, e the first
				}
				if e.n == 3 {
					// in a triangle every pair of edges are neighbours
					// at one end only if the third point is off the line
					if constrained.Orient(p, mid, q) == 0 {
						return false
					}
					continue
				}
				if constrained.Orient(p, mid, q) == 0 &&
					(p[0]-mid[0])*(q[0]-mid[0])+(p[1]-mid[1])*(q[1]-mid[1]) > 0 {
					return false
				}
				continue
			}
			if segmentsMeet(e.a, e.b, f.a, f.b) {
				return false
			}
		}
	}

	// the rings are simple curves that do not meet, so one point of a ring
	// tells on which side of another ring all of it is
	for i, ply := range mp {
		if ringArea2(ply[0]) == 0 {
			return false
		}
		for h := 1; h < len(ply); h++ {
			pt := ply[h][0]
			if !inRing(ply[0], pt) {
				return false
			}
			for k := 1; k < len(ply); k++ {
				if k != h && inRing(ply[k], pt) {
					return false
				}
			}
		}
		for j, other := range mp {
			if i == j {
				continue
			}
			pt := other[0][0]
			if !inRing(ply[0], pt) {
				continue
			}
			inHole := false
			for k := 1; k < len(ply); k++ {
				if inRing(ply[k], pt) {
					inHole = true
					break
				}
			}
			if !inHole {
				return false
			}
		}
	}
	return true
}

// segmentsMeet reports whether the segments a1 a2 and b1 b2 have a point in
// common. It is exact.
func segmentsMeet(a1, a2, b1, b2 [2]float64) bool {
	o1 := constrained.Orient(a1, a2, b1)
	o2 := constrained.Orient(a1, a2, b2)
	if o1 != 0 && o1 == o2 {
		return false
	}
	o3 := constrained.Orient(b1, b2, a1)
	o4 := constrained.Orient(b1, b2, a2)
	if o3 != 0 && o3 == o4 {
		return false
	}
	if o1 != o2 && o3 != o4 {
		// each segment has its ends on both sides of, or on, the other's line
		return true
	}
	// all four points on one line: the caller has checked that the bounding
	// boxes overlap, which on one line means the segments do
	return o1 == 0 && o2 == 0
}

// inRing reports whether the point is inside the ring by the even-odd rule.
// It is exact. The point must not be on the ring.
func inRing(ring [][2]float64, pt [2]float64) bool {
	inside := false
	for i := range ring {
		a, b := ring[i], ring[(i+1)%len(ring)]
		if (a[1] > pt[1]) == (b[1] > pt[1]) {
			continue
		}
		// count the edge if the point is to its left looking up the edge
		if (constrained.Orient(a, b, pt) > 0) == (b[1] > a[1]) {
			inside = !inside
		}
	}
	return inside
}

// ringArea2 returns the sign of the area of the ring: positive for a counter
// clockwise ring with y up, zero for a ring without an inside. The ring must
// be a simple curve; the sign is found exactly from its lowest point.
func ringArea2(ring [][2]float64) int {
	// the lowest, then leftmost, point is a convex corner of a simple ring
	low := 0
	for i, p := range ring {
		if p[1] < ring[low][1] || (p[1] == ring[low][1] && p[0] < ring[low][0]) {
			low = i
		}
	}
	n := len(ring)
	return constrained.Orient(ring[(low+n-1)%n], ring[low], ring[(low+1)%n])
}

// oriented returns the multipolygon with its outer rings in the order outer
// (1 for counter clockwise with y up, -1 for clockwise) and its holes in the
// other. Rings that have to be turned are copied. The multipolygon must be
// plainlyValid.
func oriented(mp geom.MultiPolygon, outer int) geom.MultiPolygon {
	out := make(geom.MultiPolygon, len(mp))
	for i, ply := range mp {
		np := make(geom.Polygon, len(ply))
		for j, ring := range ply {
			want := outer
			if j > 0 {
				want = -outer
			}
			if ringArea2(ring) == want {
				np[j] = ring
				continue
			}
			r := make([][2]float64, len(ring))
			for k := range ring {
				r[k] = ring[len(ring)-1-k]
			}
			np[j] = r
		}
		out[i] = np
	}
	return out
}

// alwaysTriangulate turns the short cuts off; the tests use it to compare
// them with the triangulation.
var alwaysTriangulate = false

const (
	quickNothing = iota // nothing known
	quickEmpty          // the geometry has no inside
	quickInBox          // all of the geometry is in the box
)

// quickLook goes over the points once.
func quickLook(mp geom.MultiPolygon, box *geom.Extent) int {
	first := true
	var minx, miny, maxx, maxy float64
	for _, ply := range mp {
		for _, ring := range ply {
			for _, p := range ring {
				if first {
					minx, miny, maxx, maxy, first = p[0], p[1], p[0], p[1], false
					continue
				}
				if p[0] < minx {
					minx = p[0]
				} else if p[0] > maxx {
					maxx = p[0]
				}
				if p[1] < miny {
					miny = p[1]
				} else if p[1] > maxy {
					maxy = p[1]
				}
			}
		}
	}
	if first || minx == maxx || miny == maxy {
		// no points, or all of them on one line
		return quickEmpty
	}
	if box == nil || (minx >= box.MinX() && maxx <= box.MaxX() && miny >= box.MinY() && maxy <= box.MaxY()) {
		return quickInBox
	}
	return quickNothing
}
