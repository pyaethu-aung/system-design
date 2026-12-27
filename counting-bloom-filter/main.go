// Command counting-bloom-filter walks through a counting Bloom filter with 12
// counters step by step, then compares a real one with a plain Bloom filter
// while usernames come and go.
package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/pyaethu-aung/system-design/bloom-filter/bloom"
	"github.com/pyaethu-aung/system-design/counting-bloom-filter/countingbloom"
)

func main() {
	walkthrough()
	if err := measure(); err != nil {
		log.Fatal(err)
	}
}

// tinyFilter is the 12-bit array from the Bloom filter sample, with a counter in
// place of each bit.
type tinyFilter [12]int

// positions are chosen by hand so that every case shows up in 12 counters. A
// real filter gets them from hash functions; see the countingbloom package.
var positions = map[string][3]int{
	"alice": {2, 5, 9},
	"dave":  {0, 5, 7},
	"carol": {2, 7, 9},
}

func (t *tinyFilter) change(name string, by int) {
	for _, p := range positions[name] {
		t[p] += by
	}
}

// lookup returns the first of the name's counters that is 0, or found = true if
// none of them are.
func (t *tinyFilter) lookup(name string) (zeroCounter int, found bool) {
	for _, p := range positions[name] {
		if t[p] == 0 {
			return p, false
		}
	}
	return 0, true
}

func (t *tinyFilter) String() string {
	var b strings.Builder
	for _, count := range t {
		if count == 0 {
			b.WriteString("  .")
		} else {
			fmt.Fprintf(&b, "%3d", count)
		}
	}
	return b.String()
}

func walkthrough() {
	var t tinyFilter

	fmt.Println("PART 1: 12 counters, 3 hashes (positions chosen by hand for illustration)")
	fmt.Println()
	fmt.Println("                 0  1  2  3  4  5  6  7  8  9 10 11")
	show := func(step string) { fmt.Printf("%-15s%s\n", step, &t) }
	answer := func(name, ifFound string) {
		if counter, found := t.lookup(name); found {
			fmt.Printf("lookup %-6s %v  none are 0 -> %s\n", name, positions[name], ifFound)
		} else {
			fmt.Printf("lookup %-6s %v  counter %d is 0 -> DEFINITELY NOT there\n", name, positions[name], counter)
		}
	}

	show("empty")
	t.change("alice", +1)
	show("add alice")
	t.change("dave", +1)
	show("add dave")
	fmt.Println()

	fmt.Println("Removing works: alice and dave share counter 5, so it goes from 2 to 1, not to 0.")
	t.change("alice", -1)
	show("remove alice")
	answer("alice", "PROBABLY there")
	answer("dave", "PROBABLY there (it is)")
	fmt.Println()

	fmt.Println("But only remove names that were added. Put alice back, and look up carol:")
	t.change("alice", +1)
	show("add alice")
	answer("carol", "PROBABLY there, but carol was never added: FALSE POSITIVE")
	t.change("carol", -1)
	show("remove carol")
	answer("alice", "PROBABLY there")
	answer("dave", "PROBABLY there")
	fmt.Println("alice and dave were added, so both answers are now wrong.")
	fmt.Println()
}

func measure() error {
	const (
		names     = 100_000 // in the set at any one time
		lookups   = 1_000_000
		rounds    = 5
		errorRate = 0.01
	)

	plain, err := bloom.NewForCapacity(names, errorRate)
	if err != nil {
		return err
	}
	counting, err := countingbloom.NewForCapacity(names, errorRate)
	if err != nil {
		return err
	}

	fmt.Printf("PART 2: %d usernames at a time, all replaced by new ones each round\n\n", names)
	fmt.Printf("Memory: plain %.0f KB, counting %.0f KB. Target errors: %.0f%%, %d lookups of missing names.\n\n",
		kilobytes(plain.Bits()), kilobytes(counting.Bits()), errorRate*100, lookups)
	fmt.Println("names replaced   plain errors   counting errors")

	username := func(round, i int) string { return fmt.Sprintf("user-%d-%d", round, i) }
	for round := range rounds + 1 {
		for i := range names {
			if round > 0 {
				// The plain filter has no way to do this.
				counting.Remove(username(round-1, i))
			}
			plain.Add(username(round, i))
			counting.Add(username(round, i))
		}

		for i := range names {
			if name := username(round, i); !counting.MayContain(name) {
				return fmt.Errorf("%s was added but is not found", name)
			}
		}
		plainWrong, countingWrong := 0, 0
		for i := range lookups {
			name := fmt.Sprintf("missing-%d", i)
			if plain.MayContain(name) {
				plainWrong++
			}
			if counting.MayContain(name) {
				countingWrong++
			}
		}
		fmt.Printf("%8d times  %12.2f%%  %15.2f%%\n", round,
			float64(plainWrong)/lookups*100, float64(countingWrong)/lookups*100)
	}
	return nil
}

func kilobytes(bits uint64) float64 { return float64(bits) / 8 / 1000 }
