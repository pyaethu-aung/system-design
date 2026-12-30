package main

import (
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPlanTraffic(t *testing.T) {
	kinds := shopTraffic("go")
	plan := planTraffic(kinds, 1000, 20*time.Second, 1)
	if n := len(plan); n < 19_000 || n > 21_000 {
		t.Errorf("planned %d requests, want about 20,000", n)
	}
	counts := make([]float64, len(kinds))
	for i, p := range plan {
		counts[p.kind]++
		if i > 0 && p.at < plan[i-1].at {
			t.Fatal("the plan is not in order of time")
		}
	}
	for i, k := range kinds {
		if got := counts[i] / float64(len(plan)); math.Abs(got-k.share) > 0.02 {
			t.Errorf("%s is %.2f of the traffic, want %.2f", k.name, got, k.share)
		}
	}
}

// A server that can answer only one request at a time must show the waiting time
// of the requests behind it, even with a single connection.
func TestReplayCountsWaiting(t *testing.T) {
	const slow = 20 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(slow) }))
	defer srv.Close()

	plan := make([]planned, 10) // all due at once
	for i := range plan {
		plan[i].request = request{method: http.MethodGet, path: "/"}
	}
	got, err := replay(t.Context(), newClient(1), srv.URL, plan, 1, 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got.failed != 0 || got.unsent != 0 {
		t.Errorf("%d failed and %d not sent, want none", got.failed, got.unsent)
	}
	if last := got.all[len(got.all)-1]; last < 10*slow {
		t.Errorf("the last request took %s, want at least %s", last, 10*slow)
	}
}

func TestReplayCountsFailures(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	plan := []planned{{request: request{method: http.MethodGet, path: "/"}}}
	got, err := replay(t.Context(), newClient(1), srv.URL, plan, 1, 1, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if got.failed != 1 || got.err == nil || got.perSecond() != 0 {
		t.Errorf("got %+v, want one failure", got)
	}
}

func TestCgroupValue(t *testing.T) {
	got, err := cgroupValue("anon_thp 1\nanon 4096\nfile 7\n", "anon")
	if err != nil || got != 4096 {
		t.Errorf("cgroupValue = %d, %v, want 4096", got, err)
	}
	if _, err := cgroupValue("file 7\n", "anon"); err == nil {
		t.Error("want an error for a missing line")
	}
}
