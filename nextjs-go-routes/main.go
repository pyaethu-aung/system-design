// Command nextjs-go-routes repeats the two comparisons from the article Native
// Languages in Next.js: the CPU time of route.ts and route.go, and the
// throughput of route.go behind Node.js and behind the new Go server.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	cpuRequests = 200 // per route, one at a time, as in the article
	cpuWarmup   = 20

	connections = 50
	runs        = 3 // the results table shows the median run
	runTime     = 5 * time.Second
	warmupTime  = 2 * time.Second

	orderCount    = 25_000
	customerCount = 5_000
	primeLimit    = 700_000

	// maxNodeShare is how much of the CPU time Node.js may use while the Go
	// server calls route.go directly. More means requests still go through Node.
	maxNodeShare = 0.05
)

func main() {
	dir := flag.String("dir", "nextjs-go-routes", "folder of this sample")
	charts := flag.Bool("charts", false, "write the results to charts/*.svg")
	image := flag.String("docker", "", "run each server in a limited container of this image, see the README")
	db := flag.Bool("db", false, "send mixed traffic to routes with a database instead, needs -docker")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *dir, *image, *charts, *db); err != nil {
		stop()
		log.Fatal(err)
	}
}

func run(ctx context.Context, dir, image string, charts, db bool) error {
	if db && image == "" {
		return errors.New("-db needs -docker, see the README")
	}
	web := filepath.Join(dir, "web")
	if _, err := os.Stat(filepath.Join(web, ".next", "BUILD_ID")); err != nil {
		return fmt.Errorf("the app is not built. Run: (cd %s && npm ci && go mod download && npm run build)", web)
	}
	if err := printVersions(ctx, web); err != nil {
		return err
	}

	if image != "" {
		fmt.Printf("Each server runs in a container with %s CPUs and %s of memory\n\n", serverCPUs, serverMemory)
	}
	a := app{web: web, image: image}
	if db {
		return compareTraffic(ctx, a)
	}

	work, err := workloads()
	if err != nil {
		return err
	}
	if err := checkAnswers(ctx, a, work); err != nil {
		return err
	}
	cpu, err := compareCPU(ctx, a, work)
	if err != nil {
		return err
	}
	throughput, err := compareThroughput(ctx, a)
	if err != nil {
		return err
	}
	if !charts {
		return nil
	}
	return writeCharts(filepath.Join(dir, "charts"), cpu, throughput)
}

// workload is one job that several routes can do.
type workload struct {
	name   string
	method string
	query  string
	body   []byte
	routes []route // the first is route.ts, which the others are compared with
}

type route struct{ name, path string }

func workloads() ([]workload, error) {
	body, err := json.Marshal(makeOrders())
	if err != nil {
		return nil, err
	}
	return []workload{
		{
			name: "orders", method: http.MethodPost, body: body,
			routes: []route{
				{"route.ts", "/api/ts/orders"},
				{"route.go", "/api/go/orders"},
				{"route.go, go-json", "/api/go/orders-fast"},
			},
		},
		{
			name: "primes", method: http.MethodGet, query: fmt.Sprintf("?limit=%d", primeLimit),
			routes: []route{
				{"route.ts", "/api/ts/primes"},
				{"route.go", "/api/go/primes"},
			},
		},
	}, nil
}

func (w workload) request(r route) request {
	return request{w.method, r.path + w.query, w.body}
}

type order struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Items    []item `json:"items"`
}

type item struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
	Cents    int    `json:"cents"`
}

// makeOrders returns the same orders on every run.
func makeOrders() []order {
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // repeatable test data
	orders := make([]order, orderCount)
	for i := range orders {
		items := makeItems(rng)
		orders[i] = order{
			ID:       fmt.Sprintf("order-%d", i),
			Customer: fmt.Sprintf("customer-%d", rng.IntN(customerCount)),
			Items:    items,
		}
	}
	return orders
}

func makeItems(rng *rand.Rand) []item {
	items := make([]item, 1+rng.IntN(5))
	for i := range items {
		items[i] = item{
			SKU:      fmt.Sprintf("sku-%d", rng.IntN(5_000)),
			Quantity: 1 + rng.IntN(5),
			Cents:    100 + rng.IntN(20_000),
		}
	}
	return items
}

// checkAnswers makes sure that all routes of a workload do the same work.
func checkAnswers(ctx context.Context, a app, work []workload) error {
	return withServer(ctx, a, false, func(s *server) error {
		client := newClient(1)
		for _, w := range work {
			var want []byte
			for i, r := range w.routes {
				got, err := send(ctx, client, s.url, w.request(r))
				if err != nil {
					return err
				}
				got = bytes.TrimSpace(got)
				if i == 0 {
					want = got
				} else if !bytes.Equal(got, want) {
					return fmt.Errorf("%s: %s and %s give different answers:\n%s\n%s",
						w.name, w.routes[0].name, r.name, want, got)
				}
			}
		}
		return nil
	})
}

type cpuResult struct {
	workload string
	routes   []routeCPU
}

type routeCPU struct {
	name string
	used time.Duration
}

// compareCPU gives each route its own fresh server, so garbage left by one route
// is not cleaned up on another route's time.
func compareCPU(ctx context.Context, a app, work []workload) ([]cpuResult, error) {
	fmt.Printf("CPU time of the whole server for %d requests, one at a time\n\n", cpuRequests)
	fmt.Println("workload  route             |     total = Node.js + Go process | against route.ts")

	var results []cpuResult
	for _, w := range work {
		res := cpuResult{workload: w.name}
		for _, r := range w.routes {
			used, err := measureCPU(ctx, a, w.request(r))
			if err != nil {
				return nil, fmt.Errorf("%s in %s: %w", w.name, r.name, err)
			}
			res.routes = append(res.routes, routeCPU{r.name, used.tree})
			against := "-"
			if len(res.routes) > 1 {
				against = change(used.tree.Seconds(), res.routes[0].used.Seconds())
			}
			fmt.Printf("%-8s  %-17s | %8.2fs   %6.2fs   %9.2fs | %s\n", w.name, r.name,
				used.tree.Seconds(), used.root.Seconds(), (used.tree - used.root).Seconds(), against)
		}
		results = append(results, res)
	}
	fmt.Println()
	return results, nil
}

func measureCPU(ctx context.Context, a app, r request) (used cpuTime, err error) {
	err = withServer(ctx, a, false, func(s *server) error {
		client := newClient(1)
		repeat := func(n int) error {
			for range n {
				if _, err := send(ctx, client, s.url, r); err != nil {
					return err
				}
			}
			return nil
		}
		if err := repeat(cpuWarmup); err != nil {
			return err
		}
		before, err := readCPU(ctx, s.pid)
		if err != nil {
			return err
		}
		if err := repeat(cpuRequests); err != nil {
			return err
		}
		after, err := readCPU(ctx, s.pid)
		if err != nil {
			return err
		}
		used = cpuTime{root: after.root - before.root, tree: after.tree - before.tree}
		return nil
	})
	return used, err
}

type throughputResult struct {
	perSecond  float64
	p99        time.Duration
	cpuPerCall time.Duration
}

type throughputResults struct{ viaNode, direct throughputResult }

func compareThroughput(ctx context.Context, a app) (throughputResults, error) {
	fmt.Printf("Throughput of route.go (hello), %d connections, median of %d runs of %s\n\n", connections, runs, runTime)
	fmt.Println("server      |    req/s       p99   CPU per request")

	var res throughputResults
	var err error
	if res.viaNode, err = measureThroughput(ctx, a, false); err != nil {
		return res, fmt.Errorf("via Node.js: %w", err)
	}
	printThroughput("via Node.js", res.viaNode)
	if res.direct, err = measureThroughput(ctx, a, true); err != nil {
		return res, fmt.Errorf("direct Go: %w", err)
	}
	printThroughput("direct Go", res.direct)

	fmt.Printf("\nDirect Go: %.1fx the throughput, p99 %s, CPU per request %s\n",
		res.direct.perSecond/res.viaNode.perSecond,
		change(res.direct.p99.Seconds(), res.viaNode.p99.Seconds()),
		change(res.direct.cpuPerCall.Seconds(), res.viaNode.cpuPerCall.Seconds()))
	return res, nil
}

func printThroughput(name string, r throughputResult) {
	fmt.Printf("%-11s | %8.0f %9s %17s\n", name, r.perSecond,
		r.p99.Round(10*time.Microsecond), r.cpuPerCall.Round(time.Microsecond))
}

func measureThroughput(ctx context.Context, a app, newServer bool) (median throughputResult, err error) {
	hello := request{method: http.MethodGet, path: "/api/go/hello"}
	err = withServer(ctx, a, newServer, func(s *server) error {
		client := newClient(connections)
		// The first request starts the Go process. Until then, the new server has
		// no address for it and sends every request to Node.js.
		if _, err := send(ctx, client, s.url, hello); err != nil {
			return err
		}
		if _, err := load(ctx, client, s.url, hello, connections, warmupTime); err != nil {
			return err
		}

		var results []throughputResult
		for range runs {
			before, err := readCPU(ctx, s.pid)
			if err != nil {
				return err
			}
			l, err := load(ctx, client, s.url, hello, connections, runTime)
			if err != nil {
				return err
			}
			after, err := readCPU(ctx, s.pid)
			if err != nil {
				return err
			}
			tree := after.tree - before.tree
			node := after.root - before.root
			if newServer && node.Seconds() > maxNodeShare*tree.Seconds() {
				return fmt.Errorf("node.js used %s of %s CPU time, so requests did not go straight to route.go", node, tree)
			}
			n := len(l.latencies)
			results = append(results, throughputResult{
				perSecond:  float64(n) / l.elapsed.Seconds(),
				p99:        percentile(l.latencies, 99),
				cpuPerCall: tree / time.Duration(n),
			})
		}
		slices.SortFunc(results, func(a, b throughputResult) int {
			return int(a.perSecond - b.perSecond)
		})
		median = results[len(results)/2]
		return nil
	})
	return median, err
}

// change describes got compared with base, such as "81% less".
func change(got, base float64) string {
	if got <= base {
		return fmt.Sprintf("%.0f%% less", (1-got/base)*100)
	}
	return fmt.Sprintf("%.0f%% more", (got/base-1)*100)
}

func printVersions(ctx context.Context, web string) error {
	data, err := os.ReadFile(filepath.Join(web, "node_modules", "next", "package.json")) //nolint:gosec // fixed file name
	if err != nil {
		return err
	}
	var next struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	node, err := exec.CommandContext(ctx, "node", "--version").Output()
	if err != nil {
		return fmt.Errorf("node --version: %w", err)
	}
	fmt.Printf("%s/%s, %d CPUs, Next.js %s, Node.js %s, %s\n\n", runtime.GOOS, runtime.GOARCH,
		runtime.NumCPU(), next.Version, strings.TrimSpace(string(node)), runtime.Version())
	return nil
}

// withServer runs fn against a new server and always stops the server after.
func withServer(ctx context.Context, a app, newServer bool, fn func(*server) error) error {
	s, err := startServer(ctx, a, newServer)
	if err != nil {
		return err
	}
	return errors.Join(fn(s), s.stop())
}
