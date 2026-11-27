package storage

import "testing"

func TestQuantileEdges(t *testing.T) {
	if q := Quantile(map[int]int64{}, 0.95); q != 0 {
		t.Errorf("no data: %d", q)
	}
	if q := Quantile(map[int]int64{len(TTFTBounds): 3}, 0.5); q != 20000 {
		t.Errorf("all over 20 s: %d", q)
	}
	if q := Quantile(map[int]int64{0: 1}, 0.95); q != 100 {
		t.Errorf("all under 100 ms: %d", q)
	}
}

// Bucket i holds [TTFTBounds[i-1], TTFTBounds[i]), like width_bucket.
func TestTTFTBucket(t *testing.T) {
	for ms, want := range map[int64]int{0: 0, 99: 0, 100: 1, 150: 1, 199: 1, 200: 2, 2500: 8, 3000: 9, 19999: 12, 20000: 13, 1 << 40: 13} {
		if got := TTFTBucket(ms); got != want {
			t.Errorf("%d ms: bucket %d, want %d", ms, got, want)
		}
	}
}
