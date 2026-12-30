// Package route must do the same work as ../../ts/primes/route.ts.
package route

import (
	"encoding/json"
	"net/http"
	"strconv"
)

const maxLimit = 10_000_000

type result struct {
	Limit  int32 `json:"limit"`
	Primes int32 `json:"primes"`
}

func GET(w http.ResponseWriter, r *http.Request) {
	limit, err := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 32)
	if err != nil || limit < 1 || limit > maxLimit {
		http.Error(w, `{"error":"limit must be 1 to 10000000"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result{int32(limit), countPrimes(int32(limit))})
}

// countPrimes uses int32 because V8 also uses 32-bit integers for numbers this
// small.
func countPrimes(limit int32) int32 {
	var count int32
	for n := int32(2); n <= limit; n++ {
		if isPrime(n) {
			count++
		}
	}
	return count
}

func isPrime(n int32) bool {
	for d := int32(2); d*d <= n; d++ {
		if n%d == 0 {
			return false
		}
	}
	return true
}
