package bloom

import (
	"fmt"
	"math"
	"testing"
)

func mustNew(t testing.TB, n uint64, p float64) *Filter {
	t.Helper()
	f, err := NewForCapacity(n, p)
	if err != nil {
		t.Fatalf("NewForCapacity(%d, %v): %v", n, p, err)
	}
	return f
}

func TestNoFalseNegatives(t *testing.T) {
	const n = 10_000
	f := mustNew(t, n, 0.01)
	for i := range n {
		f.Add(fmt.Sprintf("user-%d", i))
	}
	for i := range n {
		if key := fmt.Sprintf("user-%d", i); !f.MayContain(key) {
			t.Fatalf("MayContain(%q) = false after Add", key)
		}
	}
}

func TestEmptyFilterContainsNothing(t *testing.T) {
	f := mustNew(t, 1_000, 0.01)
	for i := range 1_000 {
		if key := fmt.Sprintf("user-%d", i); f.MayContain(key) {
			t.Fatalf("empty filter: MayContain(%q) = true", key)
		}
	}
}

func TestSizing(t *testing.T) {
	tests := []struct {
		p          float64
		bitsPerKey float64
		hashes     uint64
	}{
		{0.1, 4.8, 3},
		{0.01, 9.6, 7},
		{0.001, 14.4, 10},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.p), func(t *testing.T) {
			const n = 100_000
			f := mustNew(t, n, tt.p)
			if got := float64(f.Bits()) / n; math.Abs(got-tt.bitsPerKey) > 0.05 {
				t.Errorf("bits per key = %.2f, want about %.1f", got, tt.bitsPerKey)
			}
			if f.Hashes() != tt.hashes {
				t.Errorf("hashes = %d, want %d", f.Hashes(), tt.hashes)
			}
		})
	}
}

func TestFalsePositiveRate(t *testing.T) {
	const n, lookups = 20_000, 200_000
	for _, p := range []float64{0.1, 0.01, 0.001} {
		t.Run(fmt.Sprint(p), func(t *testing.T) {
			f := mustNew(t, n, p)
			for i := range n {
				f.Add(fmt.Sprintf("user-%d", i))
			}
			wrong := 0
			for i := range lookups {
				if f.MayContain(fmt.Sprintf("missing-%d", i)) {
					wrong++
				}
			}
			got := float64(wrong) / lookups
			if got < p/2 || got > p*1.5 {
				t.Errorf("false positive rate = %.5f, want about %v", got, p)
			}
		})
	}
}

func TestInvalidInput(t *testing.T) {
	if _, err := New(0, 3); err == nil {
		t.Error("New(0, 3): want an error")
	}
	if _, err := New(12, 0); err == nil {
		t.Error("New(12, 0): want an error")
	}
	if _, err := NewForCapacity(0, 0.01); err == nil {
		t.Error("NewForCapacity(0, 0.01): want an error")
	}
	for _, p := range []float64{-0.1, 0, 1, 2, math.NaN()} {
		if _, err := NewForCapacity(100, p); err == nil {
			t.Errorf("NewForCapacity(100, %v): want an error", p)
		}
	}
}

func BenchmarkAdd(b *testing.B) {
	f := mustNew(b, 1_000_000, 0.01)
	for b.Loop() {
		f.Add("alice")
	}
}

func BenchmarkMayContain(b *testing.B) {
	f := mustNew(b, 1_000_000, 0.01)
	f.Add("alice")
	for b.Loop() {
		f.MayContain("alice")
	}
}
