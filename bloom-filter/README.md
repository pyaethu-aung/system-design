# Bloom filter

A small bit array that tells you whether an item is **definitely not** in a set, or **probably** in it.

## In simple terms

Imagine a café with a row of 12 light switches on the wall, all off. Every customer has their own 3 switches, always the same ones.

- **When a customer visits,** they turn their 3 switches on. A switch that is already on stays on.
- **To check if someone has visited,** look at their 3 switches.
  - If any of them is off, they have **definitely not** visited. They would have turned it on.
  - If all 3 are on, they have **probably** visited. Other customers might have turned on those same switches.

The wall never stores a name, so it stays small however long the names are. The price is that a "yes" is sometimes wrong. A "no" never is.

It also shows why you can't remove someone: turning their switches off could turn off a switch that another customer needs.

In a real Bloom filter, the switches are bits, and hash functions pick which ones belong to each name.

The next four steps follow the same café. The [Implementation](#implementation) section shows the code for each one.

### Step 1: How big should the wall be?

Before putting up the wall, the café answers two questions: how many customers do we expect, and how often is a wrong "yes" acceptable? The answers decide two things.

| | Too few | Too many |
|---|---|---|
| **Switches on the wall** | Nearly all end up on, so everyone looks like a past visitor | Few mistakes, but the wall takes more space than it needs |
| **Switches per customer** | Easy for other customers to cover them all by chance | Each visit turns on so many that the wall fills up |

The best balance leaves about **half the switches on**. Then checking someone who never visited is like flipping coins: each of their switches is on about half the time, and a wrong "yes" needs every flip to be heads.

- 3 switches each: 3 heads in a row, about 1 in 8
- 7 switches each: 7 heads in a row, about 1 in 128, or a little under 1%

For 100,000 customers and 1% wrong answers, the café needs about 960,000 switches, with 7 per customer. That sounds like a lot, but it's only 120 KB of memory.

### Step 2: How do we store the switches?

A switch is only on or off, so it needs one bit. But the smallest thing Go can store by itself is a byte, which is 8 bits. Using a whole byte per switch wastes 7 of them.

So we pack the switches into boxes, with **64 switches in each box**. To find switch 70:

| Question | Do this | Answer |
|---|---|---|
| Which box? | 70 divided by 64 | Box **1** |
| Which switch in that box? | What is left over | Switch **6** |

Boxes and switches are both counted from 0, so box 0 holds switches 0 to 63, and box 1 starts at switch 64.

### Step 3: Which switches belong to a customer?

Emma needs 3 of the 12 switches. We could pick them at random and write them down, but then we would have to store every name, which is what we want to avoid. We need to *work out* her switches from her name and get the same answer every time.

A **hash** does this. It's a machine: put a name in, and a big, random-looking number comes out. The same name always gives the same number.

One number gives only one switch, and we need 3. Using 3 machines would be 3 times the work. Instead, we use one machine once and cut its long result into two numbers. Say Emma gets these (made up and small, to keep it easy):

- **Start = 7**
- **Jump = 3**

Now picture the 12 switches in a circle, like a clock numbered 0 to 11:

| Do this | Switch |
|---|---|
| Start at 7 | **7** |
| Jump 3 forward | **10** |
| Jump 3 forward: 11, 0, 1 | **1** |

Emma's switches are **7, 10 and 1**. Two numbers gave us 3 switches, and could give us 7 the same way: just keep jumping.

### Step 4: How do we add and check customers?

**Adding** means working out the customer's switches and turning them on:

| Customer | Start | Jump | Turn on |
|---|---|---|---|
| Emma | 7 | 3 | 7, 10, 1 |
| Leo | 4 | 5 | 4, 9, 2 |

Six of the 12 switches are now on: 1, 2, 4, 7, 9 and 10.

**Checking** means working out the switches again and looking at them. We stop at the first one that is off:

| Customer | Switches | What we see | Answer |
|---|---|---|---|
| Emma | 7, 10, 1 | All on | **Probably** visited (true) |
| Max | 10, 3, 8 | 10 is on, 3 is off, stop | **Definitely not** |
| Zoe | 1, 4, 7 | All on | **Probably** visited (wrong!) |

Zoe never came. Emma turned on 1 and 7, and Leo turned on 4. That is a false positive.

However many customers have visited, a check never looks at more than 3 switches, so it stays fast.

## Problem

You have millions of users, and someone types a username at sign-up. Is it taken? Asking the database every time is slow, and keeping every username in memory is expensive.

A Bloom filter answers most of these checks from a small amount of memory. Only a "probably" needs the database.

## How it works

Start with an array of `m` bits, all 0, and `k` hash functions.

- **Add:** hash the name `k` times to get `k` positions, and set those bits to 1.
- **Look up:** check the same `k` positions.
  - Any bit is 0 → the name is **definitely not** there. Adding it would have set that bit.
  - All bits are 1 → the name is **probably** there. Other names may have set those bits, which is a **false positive**.

With 12 bits and 3 hashes:

```
                 0  1  2  3  4  5  6  7  8  9 10 11
add alice        .  .  1  .  .  1  .  .  .  1  .  .
add dave         1  .  1  .  .  1  .  1  .  1  .  .

lookup bob    [3 5 9]  bit 3 is 0 -> definitely not there
lookup carol  [2 7 9]  all 1      -> probably there, but never added
```

## Implementation

| File | What it does |
|---|---|
| [`bloom/bloom.go`](bloom/bloom.go) | The filter, using only the standard library |
| [`bloom/bloom_test.go`](bloom/bloom_test.go) | Tests and benchmarks |
| [`main.go`](main.go) | The demo |
| [`dbcheck/main.go`](dbcheck/main.go) | Compares the filter with asking a database every time |

```go
f, err := bloom.NewForCapacity(100_000, 0.01) // 100,000 names, 1% false positives
if err != nil {
	return err
}
f.Add("alice")
f.MayContain("alice") // true: probably there
f.MayContain("bob")   // false means definitely not there; true would be a false positive
```

Each part below is the code for the same step in [In simple terms](#in-simple-terms).

### 1. Choosing the size

`NewForCapacity(n, p)` takes the number of names `n` and the accepted error rate `p`, and works out the number of bits `m` and the bits per name `k`:

```
m = -n * ln(p) / ln(2)^2
k = (m / n) * ln(2)
```

For 100,000 names at 1%, `m` is 958,506 bits (about 9.6 per name, 120 KB) and `k` is 6.6, rounded to 7. Use `New(m, k)` to set both yourself.

### 2. Storing the bits

The boxes are a `[]uint64`. The code calls each box a *word*, and `wordBits` is 64:

```go
f.words[pos/wordBits] |= 1 << (pos % wordBits)          // turn the bit on
f.words[pos/wordBits] & (1 << (pos % wordBits)) == 0    // is the bit off?
```

`1 << 6` is a number where only bit 6 is on. `|=` turns that bit on and leaves the other 63 alone. `&` looks at only that bit.

### 3. Getting k positions from one hash

The filter hashes the name once with SHA-256 and takes two 64-bit numbers from the result: `h1` is the start and `h2` is the jump. This is called *double hashing*:

```
position(i) = (h1 + i*h2) % m    // i = 0, 1, ..., k-1
```

`i` is the number of jumps so far, and `% m` goes around the circle. Emma's last switch is `(7 + 2*3) % 12`, which is `13 % 12 = 1`.

A jump of 0 would never leave the start, so the code always makes `h2` odd.

### 4. Adding and looking up

`Add` turns on the bit at each position. `MayContain` checks the same positions and returns `false` at the first bit that is off. Both take at most `k` steps, however many names are stored.

The method is called `MayContain`, not `Contains`, as a reminder that `true` can be wrong.

### What the tests check

Added names are always found, an empty filter finds nothing, the sizes match the formulas, and the measured error rate stays close to the target.

### Left out to keep it small

The filter isn't safe for concurrent use, and it can't be saved to disk or merged with another filter.

## Run it

From the repo root:

```bash
go run ./bloom-filter
go test ./bloom-filter/...
go test -bench . ./bloom-filter/bloom
```

The demo prints the 12-bit example step by step, using positions chosen by hand, then measures a real filter.

## Compare with a database

This demo checks usernames against PostgreSQL in two ways:

- **Database only:** every check is a query.
- **Filter first:** ask the filter. "Definitely not" stops there, and only "probably" becomes a query.

You need Docker. From the repo root:

```bash
docker compose -f bloom-filter/dbcheck/compose.yaml up -d --wait
go run ./bloom-filter/dbcheck
docker compose -f bloom-filter/dbcheck/compose.yaml down -v   # clean up
```

One run on an Apple M5 laptop, with 1 million usernames, 10,000 checks per row and a 1% error rate:

| Names not taken | Queries, database only | Queries, filter first | Average, database only | Average, filter first | Speedup |
|---|---|---|---|---|---|
| 0% | 10,000 | 10,000 | 170.8 µs | 169.2 µs | 1.0x |
| 50% | 10,000 | 5,047 | 166.9 µs | 85.9 µs | 1.9x |
| 90% | 10,000 | 1,093 | 166.2 µs | 18.8 µs | 8.8x |
| 99% | 10,000 | 201 | 170.5 µs | 3.4 µs | 49.8x |

**What it shows**

- The filter doesn't make the database faster. It saves time by **skipping queries**.
- The gain depends on how many names are not taken. If every name is taken, the filter doesn't help at all.
- The slowest checks barely improve, because a "probably" still needs a query. The demo prints this as p99, the time that 99% of checks stay within.
- The cost is 1.2 MB of memory, and under 0.2 seconds to build the filter from the database.

Your times will differ, but the query counts will be the same. Here the database is on the same machine. Across a network, each skipped query usually saves more time.

**Is it a fair test?** The username column is indexed, both ways check the same names in the same order, and an untimed pass warms up the database first. The program stops with an error if the two ways ever give different answers.

**In a real service,** add each new username to the filter when it is saved, or the filter will wrongly say "definitely not". Keep a unique constraint in the database too, because two people can ask for the same name at the same moment.

## Trade-offs

**Memory against errors.** Fewer false positives cost more bits. The size of the names doesn't matter, only how many there are. The demo measures this with 100,000 usernames:

| Target error rate | Measured | Bits per name | Hashes | Memory |
|---|---|---|---|---|
| 10% | 10.05% | 4.8 | 3 | 60 KB |
| 1% | 1.00% | 9.6 | 7 | 120 KB |
| 0.1% | 0.09% | 14.4 | 10 | 180 KB |

**No deletes.** Names share bits. In the example, clearing alice's bits also clears bit 5, so dave looks missing even though that name was added. A [counting Bloom filter](../counting-bloom-filter/) supports deletes by using a small counter in place of each bit, which takes more memory.

**Fixed size.** If you add more items than you planned for, the error rate climbs. You then have to build a bigger filter from the original data.

**Hashing.** This sample uses SHA-256 because it is in Go's standard library and gives the same result on every run. Production filters usually choose a faster, non-cryptographic hash such as MurmurHash or xxHash.

## When to use it

- **Good fit:** most lookups are for items that aren't there, the real lookup is expensive, and an occasional extra lookup is fine.
- **Poor fit:** you need exact answers with no second check, you need to delete or list items, or the set is small enough for a normal hash set.

## Used in the real world

Cassandra, HBase and RocksDB use Bloom filters to skip disk reads for keys that a file doesn't contain.

## Video and blog

- Video: –
- Blog: –

## References

- B. H. Bloom, "Space/Time Trade-offs in Hash Coding with Allowable Errors", *Communications of the ACM* 13(7), 1970
- A. Kirsch and M. Mitzenmacher, "Less Hashing, Same Performance: Building a Better Bloom Filter", 2006 (the double hashing used here)
- [Bloom filter on Wikipedia](https://en.wikipedia.org/wiki/Bloom_filter)
- [RocksDB Bloom Filter](https://github.com/facebook/rocksdb/wiki/RocksDB-Bloom-Filter)
