package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// giveUpAfter is how long after the last planned request a slow server may still
// work on the backlog.
const giveUpAfter = time.Second

// kind is one type of request in the mix.
type kind struct {
	name  string
	share float64
	make  func(*rand.Rand) request
}

// planned is a request and the moment it must be sent.
type planned struct {
	at   time.Duration
	kind int
	request
}

// planTraffic returns requests that arrive at random moments, on average rate
// per second, as from users who do not know about each other. The same seed
// gives the same plan.
func planTraffic(kinds []kind, rate int, d time.Duration, seed uint64) []planned {
	rng := rand.New(rand.NewPCG(seed, uint64(rate))) //nolint:gosec // repeatable test data
	var plan []planned
	for at := time.Duration(0); ; {
		at += time.Duration(rng.ExpFloat64() / float64(rate) * float64(time.Second))
		if at >= d {
			return plan
		}
		k, pick := 0, rng.Float64()
		for k < len(kinds)-1 && pick >= kinds[k].share {
			pick -= kinds[k].share
			k++
		}
		plan = append(plan, planned{at, k, kinds[k].make(rng)})
	}
}

type trafficResult struct {
	elapsed time.Duration
	all     []time.Duration   // sorted
	byKind  [][]time.Duration // sorted
	failed  int               // answered with an error
	unsent  int               // given up, because the server was too far behind
	err     error             // one of the errors
}

// replay sends each request when it is due, whether or not earlier ones are
// answered. Time counts from when the request was due, so it includes waiting
// for a free connection. Otherwise a slow server would slow down the test and
// hide its own delays.
func replay(ctx context.Context, client *http.Client, url string, plan []planned, kinds, connections int, d time.Duration) (trafficResult, error) {
	res := trafficResult{byKind: make([][]time.Duration, kinds)}
	var mu sync.Mutex
	var next atomic.Int64
	var wg sync.WaitGroup
	start := time.Now()
	for range connections {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(plan) {
					return
				}
				p := plan[i]
				time.Sleep(time.Until(start.Add(p.at)))
				unsent := time.Since(start) > d+giveUpAfter
				var err error
				if !unsent {
					_, err = send(ctx, client, url, p.request)
				}
				took := time.Since(start) - p.at

				mu.Lock()
				res.all = append(res.all, took)
				res.byKind[p.kind] = append(res.byKind[p.kind], took)
				if unsent {
					res.unsent++
				}
				if err != nil {
					res.failed++
					res.err = err
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return res, err
	}
	res.elapsed = max(time.Since(start), d)
	slices.Sort(res.all)
	for _, times := range res.byKind {
		slices.Sort(times)
	}
	return res, nil
}

func (r trafficResult) perSecond() float64 {
	return float64(len(r.all)-r.failed-r.unsent) / r.elapsed.Seconds()
}

// newOrder is the body of a request that adds an order.
type newOrder struct {
	Customer int    `json:"customer"`
	Items    []item `json:"items"`
}

// shopTraffic is mostly people looking at their orders, some placing one, and a
// few heavier reports. api is ts or go.
func shopTraffic(api string) []kind {
	orders := "/api/" + api + "/db/orders"
	return []kind{
		{"read", 0.80, func(rng *rand.Rand) request {
			return request{method: http.MethodGet, path: fmt.Sprintf("%s?customer=%d", orders, 1+rng.IntN(dbCustomers))}
		}},
		{"write", 0.15, func(rng *rand.Rand) request {
			body, _ := json.Marshal(newOrder{1 + rng.IntN(dbCustomers), makeItems(rng)}) // cannot fail for these types
			return request{method: http.MethodPost, path: orders, body: body}
		}},
		{"report", 0.05, func(*rand.Rand) request {
			return request{method: http.MethodGet, path: "/api/" + api + "/db/report"}
		}},
	}
}
