// Package countingbloom implements a counting Bloom filter: a Bloom filter that
// keeps a small counter in place of each bit, so that keys can be removed.
//
// It is written to be read, not to be the fastest option. A Filter is not safe
// for concurrent use.
package countingbloom

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
)

const (
	counterBits  = 4
	wordCounters = 64 / counterBits   // counters in one word
	maxCount     = 1<<counterBits - 1 // 15, the largest value a counter can hold
)

// Filter is a counting Bloom filter with m counters and k hash functions.
type Filter struct {
	words []uint64 // the counters, packed 16 per word
	m     uint64
	k     uint64
}

// New returns an empty filter with m counters and k hash functions.
func New(m, k uint64) (*Filter, error) {
	if m == 0 {
		return nil, errors.New("countingbloom: m must be at least 1")
	}
	if k == 0 {
		return nil, errors.New("countingbloom: k must be at least 1")
	}
	words := (m-1)/wordCounters + 1
	return &Filter{words: make([]uint64, words), m: m, k: k}, nil
}

// NewForCapacity returns an empty filter sized so that, while it holds n
// different keys, about a fraction p of lookups for missing keys are wrong. The
// formulas are the same as for a plain Bloom filter.
//
//	m = -n * ln(p) / ln(2)^2
//	k = (m / n) * ln(2)
func NewForCapacity(n uint64, p float64) (*Filter, error) {
	if n == 0 {
		return nil, errors.New("countingbloom: n must be at least 1")
	}
	// Written this way round so that NaN is rejected too.
	if !(p > 0 && p < 1) {
		return nil, errors.New("countingbloom: p must be between 0 and 1")
	}
	m := math.Ceil(-float64(n) * math.Log(p) / (math.Ln2 * math.Ln2))
	k := math.Max(1, math.Round(m/float64(n)*math.Ln2))
	return New(uint64(m), uint64(k))
}

// Add puts key in the set by adding 1 to its k counters. A key that is added
// twice must be removed twice.
func (f *Filter) Add(key string) {
	h1, h2 := hash(key)
	for i := range f.k {
		pos := f.position(h1, h2, i)
		// A full counter stays at 15. Going further would wrap it around to 0
		// and spill into the counter next to it.
		if f.count(pos) < maxCount {
			f.words[pos/wordCounters] += 1 << shift(pos)
		}
	}
}

// Remove takes key out of the set by subtracting 1 from its k counters. It
// returns false, and changes nothing, if the key is definitely not in the set.
//
// Only remove keys that were added. A key that was never added can still look
// present (a false positive), and removing it takes counts away from other keys,
// which can then wrongly be reported as missing.
func (f *Filter) Remove(key string) bool {
	if !f.MayContain(key) {
		return false
	}
	h1, h2 := hash(key)
	for i := range f.k {
		pos := f.position(h1, h2, i)
		// A counter at 15 may have missed some adds, so its true count is
		// unknown. Leaving it alone can cause a false positive, but never a
		// false negative. The check for 0 matters only for a key that was never
		// added, when two of its positions are the same.
		if c := f.count(pos); c > 0 && c < maxCount {
			f.words[pos/wordCounters] -= 1 << shift(pos)
		}
	}
	return true
}

// MayContain reports whether key might be in the set. True can be a false
// positive. False is always right, as long as Remove is only used for keys that
// were added.
func (f *Filter) MayContain(key string) bool {
	h1, h2 := hash(key)
	for i := range f.k {
		if f.count(f.position(h1, h2, i)) == 0 {
			return false
		}
	}
	return true
}

// Counters returns m, the number of counters.
func (f *Filter) Counters() uint64 { return f.m }

// Bits returns the size of all the counters together, in bits.
func (f *Filter) Bits() uint64 { return f.m * counterBits }

// Hashes returns k, the number of counters used for each key.
func (f *Filter) Hashes() uint64 { return f.k }

// count returns the value of the counter at pos.
func (f *Filter) count(pos uint64) uint64 {
	return f.words[pos/wordCounters] >> shift(pos) & maxCount
}

// shift returns how far the counter at pos is from the low end of its word.
func shift(pos uint64) uint64 { return pos % wordCounters * counterBits }

// position returns the i-th counter position for a key. Double hashing builds
// all k positions from two hashes, so the key is hashed only once.
func (f *Filter) position(h1, h2, i uint64) uint64 {
	return (h1 + i*h2) % f.m
}

// hash splits one SHA-256 sum into two independent 64-bit hashes. SHA-256 is in
// the standard library and spreads keys evenly; security is not the point here.
func hash(key string) (h1, h2 uint64) {
	sum := sha256.Sum256([]byte(key))
	h1 = binary.LittleEndian.Uint64(sum[0:8])
	// An odd step is never 0, so the positions do not all collapse into one.
	h2 = binary.LittleEndian.Uint64(sum[8:16]) | 1
	return h1, h2
}
