package main

import (
	"math"
	"math/rand"
	"reflect"
	"testing"
)

func noise(r *rand.Rand, n int) []float32 {
	s := make([]float32, n)
	for i := range s {
		s[i] = r.Float32()*2 - 1
	}
	return s
}

func TestBestLag(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	hay := noise(r, 4000)

	t.Run("exact copy", func(t *testing.T) {
		lag, score, err := bestLag(hay[1234:1734], hay)
		if err != nil {
			t.Fatal(err)
		}
		if lag != 1234 || math.Abs(score-1) > 1e-6 {
			t.Errorf("lag = %d, score = %v; want 1234, 1", lag, score)
		}
	})

	t.Run("quieter copy still scores 1", func(t *testing.T) {
		win := make([]float32, 500)
		for i := range win {
			win[i] = hay[300+i] * 0.25
		}
		lag, score, err := bestLag(win, hay)
		if err != nil {
			t.Fatal(err)
		}
		if lag != 300 || math.Abs(score-1) > 1e-6 {
			t.Errorf("lag = %d, score = %v; want 300, 1", lag, score)
		}
	})

	t.Run("unrelated audio scores low", func(t *testing.T) {
		_, score, err := bestLag(noise(r, 500), hay)
		if err != nil {
			t.Fatal(err)
		}
		if score > 0.3 {
			t.Errorf("score = %v, want well under the 0.6 merge threshold", score)
		}
	})

	t.Run("silent stretch of hay is skipped", func(t *testing.T) {
		h := append(make([]float32, 1000), hay[:1000]...)
		lag, _, err := bestLag(hay[100:400], h)
		if err != nil {
			t.Fatal(err)
		}
		if lag != 1100 {
			t.Errorf("lag = %d, want 1100", lag)
		}
	})

	t.Run("errors", func(t *testing.T) {
		if _, _, err := bestLag(make([]float32, 100), hay); err == nil {
			t.Error("silent window did not fail")
		}
		if _, _, err := bestLag(hay, hay[:10]); err == nil {
			t.Error("window longer than hay did not fail")
		}
		if _, _, err := bestLag(nil, hay); err == nil {
			t.Error("empty window did not fail")
		}
	})
}

func TestGapsFromTimestamps(t *testing.T) {
	tests := []struct {
		name   string
		ts     []float64
		minLen float64
		want   []Gap
	}{
		{"steady frames", []float64{0, 0.016, 0.033, 0.05}, 0.25, nil},
		{"one freeze", []float64{0, 0.5, 2.5, 3}, 0.6, []Gap{{At: 0.5, Len: 2}}},
		{"decode order is sorted first", []float64{3, 0, 2.5, 0.5}, 0.6, []Gap{{At: 0.5, Len: 2}}},
		{"threshold is exclusive", []float64{0, 0.25}, 0.25, nil},
		{"no frames", nil, 0.25, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := append([]float64(nil), tt.ts...)
			if got := gapsFromTimestamps(tt.ts, tt.minLen); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("gaps = %v, want %v", got, tt.want)
			}
			if !reflect.DeepEqual(in, tt.ts) {
				t.Error("the input slice was reordered")
			}
		})
	}
}

func TestParseTimestamps(t *testing.T) {
	got := parseTimestamps([]byte("0.000000\r\n0.016667,\n\nN/A\n 1.5 \n"))
	if want := []float64{0, 0.016667, 1.5}; !reflect.DeepEqual(got, want) {
		t.Errorf("timestamps = %v, want %v", got, want)
	}
}
