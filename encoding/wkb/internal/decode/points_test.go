package decode

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func ringBytes(bom binary.ByteOrder, n int) []byte {
	b := make([]byte, 4+16*n)
	bom.PutUint32(b, uint32(n))
	for i := 0; i < n; i++ {
		bom.PutUint64(b[4+16*i:], math.Float64bits(float64(i)+0.5))
		bom.PutUint64(b[4+16*i+8:], math.Float64bits(-float64(i)))
	}
	return b
}

func TestLineStringSizes(t *testing.T) {
	for _, bom := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, n := range []int{0, 1, 2, pointBlock - 1, pointBlock, pointBlock + 1, 3*pointBlock + 7} {
			ln, err := LineString(bytes.NewReader(ringBytes(bom, n)), bom)
			if err != nil {
				t.Fatalf("%v points: %v", n, err)
			}
			if len(ln) != n {
				t.Fatalf("%v points: got %v", n, len(ln))
			}
			for i, p := range ln {
				if p != [2]float64{float64(i) + 0.5, -float64(i)} {
					t.Fatalf("%v points: point %v is %v", n, i, p)
				}
			}
		}
	}
	// a count that the data does not hold
	b := ringBytes(binary.LittleEndian, 3)
	binary.LittleEndian.PutUint32(b, 1<<31)
	if _, err := LineString(bytes.NewReader(b), binary.LittleEndian); err == nil {
		t.Errorf("no error for a count beyond the data")
	}
}

func BenchmarkLinerRing(b *testing.B) {
	data := ringBytes(binary.LittleEndian, 24)
	r := bytes.NewReader(data)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r.Reset(data)
		if _, err := LinerRing(r, binary.LittleEndian); err != nil {
			b.Fatal(err)
		}
	}
}
