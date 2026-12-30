package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	dbImage  = "postgres:18-alpine"
	dbCPUs   = "2"
	dbMemory = "1g"
	dbURL    = "postgres://demo:demo@127.0.0.1:5432/demo?sslmode=disable" //nolint:gosec // throwaway local database

	dbOrders    = 500_000
	dbCustomers = 10_000

	trafficConnections = 256
	trafficWindows     = 5 // per rate, the results show the median window
	trafficTime        = 4 * time.Second
	trafficWarmup      = 5 * time.Second
	trafficWarmupRate  = 100

	// goodP99 is the slowest p99 that still counts as keeping up.
	goodP99 = 100 * time.Millisecond
)

// trafficRates are tried in order, until the server cannot keep up.
var trafficRates = []int{1000, 4000, 5000, 6000, 8000, 10000}

// createTables gives the same data every time.
const createTables = `
CREATE TABLE orders (
	id int GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	customer int NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE order_items (
	id int GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	order_id int NOT NULL,
	sku text NOT NULL,
	quantity int NOT NULL,
	cents int NOT NULL
);
SELECT setseed(0.5);
INSERT INTO orders (customer)
	SELECT 1 + floor(random() * %d) FROM generate_series(1, %d);
INSERT INTO order_items (order_id, sku, quantity, cents)
	SELECT o, 'sku-' || floor(random() * 5000), 1 + floor(random() * 5), 100 + floor(random() * 20000)
	FROM generate_series(1, %[2]d) o, generate_series(1, 1 + o %% 5);
ALTER TABLE order_items ADD FOREIGN KEY (order_id) REFERENCES orders;
CREATE INDEX ON orders (customer, id);
CREATE INDEX ON order_items (order_id);
`

// withDatabase runs fn while a new, filled PostgreSQL container is running. It
// shares the network of this container, so servers reach it on 127.0.0.1.
func withDatabase(ctx context.Context, fn func(container string) error) (err error) {
	self, err := os.Hostname() // the ID of this container
	if err != nil {
		return err
	}
	name := "nextjs-go-routes-db-" + self
	defer func() {
		// Set up first, because Ctrl+C can also come while the container starts.
		// Not CommandContext, which would not run after Ctrl+C.
		if out, rmErr := exec.Command("docker", "rm", "--force", "--volumes", name).CombinedOutput(); rmErr != nil { //nolint:gosec,noctx // our own container
			err = errors.Join(err, fmt.Errorf("remove the database: %w: %s", rmErr, out))
		}
	}()
	_, err = exec.CommandContext(ctx, "docker", "run", "--detach", "--rm", "--quiet", "--name", name, //nolint:gosec // fixed arguments
		"--cpus", dbCPUs, "--memory", dbMemory, "--memory-swap", dbMemory,
		"--network", "container:"+self,
		"-e", "POSTGRES_USER=demo", "-e", "POSTGRES_PASSWORD=demo",
		dbImage, "-c", "shared_buffers=256MB").Output()
	if err != nil {
		return fmt.Errorf("start the database: %w", withStderr(err))
	}
	if err := fillDatabase(ctx); err != nil {
		return fmt.Errorf("fill the database: %w", err)
	}
	return fn(name)
}

func withStderr(err error) error {
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Errorf("%w: %s", err, exit.Stderr)
	}
	return err
}

func fillDatabase(ctx context.Context) error {
	conn, err := connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, fmt.Sprintf(createTables, dbCustomers, dbOrders)); err != nil {
		return err
	}
	// Do now what the database would otherwise do during the test.
	for _, sql := range []string{"VACUUM ANALYZE", "CHECKPOINT"} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

func connect(ctx context.Context) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	for {
		conn, err := pgx.Connect(ctx, dbURL)
		if err == nil {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// compareTraffic finds how much mixed traffic each version can handle.
func compareTraffic(ctx context.Context, a app) error {
	a.env = append(a.env, "DATABASE_URL="+dbURL)
	if err := withDatabase(ctx, func(string) error { return checkDatabaseAnswers(ctx, a) }); err != nil {
		return err
	}

	fmt.Printf("PostgreSQL has %s CPUs, %s of memory and %d orders\n", dbCPUs, dbMemory, dbOrders)
	fmt.Printf("Traffic: 80%% reads, 15%% writes, 5%% reports, median of %d runs of %s, until p99 is over %s\n\n",
		trafficWindows, trafficTime, goodP99)
	fmt.Println("version          |  sent/s  done/s |     p50     p99  worst p99 | p99:  read   write  report | CPUs: app   db |  memory | errors")
	for _, v := range []struct {
		name, api string
		newServer bool
	}{
		{"route.ts", "ts", false},
		{"route.go", "go", false},
		{"route.go, direct", "go", true},
	} {
		err := withDatabase(ctx, func(id string) error { return measureTraffic(ctx, a, id, v.name, v.api, v.newServer) })
		if err != nil {
			return fmt.Errorf("%s: %w", v.name, err)
		}
	}
	return nil
}

func measureTraffic(ctx context.Context, a app, database, name, api string, newServer bool) error {
	return withServer(ctx, a, newServer, func(s *server) error {
		client := newClient(trafficConnections)
		kinds := shopTraffic(api)
		run := func(rate int, d time.Duration, seed uint64) (trafficResult, error) {
			return replay(ctx, client, s.url, planTraffic(kinds, rate, d, seed), len(kinds), trafficConnections, d)
		}
		if warmup, err := run(trafficWarmupRate, trafficWarmup, 0); err != nil {
			return err
		} else if warmup.err != nil {
			return warmup.err
		}
		for _, rate := range trafficRates {
			appBefore, dbBefore, err := trafficCPU(ctx, s, database)
			if err != nil {
				return err
			}
			start := time.Now()
			var windows []trafficResult
			failed, unsent := 0, 0
			for i := range trafficWindows {
				w, err := run(rate, trafficTime, uint64(i+1)) //nolint:gosec // small and positive
				if err != nil {
					return err
				}
				if w.err != nil && failed == 0 {
					fmt.Println("the first error:", w.err)
				}
				windows = append(windows, w)
				failed += w.failed
				unsent += w.unsent
			}
			elapsed := time.Since(start).Seconds()
			appAfter, dbAfter, err := trafficCPU(ctx, s, database)
			if err != nil {
				return err
			}
			memory, err := containerMemory(s.pid)
			if err != nil {
				return err
			}

			// Now and then everything stalls for a moment, in any version, and we did
			// not find out why. The median leaves that out, while a server that can't
			// keep up is slow in most windows. The worst window is shown as well.
			sorted := func(value func(trafficResult) float64) []float64 {
				var values []float64
				for _, w := range windows {
					values = append(values, value(w))
				}
				slices.Sort(values)
				return values
			}
			median := func(value func(trafficResult) float64) float64 { return sorted(value)[trafficWindows/2] }
			allP99 := func(w trafficResult) float64 { return millis(percentile(w.all, 99)) }
			kindP99 := func(k int) float64 {
				return median(func(w trafficResult) float64 { return millis(percentile(w.byKind[k], 99)) })
			}
			p99 := median(allP99)
			fmt.Printf("%-16s | %7d %7.0f | %5.1fms %5.1fms %8.1fms | %7.1fms %5.1fms %5.1fms | %9.2f %4.2f | %4d MB | %d failed, %d not sent\n",
				name, rate, median(trafficResult.perSecond),
				median(func(w trafficResult) float64 { return millis(percentile(w.all, 50)) }), p99, sorted(allP99)[trafficWindows-1],
				kindP99(0), kindP99(1), kindP99(2),
				(appAfter-appBefore).Seconds()/elapsed, (dbAfter-dbBefore).Seconds()/elapsed,
				memory>>20, failed, unsent)
			if p99 > millis(goodP99) || failed+unsent > 0 {
				return nil
			}
		}
		return nil
	})
}

// trafficCPU returns the CPU time used so far by the server and the database.
func trafficCPU(ctx context.Context, s *server, database string) (app, db time.Duration, err error) {
	used, err := readCPU(ctx, s.pid)
	if err != nil {
		return 0, 0, err
	}
	out, err := exec.CommandContext(ctx, "docker", "exec", database, "cat", "/sys/fs/cgroup/cpu.stat").Output() //nolint:gosec // our own container
	if err != nil {
		return 0, 0, fmt.Errorf("read the CPU time of the database: %w", withStderr(err))
	}
	micros, err := cgroupValue(string(out), "usage_usec")
	return used.tree, time.Duration(micros) * time.Microsecond, err
}

func millis(d time.Duration) float64 { return d.Seconds() * 1000 }

// containerMemory returns the memory that the programs in the container of
// process pid use, without the file cache.
func containerMemory(pid int) (int64, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/root/sys/fs/cgroup/memory.stat", pid))
	if err != nil {
		return 0, err
	}
	return cgroupValue(string(data), "anon")
}

// cgroupValue reads one line, such as "anon 4096", from a cgroup file.
func cgroupValue(stat, name string) (int64, error) {
	for line := range strings.Lines(stat) {
		if value, ok := strings.CutPrefix(line, name+" "); ok {
			return strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		}
	}
	return 0, fmt.Errorf("the cgroup file has no %s line", name)
}

// checkDatabaseAnswers makes sure that both languages do the same work.
func checkDatabaseAnswers(ctx context.Context, a app) error {
	both := func(path string) []route {
		return []route{{"route.ts", "/api/ts/db/" + path}, {"route.go", "/api/go/db/" + path}}
	}
	reads := []workload{
		{name: "read", method: http.MethodGet, query: "?customer=7", routes: both("orders")},
		{name: "report", method: http.MethodGet, routes: both("report")},
	}
	if err := checkAnswers(ctx, a, reads); err != nil {
		return err
	}

	// Each language adds the same order, and both must then be stored the same.
	return withServer(ctx, a, false, func(s *server) error {
		client := newClient(1)
		body, err := json.Marshal(newOrder{7, []item{{"sku-1", 2, 300}, {"sku-2", 1, 50}}})
		if err != nil {
			return err
		}
		for _, r := range both("orders") {
			if _, err := send(ctx, client, s.url, request{http.MethodPost, r.path, body}); err != nil {
				return err
			}
		}
		data, err := send(ctx, client, s.url, request{method: http.MethodGet, path: "/api/go/db/orders?customer=7"})
		if err != nil {
			return err
		}
		var latest []struct{ Items, Cents int }
		if err := json.Unmarshal(data, &latest); err != nil {
			return err
		}
		if len(latest) < 2 || latest[0] != latest[1] || latest[0].Items != 2 || latest[0].Cents != 650 {
			return fmt.Errorf("the added orders are not the same: %s", bytes.TrimSpace(data))
		}
		return nil
	})
}
