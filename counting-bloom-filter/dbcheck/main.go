// Command dbcheck checks if usernames are taken while old ones are released and
// new ones are added. It compares three ways: asking PostgreSQL every time,
// asking a plain Bloom filter first, and asking a counting Bloom filter first.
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
	"github.com/pyaethu-aung/system-design/counting-bloom-filter/countingbloom"
)

const (
	users       = 1_000_000 // in the table at any one time
	replaced    = users / 2 // released, and replaced by new names, each round
	rounds      = 4
	checks      = 10_000 // per row of the results table
	freePercent = 90     // checks for a name that is not taken
	errorRate   = 0.01

	// defaultURL matches compose.yaml. Set DATABASE_URL to use another database.
	defaultURL = "postgres://demo:demo@localhost:55433/demo?sslmode=disable" //nolint:gosec // throwaway local database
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

	s, err := newService(ctx, conn)
	if err != nil {
		return err
	}
	fmt.Printf("%d usernames. Memory: plain filter %.1f MB, counting filter %.1f MB.\n",
		users, megabytes(s.plain.Bits()), megabytes(s.counting.Bits()))
	fmt.Printf("Each round releases %d usernames and adds %d new ones.\n", replaced, replaced)
	fmt.Printf("%d checks per row, %d%% for names that are not taken. Times are per check.\n\n", checks, freePercent)

	fmt.Println("       |   DATABASE ONLY   |     PLAIN FILTER FIRST      |    COUNTING FILTER FIRST    |")
	fmt.Println("round  | queries   average | queries   average   speedup | queries   average   speedup |")
	for round := range rounds + 1 {
		if round > 0 {
			if err := s.replaceOldest(ctx); err != nil {
				return fmt.Errorf("round %d: %w", round, err)
			}
		}
		if err := s.compare(ctx, round); err != nil {
			return fmt.Errorf("round %d: %w", round, err)
		}
	}
	return nil
}

// service holds the table and the two filters that are kept in step with it.
type service struct {
	conn     *pgx.Conn
	plain    *bloom.Filter
	counting *countingbloom.Filter

	// Usernames are numbered in the order they are added. Those from oldest up
	// to oldest+users are taken, and all before oldest have been released.
	oldest int
}

// Usernames that are used at some point have even numbers and those that never
// are have odd numbers, so both kinds are spread through the database index.
func usedName(i int) string  { return fmt.Sprintf("user-%07d", 2*i) }
func neverName(i int) string { return fmt.Sprintf("user-%07d", 2*i+1) }

// newService refills the table, because the last run changed it, and then
// creates the filters.
func newService(ctx context.Context, conn *pgx.Conn) (*service, error) {
	plain, err := bloom.NewForCapacity(users, errorRate)
	if err != nil {
		return nil, err
	}
	counting, err := countingbloom.NewForCapacity(users, errorRate)
	if err != nil {
		return nil, err
	}
	s := &service{conn: conn, plain: plain, counting: counting}

	// PRIMARY KEY also creates the index that makes the database lookup fast.
	_, err = conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS counting_bloom_demo_users (username text PRIMARY KEY)`)
	if err != nil {
		return nil, fmt.Errorf("create table: %w", err)
	}
	if _, err := conn.Exec(ctx, `TRUNCATE counting_bloom_demo_users`); err != nil {
		return nil, fmt.Errorf("empty table: %w", err)
	}
	if err := s.add(ctx, 0, users); err != nil {
		return nil, err
	}
	return s, s.vacuum(ctx)
}

// add takes n new usernames, starting with number first.
func (s *service) add(ctx context.Context, first, n int) error {
	// Filters first: a name in a filter but not yet in the table costs an extra
	// query, while the other way round gives a wrong "definitely not".
	for i := range n {
		s.plain.Add(usedName(first + i))
		s.counting.Add(usedName(first + i))
	}
	rows := pgx.CopyFromSlice(n, func(i int) ([]any, error) {
		return []any{usedName(first + i)}, nil
	})
	_, err := s.conn.CopyFrom(ctx, pgx.Identifier{"counting_bloom_demo_users"}, []string{"username"}, rows)
	if err != nil {
		return fmt.Errorf("add usernames: %w", err)
	}
	return nil
}

// release deletes the given usernames and returns how many were deleted.
func (s *service) release(ctx context.Context, names []string) (int, error) {
	// Database first. RETURNING lists the rows that were really deleted, and
	// only those are safe to remove from the filter. Removing a name that was
	// not in the table could make the filter lose other names.
	rows, err := s.conn.Query(ctx,
		`DELETE FROM counting_bloom_demo_users WHERE username = ANY($1) RETURNING username`, names)
	if err != nil {
		return 0, fmt.Errorf("release usernames: %w", err)
	}
	deleted, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, fmt.Errorf("release usernames: %w", err)
	}
	for _, name := range deleted {
		s.counting.Remove(name) // the plain filter has no way to do this
	}
	return len(deleted), nil
}

// replaceOldest releases the oldest usernames and adds the same number of new
// ones.
func (s *service) replaceOldest(ctx context.Context) error {
	names := make([]string, 0, 2*replaced)
	for i := range replaced {
		// Also ask to release a name that nobody has. The table ignores it, so
		// the filter must too.
		names = append(names, usedName(s.oldest+i), neverName(s.oldest+i))
	}
	deleted, err := s.release(ctx, names)
	if err != nil {
		return err
	}
	if deleted != replaced {
		return fmt.Errorf("released %d usernames, want %d", deleted, replaced)
	}
	if err := s.add(ctx, s.oldest+users, replaced); err != nil {
		return err
	}
	s.oldest += replaced
	return s.vacuum(ctx)
}

// vacuum clears out deleted rows, so that they do not slow the database down in
// later rounds.
func (s *service) vacuum(ctx context.Context) error {
	if _, err := s.conn.Exec(ctx, `VACUUM ANALYZE counting_bloom_demo_users`); err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	return nil
}

func (s *service) compare(ctx context.Context, round int) error {
	names := s.pickNames(round)

	queries := 0
	askDatabase := func(name string) (taken bool, err error) {
		queries++
		err = s.conn.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM counting_bloom_demo_users WHERE username = $1)`, name).Scan(&taken)
		return taken, err
	}
	askFirst := func(mayContain func(string) bool) func(string) (bool, error) {
		return func(name string) (taken bool, err error) {
			if !mayContain(name) {
				return false, nil // definitely not taken, so no query is needed
			}
			return askDatabase(name)
		}
	}

	// One untimed pass loads the pages into the database's cache, so that the
	// ways measured later get no advantage. Its answers are the correct ones.
	want, _, err := measure(names, askDatabase)
	if err != nil {
		return err
	}

	fmt.Printf("%5d  |", round)
	var dbAverage time.Duration
	for _, way := range []struct {
		name    string
		isTaken func(string) (bool, error)
	}{
		{"database only", askDatabase}, // first, because the speedups compare with it
		{"plain filter", askFirst(s.plain.MayContain)},
		{"counting filter", askFirst(s.counting.MayContain)},
	} {
		queries = 0
		got, average, err := measure(names, way.isTaken)
		if err != nil {
			return err
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("%s gave a wrong answer", way.name)
		}
		fmt.Printf(" %7d %9s", queries, micros(average))
		if dbAverage == 0 {
			dbAverage = average
		} else {
			fmt.Printf(" %8.1fx", float64(dbAverage)/float64(average))
		}
		fmt.Print(" |")
	}
	fmt.Println()
	return nil
}

// pickNames returns names to check in random order. Half of those that are not
// taken were released earlier, and the others were never used. The fixed seed
// gives the same names on every run.
func (s *service) pickNames(round int) []string {
	rng := rand.New(rand.NewPCG(1, uint64(round))) //nolint:gosec // picks test data, not secrets
	const free = checks * freePercent / 100
	names := make([]string, checks)
	for i := range names {
		switch {
		case i < free/2 && s.oldest > 0: // nothing is released before round 1
			names[i] = usedName(rng.IntN(s.oldest))
		case i < free:
			names[i] = neverName(rng.IntN(s.oldest + users))
		default:
			names[i] = usedName(s.oldest + rng.IntN(users))
		}
	}
	rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	return names
}

func measure(names []string, isTaken func(string) (bool, error)) (answers []bool, average time.Duration, err error) {
	answers = make([]bool, len(names))
	start := time.Now()
	for i, name := range names {
		if answers[i], err = isTaken(name); err != nil {
			return nil, 0, fmt.Errorf("check %s: %w", name, err)
		}
	}
	return answers, time.Since(start) / time.Duration(len(names)), nil
}

func megabytes(bits uint64) float64 { return float64(bits) / 8 / 1e6 }

func micros(d time.Duration) string {
	return fmt.Sprintf("%.1fµs", float64(d.Nanoseconds())/1000)
}
