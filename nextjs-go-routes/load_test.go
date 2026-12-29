package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestPercentile(t *testing.T) {
	var hundred []time.Duration
	for i := range 100 {
		hundred = append(hundred, time.Duration(i+1))
	}
	tests := []struct {
		name   string
		sorted []time.Duration
		p      int
		want   time.Duration
	}{
		{"empty", nil, 99, 0},
		{"one value", []time.Duration{7}, 99, 7},
		{"p50 of 1 to 100", hundred, 50, 50},
		{"p99 of 1 to 100", hundred, 99, 99},
		{"p100 of 1 to 100", hundred, 100, 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := percentile(tt.sorted, tt.p); got != tt.want {
				t.Errorf("percentile = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()

	got, err := load(t.Context(), newClient(4), srv.URL, request{method: http.MethodGet, path: "/"}, 4, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.latencies) == 0 || !slices.IsSorted(got.latencies) {
		t.Errorf("want sorted latencies, got %d values", len(got.latencies))
	}
	if got.elapsed < 50*time.Millisecond {
		t.Errorf("stopped after %s, want at least 50ms", got.elapsed)
	}
}

func TestLoadStopsOnBadStatus(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	_, err := load(t.Context(), newClient(4), srv.URL, request{method: http.MethodGet, path: "/"}, 4, time.Minute)
	if err == nil {
		t.Error("want an error for status 404")
	}
}
