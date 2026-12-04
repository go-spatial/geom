package mvt

import (
	"fmt"
	"reflect"
	"testing"
)

type named string

func (n named) String() string { return string(n) }

// TestTagIndex checks that values keep the identity the tile tables always
// gave them: the same type and value, a fmt.Stringer by its text and apart
// from a plain string, and that each tag points at its own key and value.
func TestTagIndex(t *testing.T) {
	features := []Feature{
		{Tags: map[string]interface{}{"a": "x", "b": int64(1)}},
		{Tags: map[string]interface{}{"a": named("x"), "b": int8(1), "c": nil}},
		{Tags: map[string]interface{}{"a": "x", "b": int64(1), "d": 1.5, "e": true}},
		{Tags: map[string]interface{}{"a": named("x")}},
	}
	keys, vals, err := keyvalMapsFromFeatures(features)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 5 {
		t.Errorf("keys %v, want 5", keys)
	}
	// "x", int64(1), named("x"), int8(1), 1.5, true
	if len(vals) != 6 {
		t.Errorf("values %v, want 6", vals)
	}
	for i := range features {
		f := &features[i]
		tags, err := keyvalTagsMap(keys, vals, f)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]interface{}{}
		for j := 0; j+1 < len(tags); j += 2 {
			got[keys[tags[j]]] = vals[tags[j+1]]
		}
		want := map[string]interface{}{}
		for k, v := range f.Tags {
			if v != nil {
				want[k] = v
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("feature %v: tags %v, want %v", i, got, want)
		}
	}
	if _, _, err := keyvalMapsFromFeatures([]Feature{{Tags: map[string]interface{}{"a": []int{1}}}}); err == nil {
		t.Error("a slice was taken as a tag value")
	}
}

// BenchmarkLayerValues encodes the tags of a layer in which most features
// have a value of their own.
func BenchmarkLayerValues(b *testing.B) {
	features := make([]Feature, 50000)
	for i := range features {
		features[i].Tags = map[string]interface{}{"name": fmt.Sprint("feeder ", i/3), "group": int64(i % 20)}
	}
	for i := 0; i < b.N; i++ {
		keys, vals, err := keyvalMapsFromFeatures(features)
		if err != nil {
			b.Fatal(err)
		}
		ix := newTagIndex(keys, vals)
		for j := range features {
			if _, err := ix.tags(&features[j]); err != nil {
				b.Fatal(err)
			}
		}
	}
}
