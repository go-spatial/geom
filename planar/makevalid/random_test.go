package makevalid

import (
	"math"
	"math/rand"
	"testing"

	"github.com/go-spatial/geom"
)

// TestRandomInvalid runs makevalid over random multipolygons that break every
// rule: rings that cross themselves and each other, holes outside their
// polygon, repeated points, zero width spikes and points on a coarse grid (so
// that edges overlap and many points are collinear). The result has to have
// the area of the input by the even-odd rule and be made of simple rings.
func TestRandomInvalid(t *testing.T) {
	rounds := 600
	if testing.Short() {
		rounds = 100
	}
	st := &stressStats{fails: map[string]int{}}
	for seed := 0; seed < rounds; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		pt := func() [2]float64 { return [2]float64{float64(r.Intn(16)), float64(r.Intn(16))} }
		switch seed % 3 {
		case 1:
			pt = func() [2]float64 { return [2]float64{r.Float64() * 16, r.Float64() * 16} }
		case 2:
			pt = func() [2]float64 { return [2]float64{-11690456 + r.Float64()*16, 4827002 + float64(r.Intn(16))} }
		}
		var mp geom.MultiPolygon
		for np := 1 + r.Intn(3); np > 0; np-- {
			var p geom.Polygon
			for nr := 1 + r.Intn(3); nr > 0; nr-- {
				var ring [][2]float64
				for n := 3 + r.Intn(7); n > 0; n-- {
					ring = append(ring, pt())
					if r.Intn(8) == 0 {
						ring = append(ring, ring[len(ring)-1])
					}
				}
				p = append(p, ring)
			}
			mp = append(mp, p)
		}
		ext, err := geom.NewExtentFromGeometry(mp)
		if err != nil {
			t.Fatal(err)
		}
		// a box that cuts through the geometry, and one that holds all of it
		w, h := ext.MaxX()-ext.MinX(), ext.MaxY()-ext.MinY()
		cut := geom.NewExtent(
			[2]float64{ext.MinX() + math.Floor(w/4), ext.MinY() + math.Floor(h/4)},
			[2]float64{ext.MaxX() - math.Floor(w/4), ext.MaxY() - math.Floor(h/3)},
		)
		name := "seed " + itoa(seed)
		st.run(t, name+" cut", mp, cut)
		st.run(t, name+" whole", mp, ext.ExpandBy(1))
	}
	if st.ok != st.runs {
		t.Errorf("runs %v, ok %v, failures %v", st.runs, st.ok, st.fails)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}
