// Command dbcheck compares two ways to check if a username is taken: asking
// PostgreSQL every time, and asking a Bloom filter first.
package main

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pyaethu-aung/system-design/bloom-filter/bloom"
)

const (
	users     = 1_000_000
	checks    = 10_000 // per row of the results table
	errorRate = 0.01

	// defaultURL matches compose.yaml. Set DATABASE_URL to use another database.
	defaultURL = "postgres://demo:demo@localhost:55432/demo?sslmode=disable" //nolint:gosec // throwaway local database
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = defaultURL
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("connect (is the database running? see the README): %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	if err := prepareTable(ctx, conn); err != nil {
		return fmt.Errorf("prepare table: %w", err)
	}

	start := time.Now()
	filter, err := buildFilter(ctx, conn)
	if err != nil {
		return fmt.Errorf("build filter: %w", err)
	}
	fmt.Printf("Filter: %d usernames, %.1f MB, built from the database in %v\n\n",
		users, float64(filter.Bits())/8/1e6, time.Since(start).Round(time.Millisecond))

	fmt.Printf("%d checks per row, one at a time. Times are per check.\n\n", checks)
	fmt.Println("           |     DATABASE ONLY           |      FILTER FIRST           |")
	fmt.Println("not taken  | queries   average       p99 | queries   average       p99 | speedup")
	for _, percent := range []int{0, 50, 90, 99} {
		if err := compare(ctx, conn, filter, percent); err != nil {
			return err
		}
	}
	return nil
}

// Taken usernames have even numbers and free ones have odd numbers, so both
// kinds are spread evenly through the database index.
func takenName(i int) string { return fmt.Sprintf("user-%07d", 2*i) }
func freeName(i int) string  { return fmt.Sprintf("user-%07d", 2*i+1) }

// prepareTable fills the table on the first run and reuses it after that.
func prepareTable(ctx context.Context, conn *pgx.Conn) error {
	// PRIMARY KEY also creates the index that makes the database lookup fast.
	_, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS bloom_demo_users (username text PRIMARY KEY)`)
	if err != nil {
		return err
	}
	var count int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM bloom_demo_users`).Scan(&count); err != nil {
		return err
	}
	if count == users {
		return nil
	}

	fmt.Printf("Loading %d usernames (first run only)...\n", users)
	if _, err := conn.Exec(ctx, `TRUNCATE bloom_demo_users`); err != nil {
		return err
	}
	rows := pgx.CopyFromSlice(users, func(i int) ([]any, error) {
		return []any{takenName(i)}, nil
	})
	if _, err := conn.CopyFrom(ctx, pgx.Identifier{"bloom_demo_users"}, []string{"username"}, rows); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `VACUUM ANALYZE bloom_demo_users`)
	return err
}

// buildFilter adds every username in the table to a new filter, as a service
// would do when it starts.
func buildFilter(ctx context.Context, conn *pgx.Conn) (*bloom.Filter, error) {
	filter, err := bloom.NewForCapacity(users, errorRate)
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, `SELECT username FROM bloom_demo_users`)
	if err != nil {
		return nil, err
	}
	var name string
	_, err = pgx.ForEachRow(rows, []any{&name}, func() error {
		filter.Add(name)
		return nil
	})
	return filter, err
}

func compare(ctx context.Context, conn *pgx.Conn, filter *bloom.Filter, freePercent int) error {
	names := pickNames(freePercent)

	queries := 0
	askDatabase := func(name string) (taken bool, err error) {
		queries++
		err = conn.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM bloom_demo_users WHERE username = $1)`, name).Scan(&taken)
		return taken, err
	}
	askFilterFirst := func(name string) (taken bool, err error) {
		if !filter.MayContain(name) {
			return false, nil // definitely not taken, so no query is needed
		}
		return askDatabase(name)
	}

	// One untimed pass loads the pages into the database's cache, so that
	// whichever way is measured second gets no advantage.
	if _, err := measure(names, askDatabase); err != nil {
		return err
	}

	queries = 0
	db, err := measure(names, askDatabase)
	if err != nil {
		return err
	}
	dbQueries := queries

	queries = 0
	filtered, err := measure(names, askFilterFirst)
	if err != nil {
		return err
	}
	if !slices.Equal(db.answers, filtered.answers) {
		return fmt.Errorf("the two ways gave different answers at %d%% not taken", freePercent)
	}

	fmt.Printf("%8d%%  | %7d %9s %9s | %7d %9s %9s | %6.1fx\n", freePercent,
		dbQueries, micros(db.average()), micros(db.p99()),
		queries, micros(filtered.average()), micros(filtered.p99()),
		float64(db.total)/float64(filtered.total))
	return nil
}

// pickNames returns names to check in random order. The fixed seed gives the
// same names on every run.
func pickNames(freePercent int) []string {
	rng := rand.New(rand.NewPCG(1, uint64(freePercent))) //nolint:gosec // picks test data, not secrets
	free := checks * freePercent / 100
	names := make([]string, checks)
	for i := range names {
		if i < free {
			names[i] = freeName(rng.IntN(users))
		} else {
			names[i] = takenName(rng.IntN(users))
		}
	}
	rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	return names
}

type result struct {
	answers []bool
	times   []time.Duration
	total   time.Duration
}

func (r result) average() time.Duration { return r.total / time.Duration(len(r.times)) }

// p99 is the time that 99% of checks stayed within.
func (r result) p99() time.Duration {
	sorted := slices.Sorted(slices.Values(r.times))
	return sorted[len(sorted)*99/100-1]
}

func measure(names []string, isTaken func(string) (bool, error)) (result, error) {
	r := result{
		answers: make([]bool, len(names)),
		times:   make([]time.Duration, len(names)),
	}
	for i, name := range names {
		start := time.Now()
		taken, err := isTaken(name)
		if err != nil {
			return result{}, fmt.Errorf("check %s: %w", name, err)
		}
		r.times[i] = time.Since(start)
		r.total += r.times[i]
		r.answers[i] = taken
	}
	return r, nil
}

func micros(d time.Duration) string {
	return fmt.Sprintf("%.1fµs", float64(d.Nanoseconds())/1000)
}
