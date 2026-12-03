package delaunay

import (
	"context"

	"github.com/go-spatial/geom"
	"github.com/go-spatial/geom/planar/triangulate/constrained"
	"github.com/go-spatial/geom/winding"
)

// GeomConstrained is a constrained Delaunay triangulation of a set of points
// and line segments. Every constraint is an edge, or a chain of edges, of the
// triangulation.
type GeomConstrained struct {
	Points      []geom.Point
	Constraints []geom.Line
	Order       winding.Order
}

// EnableConstraints used to switch the experimental constraint insertion on.
// Constraints are always inserted now and the value is ignored.
//
// Deprecated: no longer used.
var EnableConstraints = true

// Triangles returns the triangles in counter clockwise order (as seen under
// Order). The triangulation is built inside a frame; the triangles that touch
// the frame are only returned if includeFrame is set.
func (ct *GeomConstrained) Triangles(ctx context.Context, includeFrame bool) ([]geom.Triangle, error) {
	pts := make([][2]float64, len(ct.Points))
	for i := range ct.Points {
		pts[i] = [2]float64(ct.Points[i])
	}
	constraints := make([][2][2]float64, len(ct.Constraints))
	for i := range ct.Constraints {
		constraints[i] = [2][2]float64(ct.Constraints[i])
	}
	tris, err := triangles(ctx, ct.Order, pts, constraints, includeFrame)
	if err != nil || len(tris) == 0 {
		return nil, err
	}
	gtris := make([]geom.Triangle, len(tris))
	for i := range tris {
		gtris[i] = geom.Triangle(tris[i])
	}
	return gtris, nil
}

// Constrained is GeomConstrained for plain coordinate arrays.
type Constrained struct {
	Points      [][2]float64
	Constraints [][2][2]float64
	Order       winding.Order
}

// Triangles returns the triangles in counter clockwise order (as seen under
// Order). The triangulation is built inside a frame; the triangles that touch
// the frame are only returned if includeFrame is set.
func (ct *Constrained) Triangles(ctx context.Context, includeFrame bool) (triangles_ [][3]geom.Point, err error) {
	tris, err := triangles(ctx, ct.Order, ct.Points, ct.Constraints, includeFrame)
	if err != nil || len(tris) == 0 {
		return nil, err
	}
	triangles_ = make([][3]geom.Point, len(tris))
	for i := range tris {
		triangles_[i] = [3]geom.Point{geom.Point(tris[i][0]), geom.Point(tris[i][1]), geom.Point(tris[i][2])}
	}
	return triangles_, nil
}

func triangles(ctx context.Context, order winding.Order, pts [][2]float64, constraints [][2][2]float64, includeFrame bool) ([][3][2]float64, error) {
	tr, err := constrained.New(ctx, pts, constraints)
	if err != nil {
		return nil, err
	}
	ctris := tr.Triangles(includeFrame)
	tris := make([][3][2]float64, len(ctris))
	for i := range ctris {
		tris[i] = ctris[i].Points
		if order.YPositiveDown {
			// counter clockwise with y up is clockwise with y down
			tris[i][1], tris[i][2] = tris[i][2], tris[i][1]
		}
	}
	return tris, nil
}
