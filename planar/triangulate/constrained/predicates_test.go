package constrained

import (
	"math"
	"math/big"
	"math/rand"
	"testing"
)

// The exact stages against rational arithmetic, which is slow and plainly
// right.

func orientRat(a, b, c [2]float64) int {
	l := ratMul(ratSub(a[0], c[0]), ratSub(b[1], c[1]))
	r := ratMul(ratSub(a[1], c[1]), ratSub(b[0], c[0]))
	return l.Cmp(r)
}

func inCircleRat(a, b, c, d [2]float64) int {
	adx, ady := ratSub(a[0], d[0]), ratSub(a[1], d[1])
	bdx, bdy := ratSub(b[0], d[0]), ratSub(b[1], d[1])
	cdx, cdy := ratSub(c[0], d[0]), ratSub(c[1], d[1])
	lift := func(x, y *big.Rat) *big.Rat { return new(big.Rat).Add(ratMul(x, x), ratMul(y, y)) }
	cross := func(x1, y1, x2, y2 *big.Rat) *big.Rat { return new(big.Rat).Sub(ratMul(x1, y2), ratMul(x2, y1)) }
	det := ratMul(lift(adx, ady), cross(bdx, bdy, cdx, cdy))
	det.Add(det, ratMul(lift(bdx, bdy), cross(cdx, cdy, adx, ady)))
	det.Add(det, ratMul(lift(cdx, cdy), cross(adx, ady, bdx, bdy)))
	return det.Sign()
}

// randomPoints gives four points of one of several kinds; many of the sets
// are collinear or cocircular, or nearly.
func randomPoints(r *rand.Rand) (p [4][2]float64) {
	kind := r.Intn(8)
	for i := range p {
		switch kind {
		case 0: // a small grid: collinear and cocircular sets are common
			p[i] = [2]float64{float64(r.Intn(9) - 4), float64(r.Intn(9) - 4)}
		case 1: // tile coordinates
			p[i] = [2]float64{float64(r.Intn(4225) - 64), float64(r.Intn(4225) - 64)}
		case 2: // whole numbers at the edge of the int64 stage of InCircle
			p[i] = [2]float64{float64(r.Intn(1<<14+3) - 1<<13 - 1), float64(r.Intn(1<<14+3) - 1<<13 - 1)}
		case 3: // large whole numbers, around the limit of the int64 stage of Orient
			p[i] = [2]float64{float64(r.Int63n(1<<31+3) - 1<<30 - 1), float64(r.Int63n(1<<31+3) - 1<<30 - 1)}
		case 4: // web mercator
			p[i] = [2]float64{-11690456 + r.Float64()*16, 4827002 + r.Float64()*16}
		case 5: // halves and quarters on a grid
			p[i] = [2]float64{float64(r.Intn(64)) / 4, float64(r.Intn(64)) / 4}
		case 6: // very different magnitudes
			p[i] = [2]float64{math.Ldexp(r.Float64()-0.5, r.Intn(80)-40), math.Ldexp(r.Float64()-0.5, r.Intn(80)-40)}
		case 7: // one coordinate whole, as where a segment is cut by a tile edge
			p[i] = [2]float64{float64(r.Intn(4225) - 64), r.Float64() * 4096}
		}
	}
	switch r.Intn(4) {
	case 0: // the third on the line through the first two, as near as float64 allows
		t := r.Float64()*3 - 1
		p[2] = [2]float64{p[0][0] + t*(p[1][0]-p[0][0]), p[0][1] + t*(p[1][1]-p[0][1])}
	case 1: // a rectangle: its corners are on one circle
		p[1] = [2]float64{p[2][0], p[0][1]}
		p[3] = [2]float64{p[0][0], p[2][1]}
	}
	return p
}

func TestExactStages(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	rounds := 200000
	if testing.Short() {
		rounds = 20000
	}
	var zeroO, zeroC int
	for i := 0; i < rounds; i++ {
		p := randomPoints(r)
		want := orientRat(p[0], p[1], p[2])
		if got := orientExact(p[0], p[1], p[2]); got != want {
			t.Fatalf("orientExact(%v, %v, %v) = %v, want %v", p[0], p[1], p[2], got, want)
		}
		if got := Orient(p[0], p[1], p[2]); got != want {
			t.Fatalf("Orient(%v, %v, %v) = %v, want %v", p[0], p[1], p[2], got, want)
		}
		if want == 0 {
			zeroO++
		}
		want = inCircleRat(p[0], p[1], p[2], p[3])
		if got := inCircleExact(p[0], p[1], p[2], p[3]); got != want {
			t.Fatalf("inCircleExact(%v, %v, %v, %v) = %v, want %v", p[0], p[1], p[2], p[3], got, want)
		}
		if got := InCircle(p[0], p[1], p[2], p[3]); got != want {
			t.Fatalf("InCircle(%v, %v, %v, %v) = %v, want %v", p[0], p[1], p[2], p[3], got, want)
		}
		if want == 0 {
			zeroC++
		}
	}
	if zeroO < rounds/100 || zeroC < rounds/100 {
		t.Errorf("too few degenerate sets to test the exact stages: %v collinear, %v cocircular of %v", zeroO, zeroC, rounds)
	}
}

func BenchmarkInCircleCocircularTile(b *testing.B) {
	p := [4][2]float64{{100, 200}, {1300, 200}, {1300, 900}, {100, 900}}
	for i := 0; i < b.N; i++ {
		InCircle(p[0], p[1], p[2], p[3])
	}
}

func BenchmarkInCircleCocircularFraction(b *testing.B) {
	p := [4][2]float64{{100.25, 200}, {1300.5, 200}, {1300.5, 900.125}, {100.25, 900.125}}
	for i := 0; i < b.N; i++ {
		InCircle(p[0], p[1], p[2], p[3])
	}
}
