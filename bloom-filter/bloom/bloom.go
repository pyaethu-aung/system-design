// Package bloom implements a Bloom filter: a small bit array that answers
// "definitely not in the set" or "probably in the set".
//
// It is written to be read, not to be the fastest option. A Filter is not safe
// for concurrent use.
package bloom

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
)

const wordBits = 64

// Filter is a Bloom filter with m bits and k hash functions.
type Filter struct {
	words []uint64 // the bit array, packed 64 bits per word
	m     uint64
	k     uint64
}

// New returns an empty filter with m bits and k hash functions.
func New(m, k uint64) (*Filter, error) {
	if m == 0 {
		return nil, errors.New("bloom: m must be at least 1")
	}
	if k == 0 {
		return nil, errors.New("bloom: k must be at least 1")
	}
	words := (m-1)/wordBits + 1
	return &Filter{words: make([]uint64, words), m: m, k: k}, nil
}

// NewForCapacity returns an empty filter sized so that, after n different keys
// are added, about a fraction p of lookups for missing keys are wrong.
//
//	m = -n * ln(p) / ln(2)^2
//	k = (m / n) * ln(2)
func NewForCapacity(n uint64, p float64) (*Filter, error) {
	if n == 0 {
		return nil, errors.New("bloom: n must be at least 1")
	}
	// Written this way round so that NaN is rejected too.
	if !(p > 0 && p < 1) {
		return nil, errors.New("bloom: p must be between 0 and 1")
	}
	m := math.Ceil(-float64(n) * math.Log(p) / (math.Ln2 * math.Ln2))
	k := math.Max(1, math.Round(m/float64(n)*math.Ln2))
	return New(uint64(m), uint64(k))
}

// Add puts key in the set by setting its k bits to 1.
func (f *Filter) Add(key string) {
	h1, h2 := hash(key)
	for i := range f.k {
		pos := f.position(h1, h2, i)
		f.words[pos/wordBits] |= 1 << (pos % wordBits)
	}
}

// MayContain reports whether key might be in the set. False is always right:
// the key was never added. True can be a false positive.
func (f *Filter) MayContain(key string) bool {
	h1, h2 := hash(key)
	for i := range f.k {
		pos := f.position(h1, h2, i)
		if f.words[pos/wordBits]&(1<<(pos%wordBits)) == 0 {
			return false
		}
	}
	return true
}

// Bits returns m, the size of the bit array.
func (f *Filter) Bits() uint64 { return f.m }

// Hashes returns k, the number of bits set for each key.
func (f *Filter) Hashes() uint64 { return f.k }

// position returns the i-th bit position for a key. Double hashing builds all
// k positions from two hashes, so the key is hashed only once.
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
