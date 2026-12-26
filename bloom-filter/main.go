// Command bloom-filter walks through a 12-bit Bloom filter step by step, then
// measures a real one holding 100,000 usernames.
package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/pyaethu-aung/system-design/bloom-filter/bloom"
)

func main() {
	walkthrough()
	if err := measure(); err != nil {
		log.Fatal(err)
	}
}

// tinyFilter is the 12-bit array from the video.
type tinyFilter [12]bool

// positions are chosen by hand so that every case shows up in 12 bits. A real
// filter gets them from hash functions; see the bloom package.
var positions = map[string][3]int{
	"alice": {2, 5, 9},
	"dave":  {0, 5, 7},
	"bob":   {3, 5, 9},
	"carol": {2, 7, 9},
}

func (t *tinyFilter) set(name string, value bool) {
	for _, p := range positions[name] {
		t[p] = value
	}
}

// lookup returns the first of the name's bits that is 0, or found = true if all
// of them are 1.
func (t *tinyFilter) lookup(name string) (zeroBit int, found bool) {
	for _, p := range positions[name] {
		if !t[p] {
			return p, false
		}
	}
	return 0, true
}

func (t *tinyFilter) String() string {
	var b strings.Builder
	for _, set := range t {
		if set {
			b.WriteString("  1")
		} else {
			b.WriteString("  .")
		}
	}
	return b.String()
}

func walkthrough() {
	var t tinyFilter

	fmt.Println("PART 1: 12 bits, 3 hashes (bit positions chosen by hand for illustration)")
	fmt.Println()
	fmt.Println("                 0  1  2  3  4  5  6  7  8  9 10 11")
	show := func(step string) { fmt.Printf("%-15s%s\n", step, &t) }
	answer := func(name, ifFound string) {
		if bit, found := t.lookup(name); found {
			fmt.Printf("lookup %-6s %v  all 1  -> %s\n", name, positions[name], ifFound)
		} else {
			fmt.Printf("lookup %-6s %v  bit %d is 0 -> DEFINITELY NOT there\n", name, positions[name], bit)
		}
	}

	show("empty")
	t.set("alice", true)
	show("add alice")
	t.set("dave", true)
	show("add dave")
	fmt.Println()

	answer("alice", "PROBABLY there (it is)")
	answer("bob", "PROBABLY there")
	answer("carol", "PROBABLY there, but carol was never added: FALSE POSITIVE")
	fmt.Println()

	fmt.Println("Why you can't remove a name: alice and dave share bit 5.")
	t.set("alice", false)
	show("clear alice")
	answer("dave", "PROBABLY there")
	fmt.Println("dave was added, so that answer is now wrong.")
	fmt.Println()
}

func measure() error {
	const names, lookups = 100_000, 1_000_000

	fmt.Printf("PART 2: a real filter with %d usernames, %d lookups of missing names\n\n", names, lookups)
	fmt.Println("target errors   measured   bits/name   hashes   memory")
	for _, p := range []float64{0.1, 0.01, 0.001} {
		f, err := bloom.NewForCapacity(names, p)
		if err != nil {
			return err
		}
		for i := range names {
			f.Add(fmt.Sprintf("user-%d", i))
		}
		wrong := 0
		for i := range lookups {
			if f.MayContain(fmt.Sprintf("missing-%d", i)) {
				wrong++
			}
		}
		fmt.Printf("%12.1f%%  %8.2f%%  %10.1f  %7d  %4.0f KB\n",
			p*100,
			float64(wrong)/lookups*100,
			float64(f.Bits())/names,
			f.Hashes(),
			float64(f.Bits())/8/1000)
	}
	return nil
}
