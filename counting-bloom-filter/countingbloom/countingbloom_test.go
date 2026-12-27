package countingbloom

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

func user(i int) string { return fmt.Sprintf("user-%d", i) }

func TestNoFalseNegatives(t *testing.T) {
	const n = 10_000
	f := mustNew(t, n, 0.01)
	for i := range n {
		f.Add(user(i))
	}
	for i := range n {
		if !f.MayContain(user(i)) {
			t.Fatalf("MayContain(%q) = false after Add", user(i))
		}
	}
}

func TestRemoveKeepsOtherKeys(t *testing.T) {
	const n = 10_000
	f := mustNew(t, n, 0.01)
	for i := range n {
		f.Add(user(i))
	}
	for i := range n / 2 {
		if !f.Remove(user(i)) {
			t.Fatalf("Remove(%q) = false for an added key", user(i))
		}
	}

	stillFound := 0
	for i := range n / 2 {
		if f.MayContain(user(i)) {
			stillFound++
		}
	}
	// Removed keys are now ordinary missing keys, so a few false positives are
	// expected, but no more than the target rate.
	if got := float64(stillFound) / (n / 2); got > 0.01 {
		t.Errorf("%.4f of removed keys are still found, want at most 0.01", got)
	}
	for i := n / 2; i < n; i++ {
		if !f.MayContain(user(i)) {
			t.Fatalf("MayContain(%q) = false after removing other keys", user(i))
		}
	}
}

func TestRemoveUndoesAdd(t *testing.T) {
	const n = 10_000
	f := mustNew(t, n, 0.01)
	for i := range n {
		f.Add(user(i))
	}
	for i := range n {
		f.Remove(user(i))
	}
	for i, w := range f.words {
		if w != 0 {
			t.Fatalf("word %d = %#x after removing every key, want 0", i, w)
		}
	}
}

func TestAddTwiceNeedsRemoveTwice(t *testing.T) {
	f := mustNew(t, 1_000, 0.01)
	f.Add("alice")
	f.Add("alice")
	f.Remove("alice")
	if !f.MayContain("alice") {
		t.Error("added twice, removed once: want alice still found")
	}
	f.Remove("alice")
	if f.MayContain("alice") {
		t.Error("added twice, removed twice: want alice gone")
	}
}

func TestRemoveMissingKeyChangesNothing(t *testing.T) {
	f := mustNew(t, 1_000, 0.01)
	f.Add("alice")
	if f.Remove("bob") {
		t.Error(`Remove("bob") = true, want false`)
	}
	if !f.MayContain("alice") {
		t.Error("alice is gone after removing a missing key")
	}
}

func TestFullCounterNeverMoves(t *testing.T) {
	// 3 counters and 1 hash: the key uses one counter, with neighbors in the
	// same word that must stay 0.
	f, err := New(3, 1)
	if err != nil {
		t.Fatal(err)
	}
	h1, h2 := hash("alice")
	pos := f.position(h1, h2, 0)

	for range maxCount + 5 {
		f.Add("alice")
	}
	check := func(when string) {
		t.Helper()
		for p := range f.m {
			want := uint64(0)
			if p == pos {
				want = maxCount
			}
			if got := f.count(p); got != want {
				t.Errorf("%s: counter %d = %d, want %d", when, p, got, want)
			}
		}
	}
	check("after adds")
	for range maxCount + 5 {
		f.Remove("alice")
	}
	check("after removes")
}

func TestSizing(t *testing.T) {
	tests := []struct {
		p              float64
		countersPerKey float64
		hashes         uint64
	}{
		{0.1, 4.8, 3},
		{0.01, 9.6, 7},
		{0.001, 14.4, 10},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.p), func(t *testing.T) {
			const n = 100_000
			f := mustNew(t, n, tt.p)
			if got := float64(f.Counters()) / n; math.Abs(got-tt.countersPerKey) > 0.05 {
				t.Errorf("counters per key = %.2f, want about %.1f", got, tt.countersPerKey)
			}
			if f.Bits() != 4*f.Counters() {
				t.Errorf("bits = %d, want 4 for each of %d counters", f.Bits(), f.Counters())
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
			// Replace every key once, so the rate is measured after removals.
			for i := range n {
				f.Add(user(i))
			}
			for i := range n {
				f.Remove(user(i))
				f.Add(user(n + i))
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

func BenchmarkAddRemove(b *testing.B) {
	f := mustNew(b, 1_000_000, 0.01)
	for b.Loop() {
		f.Add("alice")
		f.Remove("alice")
	}
}

func BenchmarkMayContain(b *testing.B) {
	f := mustNew(b, 1_000_000, 0.01)
	f.Add("alice")
	for b.Loop() {
		f.MayContain("alice")
	}
}
