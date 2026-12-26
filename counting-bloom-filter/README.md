# Counting Bloom filter

A [Bloom filter](../bloom-filter/) that can also **remove** items, because it keeps a small counter in place of each bit.

## In simple terms

The [Bloom filter sample](../bloom-filter/#in-simple-terms) has a café with 12 light switches on the wall. Every customer has their own 3 switches and turns them on when they visit. Nobody can ever be removed, because turning a switch off could affect another customer who shares it.

Now the café wants to know who is **inside right now**, so people must be able to leave. It replaces each switch with a counter that starts at 0.

- **When a customer arrives,** they add 1 to each of their 3 counters.
- **When they leave,** they subtract 1 from the same 3 counters.
- **To check if someone is inside,** look at their 3 counters.
  - If any of them is 0, they are **definitely not** inside.
  - If none of them are 0, they are **probably** inside. Other customers might have raised those same counters.

A switch only remembers that *someone* used it. A counter remembers *how many*, so one person can leave without erasing the others.

### Arriving and leaving

Emma's counters are 7, 10 and 1. Mia's are 4, 7 and 10, so they share 7 and 10.

| What happens | Counter 1 | Counter 4 | Counter 7 | Counter 10 |
|---|---|---|---|---|
| Emma arrives | 1 | 0 | 1 | 1 |
| Mia arrives | 1 | 1 | **2** | **2** |
| Emma leaves | 0 | 1 | **1** | **1** |

Now check them both:

- **Mia:** 4, 7 and 10 are all above 0, so Mia is **probably** inside. That's right.
- **Emma:** 7 and 10 are above 0, but 1 is 0, so Emma is **definitely not** inside. That's right too.

With switches, Emma would have turned off 7 and 10, and Mia would have disappeared.

### The one rule: only people who arrived may leave

Go back to when Emma and Mia are both inside. Zoe's counters are 1, 4 and 7. None are 0, so Zoe looks like a customer who is inside, but never came. That is a false positive.

If the café signs Zoe out anyway, counters 1 and 4 drop to 0. Emma needs 1 and Mia needs 4, so both now look like they are **not** inside. One wrong removal broke the promise that a "no" is always right.

The filter can't catch this mistake, because it can't tell Zoe from a real visitor. The café has to know from somewhere else, such as its list of bookings, that a person really arrived.

## Problem

A plain Bloom filter can't forget. If items come and go, such as active sessions, cached pages or usernames that get released, the old ones keep their bits on forever. The filter fills up, and more and more answers are a wrong "probably".

You could rebuild the filter from the original data every so often. A counting Bloom filter avoids that by removing items as they go.

## How it works

Start with an array of `m` counters, all 0, and `k` hash functions.

- **Add:** hash the name to get `k` positions, and add 1 to each counter.
- **Remove:** find the same `k` positions, and subtract 1 from each counter.
- **Look up:** check the same `k` positions.
  - Any counter is 0 → the name is **definitely not** there.
  - No counter is 0 → the name is **probably** there.

With 12 counters and 3 hashes:

```
                 0  1  2  3  4  5  6  7  8  9 10 11
add alice        .  .  1  .  .  1  .  .  .  1  .  .
add dave         1  .  1  .  .  2  .  1  .  1  .  .
remove alice     1  .  .  .  .  1  .  1  .  .  .  .

lookup alice  [2 5 9]  counter 2 is 0 -> definitely not there
lookup dave   [0 5 7]  none are 0     -> probably there
```

Alice and dave share counter 5. It goes down to 1, not 0, so dave is still found.

## Implementation

| File | What it does |
|---|---|
| [`countingbloom/countingbloom.go`](countingbloom/countingbloom.go) | The filter, using only the standard library |
| [`countingbloom/countingbloom_test.go`](countingbloom/countingbloom_test.go) | Tests and benchmarks |
| [`main.go`](main.go) | The demo, which also uses the plain filter from [`bloom-filter`](../bloom-filter/) |
| [`dbcheck/main.go`](dbcheck/main.go) | Keeps the filter in step with a database while names are added and released |

```go
f, err := countingbloom.NewForCapacity(100_000, 0.01) // 100,000 names at a time, 1% false positives
if err != nil {
	return err
}
f.Add("alice")
f.MayContain("alice") // true: probably there
f.Remove("alice")     // true: the counts were taken away
f.MayContain("alice") // false: definitely not there
```

Choosing the size and getting `k` positions from one hash work exactly as in the plain filter. See [its README](../bloom-filter/#implementation) for both. The parts below are what changes.

### 1. Storing the counters

Each counter has 4 bits, so it can hold 0 to 15. A `uint64` has room for 16 of them. To find counter 70:

| Question | Do this | Answer |
|---|---|---|
| Which word? | 70 divided by 16 | Word **4** |
| Which counter in that word? | What is left over | Counter **6** |
| Where does it start? | 6 times 4 bits | Bit **24** |

```go
f.words[pos/16] >> (pos % 16 * 4) & 15    // read the counter
f.words[pos/16] += 1 << (pos % 16 * 4)    // add 1 to it
```

The code uses named constants in place of 16, 4 and 15.

### 2. When a counter is full

Adding 1 to a counter that is already 15 would wrap it to 0 and spill into its neighbor. So a full counter **stays at 15 forever**, for adds and for removes.

After that, the filter no longer knows its true count. If `Remove` lowered it, it could reach 0 while a name still needs it, which would give a wrong "definitely not". Leaving it at 15 can only cause an extra "probably", which is the safe mistake.

This is very rare. In a filter of the recommended size, the average counter is about 0.7, and the chance that a given counter would reach 16 is less than 1 in a quadrillion (10¹⁵). In practice, it happens when the same name is added many times.

### 3. Removing

`Remove` first checks that the name might be there. If it definitely isn't, it returns `false` and changes nothing. That catches some mistakes, but not a false positive like Zoe.

Adding a name twice counts it twice, so it must also be removed twice.

### What the tests check

Added names are always found, removing names keeps the others, removing everything brings all counters back to 0, a full counter never moves or touches its neighbors, and the measured error rate stays close to the target after every name has been replaced.

### Left out to keep it small

The filter isn't safe for concurrent use, and it can't be saved to disk or merged with another filter.

## Run it

From the repo root:

```bash
go run ./counting-bloom-filter
go test ./counting-bloom-filter/...
go test -bench . ./counting-bloom-filter/countingbloom
```

The demo prints the 12-counter example step by step, using positions chosen by hand, then compares a real filter with a plain one.

## Compare with a plain Bloom filter

The demo keeps 100,000 usernames in both filters, each sized for 1% errors. In every round, all the names leave and 100,000 new ones arrive. The counting filter removes the old names. The plain filter can't, so it only adds the new ones.

| Names replaced | Errors, plain filter | Errors, counting filter |
|---|---|---|
| 0 times | 1.01% | 1.01% |
| 1 time | 15.64% | 0.99% |
| 2 times | 43.40% | 1.00% |
| 3 times | 67.89% | 0.98% |
| 4 times | 83.17% | 1.00% |
| 5 times | 91.67% | 1.03% |

**What it shows**

- With nothing removed, both filters make the same mistakes. Counters don't make the answers better.
- The plain filter soon says "probably" to almost everything, which makes it useless.
- The counting filter stays at its target, because only the names inside it take up space.
- The cost is memory: 479 KB against 120 KB.

The results are the same on every run.

## Compare with a database

This demo checks if usernames are taken in PostgreSQL, while old usernames are released and new ones are added. It checks in three ways:

- **Database only:** every check is a query.
- **Plain filter first:** ask a plain Bloom filter, and query only on a "probably". It can't remove released names.
- **Counting filter first:** the same, but released names are removed from the filter.

You need Docker. From the repo root:

```bash
docker compose -f counting-bloom-filter/dbcheck/compose.yaml up -d --wait
go run ./counting-bloom-filter/dbcheck
docker compose -f counting-bloom-filter/dbcheck/compose.yaml down -v   # clean up
```

It takes about 30 seconds. The table always holds 1 million usernames, and each round releases the oldest 500,000 and adds 500,000 new ones. One run on an Apple M5 laptop, with 10,000 checks per row, 90% of them for names that are not taken, and a 1% error rate:

| Round | Database only | Plain filter first | Speedup | Counting filter first | Speedup |
|---|---|---|---|---|---|
| 0 | 10,000 queries, 171.4 µs | 1,097 queries, 18.6 µs | 9.2x | 1,097 queries, 18.8 µs | 9.1x |
| 1 | 10,000 queries, 170.5 µs | 5,757 queries, 99.1 µs | 1.7x | 1,087 queries, 18.8 µs | 9.1x |
| 2 | 10,000 queries, 170.1 µs | 6,255 queries, 105.6 µs | 1.6x | 1,092 queries, 19.1 µs | 8.9x |
| 3 | 10,000 queries, 170.0 µs | 6,791 queries, 117.3 µs | 1.4x | 1,092 queries, 19.1 µs | 8.9x |
| 4 | 10,000 queries, 171.2 µs | 7,460 queries, 129.2 µs | 1.3x | 1,103 queries, 19.2 µs | 8.9x |

Times are the average per check, and each speedup is against the database only.

**What it shows**

- The counting filter stays about 9 times faster as names come and go, because it keeps skipping queries. About 1,000 of its queries are for names that really are taken, so few are wasted.
- The plain filter gets worse at once. From round 1, half of the names that are not taken are released ones, and it still says "probably" to all of them. After that it slowly fills up, so never-used names start to need queries too.
- The plain filter never gives a wrong answer here, because the database has the last word. It only stops saving work.
- The cost is 4.8 MB of memory against 1.2 MB.

Your times will differ, but the query counts will be the same. The program stops with an error if any way gives a wrong answer.

### Keeping the filter and the database in step

The order of the two steps matters. The filter may hold a name that the table doesn't, which costs an extra query. It must never miss a name that the table has.

- **To add a name,** add it to the filter first, then insert the row.
- **To release a name,** delete the row first, then remove it from the filter.

Let the database decide what to remove:

```sql
DELETE FROM counting_bloom_demo_users WHERE username = ANY($1) RETURNING username
```

`RETURNING` lists only the rows that were really deleted, and the demo removes only those from the filter. To test this, every round also asks to release 500,000 names that nobody has. This is how a service avoids the Zoe mistake.

**In a real service,** if an insert fails, take that one add back out of the filter. If the delete is part of a transaction, wait for the commit before you remove the name. Keep a unique constraint in the database too, because two people can ask for the same name at the same moment. This filter also isn't safe for concurrent use, so it would need a lock.

## Trade-offs

**Memory for deletes.** 4 bits per counter means 4 times the memory of a plain filter with the same error rate:

| Target error rate | Counters per name | Hashes | Plain filter, 100,000 names | Counting filter, 100,000 names |
|---|---|---|---|---|
| 10% | 4.8 | 3 | 60 KB | 240 KB |
| 1% | 9.6 | 7 | 120 KB | 479 KB |
| 0.1% | 14.4 | 10 | 180 KB | 719 KB |

**A wrong removal breaks "definitely not".** A plain filter never gives a false negative. This one can, if you remove a name that was never added, or remove it more times than it was added. Check the real data first, not the filter.

**Still a fixed size.** `n` is now the most names you hold *at one time*, not the total ever added. Go over it and the error rate climbs.

**Alternatives.** A cuckoo filter also supports deletes and usually needs less memory, but an insert can fail when it is nearly full. If removals are rare, a plain filter that you rebuild from time to time may be enough.

## When to use it

- **Good fit:** items come and go, you know for certain when one is removed, and a plain Bloom filter would otherwise suit the job.
- **Poor fit:** items are never removed (use a plain filter), you can't be sure that a removed item was added, or memory is very tight.

## Used in the real world

The idea comes from Summary Cache, a design for web proxies that share their caches. Each proxy keeps counters for its own cache, where pages come and go, and sends the others a plain Bloom filter made from them.

## Video and blog

- Video: –
- Blog: –

## References

- L. Fan, P. Cao, J. Almeida and A. Z. Broder, "Summary Cache: A Scalable Wide-Area Web Cache Sharing Protocol", *IEEE/ACM Transactions on Networking* 8(3), 2000 (introduces the counting Bloom filter and shows why 4 bits are enough)
- B. Fan, D. G. Andersen, M. Kaminsky and M. D. Mitzenmacher, "Cuckoo Filter: Practically Better Than Bloom", 2014
- [Counting Bloom filter on Wikipedia](https://en.wikipedia.org/wiki/Counting_Bloom_filter)
