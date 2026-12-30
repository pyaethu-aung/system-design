package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"
)

type request struct {
	method string
	path   string
	body   []byte
}

func newClient(connections int) *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConnsPerHost: connections,
			DisableCompression:  true,
			// Node.js closes idle connections after 5 seconds. Close them earlier, or
			// a request could be sent just as its connection goes away.
			IdleConnTimeout: 2 * time.Second,
		},
	}
}

// send returns the response body. Any status other than 200 is an error.
func send(ctx context.Context, client *http.Client, url string, r request) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, r.method, url+r.path, bytes.NewReader(r.body))
	if err != nil {
		return nil, err
	}
	if len(r.body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s: %s", r.method, r.path, resp.Status)
	}
	return body, nil
}

type loadResult struct {
	elapsed   time.Duration
	latencies []time.Duration // sorted
}

// load sends requests on every connection for d. Each connection sends its next
// request as soon as the last one is answered. The first error stops them all.
func load(ctx context.Context, client *http.Client, url string, r request, connections int, d time.Duration) (loadResult, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	perConn := make([][]time.Duration, connections)
	var wg sync.WaitGroup
	start := time.Now()
	for i := range connections {
		wg.Go(func() {
			for time.Since(start) < d {
				sent := time.Now()
				if _, err := send(ctx, client, url, r); err != nil {
					cancel(err)
					return
				}
				perConn[i] = append(perConn[i], time.Since(sent))
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return loadResult{}, context.Cause(ctx)
	}
	latencies := slices.Concat(perConn...)
	slices.Sort(latencies)
	return loadResult{elapsed, latencies}, nil
}

// percentile returns the smallest value that at least p percent of the sorted
// values do not exceed.
func percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[max((len(sorted)*p+99)/100-1, 0)]
}
