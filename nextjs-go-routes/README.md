# Go routes in Next.js

Next.js 16.5 can run API routes written in Go. This sample measures when that saves CPU time, and when it doesn't.

It repeats the two comparisons from the article [Native Languages in Next.js](https://nextjs.org/blog/native-languages-in-nextjs). The article shares its results but not its code, so the work done here is our own. A third test goes further than the article: [how much traffic with a database](#with-a-database-how-much-traffic-can-it-handle) each version can handle.

## Problem

An API route in Next.js normally runs in Node.js. If the route does heavy work, it uses a lot of CPU time, and other requests wait because JavaScript runs on one thread.

Writing that route in Go might be cheaper. But how much cheaper, and for what kind of work?

## How it works

A `route.go` file sits in the `app` folder, just like `route.ts`. `next build` compiles all Go routes into one program, and `next start` runs it next to Node.js.

There are two ways for a request to reach it:

| Command | Path of a request |
|---|---|
| `next start` | client → Node.js → `route.go` |
| `next start --experimental-new-server` | client → new Go server → `route.go` |

With the new server, the first request still goes through Node.js, because that is what starts the Go program. The benchmark sends warm-up requests first for this reason.

The app is in [`web/`](web/). It has these routes:

| Work | What it does | TypeScript | Go |
|---|---|---|---|
| orders | Read 25,000 orders as JSON, group them by customer, sort, and return a summary | [route.ts](web/app/api/ts/orders/route.ts) | [route.go](web/app/api/go/orders/route.go), [with go-json](web/app/api/go/orders-fast/route.go) |
| primes | Count the prime numbers up to 700,000 | [route.ts](web/app/api/ts/primes/route.ts) | [route.go](web/app/api/go/primes/route.go) |
| hello | Return a short message, as in the article | – | [route.go](web/app/api/go/hello/route.go) |
| database orders | Read the latest 20 orders of a customer, or add a new order | [route.ts](web/app/api/ts/db/orders/route.ts) | [route.go](web/app/api/go/db/orders/route.go) |
| database report | Load the latest 1,000 orders and return the same summary as orders | [route.ts](web/app/api/ts/db/report/route.ts) | [route.go](web/app/api/go/db/report/route.go) |

Orders has two Go routes. One reads JSON with Go's standard library, the other with [go-json](https://github.com/goccy/go-json). Only the import is different, and [the rest of the work](web/internal/orders/orders.go) is shared.

## Run it

You need Go 1.26 or newer, Node.js 20.9 or newer, and macOS or Linux. From the repo root:

```bash
(cd nextjs-go-routes/web && npm ci && go mod download && npm run build)
go run ./nextjs-go-routes           # takes a bit over a minute
go run ./nextjs-go-routes -charts   # also redraw the charts below
go test ./nextjs-go-routes/...
```

Close other heavy programs first and plug the laptop in. A busy machine changed our results a lot.

## Results

| | Spec |
|---|---|
| Machine | Apple M5 laptop, 10 CPU cores, 16 GB of memory |
| System | macOS 27.2.1, no container and no limits |
| Versions | Next.js 16.6.0-canary.38, Node.js 26.12.1, Go 1.26.2 |

These are the numbers of one run. Earlier runs gave similar numbers: go-json used 11% to 15% less there, and p99 was 43% to 49% more.

### CPU time: route.ts or route.go

![Bar chart of CPU time. Orders: route.ts 4.23 s, route.go 8.81 s, route.go with go-json 3.99 s. Primes: route.ts 8.25 s, route.go 4.30 s.](charts/cpu.svg)

| 200 requests | route.ts | route.go | Compared with route.ts |
|---|---|---|---|
| orders, standard JSON library | 4.23 s | 8.81 s | **108% more** |
| orders, go-json | 4.23 s | 3.99 s | **6% less** |
| primes | 8.25 s | 4.30 s | **48% less** |
| The article's own work | 23.41 s | 4.55 s | 81% less |

This counts Node.js and the Go program together, so `route.go` also pays for Node.js passing its requests on. That was about 1.2 s for orders, which have a large body, and 0.10 s for primes.

### Throughput: through Node.js or direct

![Bar chart of requests per second. Via Node.js 29,884, direct Go 41,179.](charts/throughput.svg)

| hello, 50 connections | Via Node.js | Direct Go | Difference | In the article |
|---|---|---|---|---|
| Requests per second | 29,884 | 41,179 | **1.4x** | 4.3x |
| p99 | 2.54 ms | 3.65 ms | 44% more | 59% less |
| CPU time per request | 67 µs | 114 µs | 68% more | 37% less |

p99 is the time that 99% of requests stay within.

**What it shows**

- **The work decides the winner.** Go used about half the CPU time for plain computation. For a large JSON body, it used twice as much with its standard library.
- **The JSON library mattered more than the language.** Changing one import cut the CPU time of the Go orders route by more than half, and turned a clear loss into a small win.
- **Node.js is hard to beat at JSON.** `JSON.parse` is not JavaScript: it is fast C++ code inside Node.js. So orders mostly compares JSON libraries, while primes compares the languages.
- **Skipping Node.js gave more throughput, but not for free.** Each request used more CPU time, and the slowest ones took longer. We did not find out why.

Reading the same 50,000 orders in a separate test took:

| | Time |
|---|---|
| Go, `encoding/json` | about 65 ms |
| Go, `encoding/json` with `GOEXPERIMENT=jsonv2` | about 49 ms |
| Node.js, `JSON.parse` | about 21 ms |
| Go, go-json | about 12 ms |

**Is it a fair test?** Both languages use the same steps, and the program stops if their answers differ. Each CPU measurement gets a new server and warm-up requests. For the direct test, the program checks that Node.js stayed almost idle.

**Why don't the numbers match the article?** We can't tell. It doesn't say what its routes do, what machine it used, or how many connections it had. Here are the limits of our test:

- The program that sends the requests runs on the same laptop, so it takes CPU time from the server. This probably holds back the direct Go result the most.
- It is one laptop, not a production server.
- We use a test version of Next.js, because 16.5.3 on npm doesn't include the new Go server.

## Results in Docker: 2 CPUs and 512 MB

A laptop has far more CPU and memory than a small production container. So we ran the same benchmark again with limits.

| | Spec |
|---|---|
| Each server | Its own container with 2 CPUs, 512 MB of memory and no swap |
| The benchmark | Another container, without limits |
| Machine | The same laptop, Docker 29.10.2 in a Linux arm64 VM with 10 CPUs and 8 GB of memory |
| Versions | The same as above, on Debian 13 |

To run it, start Docker and use these commands from the repo root:

```bash
docker build -f nextjs-go-routes/Dockerfile -t nextjs-go-routes .
docker run --rm --init -v /var/run/docker.sock:/var/run/docker.sock nextjs-go-routes
```

The second command lets the benchmark control Docker, because it starts a new container for each server. That is like giving it full access to your machine, so only do this with images you trust.

| CPU time for 200 requests | route.ts | route.go | Compared with route.ts |
|---|---|---|---|
| orders, standard JSON library | 10.50 s | 9.13 s | 13% less, but see below |
| orders, go-json | 10.50 s | 4.17 s | **60% less** |
| primes | 8.61 s | 4.44 s | **48% less** |

| hello, 50 connections | Via Node.js | Direct Go | Difference |
|---|---|---|---|
| Requests per second | 23,796 | 26,232 | **1.1x** |
| p99 | 3.16 ms | 43.46 ms | **14x as long** |
| CPU time per request | 64 µs | 76 µs | 20% more |

These are the numbers of the first of five runs. In all five, go-json used 58% to 64% less CPU time, and primes 32% to 50% less. With the standard JSON library, Go ranged from 13% less to 12% more, so that one is a tie. The laptop was busier in some runs than in others.

To see which limit matters, we also ran it with only the CPU limit, and with no limits:

| In Docker | No limits | 2 CPUs | 2 CPUs and 512 MB |
|---|---|---|---|
| orders, route.ts | 4.65 s | 4.47 s | 10.50 s |
| orders, route.go | 9.52 s | 11.28 s | 9.13 s |
| orders, go-json | 4.21 s | 4.26 s | 4.17 s |
| Direct Go, requests per second | 43,968 | 24,853 | 26,232 |
| Direct Go, p99 | 3.04 ms | 43.45 ms | 43.46 ms |

**What it shows**

- **Little memory made Node.js much slower at large JSON.** With 512 MB, `route.ts` used more than twice the CPU time for orders. Node.js probably uses a smaller heap there and has to clean it up more often, but we did not check this. Primes needs almost no memory and did not change.
- **So Go caught up.** On the laptop, Go with its standard library used twice as much CPU time for orders. Here it used about the same, and with go-json less than half.
- **2 CPUs took away most of the gain of the direct Go server.** Via Node.js, the limit made almost no difference to hello.
- **The slowest direct Go requests had to wait for Docker.** When a container uses up its CPU time, Docker pauses it until the next 0.1 s slice. That happened in almost every slice, because the benchmark sends as many requests as it can. With less traffic, p99 should be lower.

## With a database: how much traffic can it handle?

The tests above ask how much CPU time a route needs. In production, the question is usually another one: how many requests per second can the server handle before users have to wait?

This test sends traffic more like that of a small shop:

- **80% reads** of a customer's latest 20 orders, **15% writes** of a new order, and **5% reports** over the latest 1,000 orders.
- **Requests come at a fixed rate**, at random moments, even if the server is still busy with earlier ones. Time counts from the moment a request was due, so waiting in line is included.
- **The rate goes up** until p99 is over 100 ms or requests fail. Each rate runs 5 times for 4 seconds, and the results show the median.

| | Spec |
|---|---|
| Each server | Its own container with 2 CPUs, 512 MB of memory and no swap, as above |
| Database | PostgreSQL 18 in a new container for each version, with 2 CPUs, 1 GB of memory and 500,000 orders |
| Connections | Up to 256 to the server, and 10 from the server to the database |
| Libraries | [pg](https://node-postgres.com/) in TypeScript, [pgx](https://github.com/jackc/pgx) in Go, with the same SQL and prepared statements |

After building the image as above, this takes about 6 minutes:

```bash
docker run --rm --init -v /var/run/docker.sock:/var/run/docker.sock nextjs-go-routes \
  bench -docker nextjs-go-routes -db
```

We ran it twice, the second time with the versions in reverse order. Both results are shown:

| | route.ts | route.go via Node.js | route.go direct |
|---|---|---|---|
| **Highest rate that kept up** | 5,000 / 6,000 | 8,000 / 6,000 | 8,000 / 8,000 |
| Most requests answered per second | 5,722 / 5,839 | 7,961 / 7,606 | 9,677 / 9,643 |
| At 1,000 per second: p99 | 5.5 / 3.9 ms | 3.1 / 2.8 ms | 3.6 / 6.3 ms |
| At 1,000 per second: CPUs used | 0.31 / 0.26 | 0.35 / 0.31 | 0.35 / 0.39 |
| At 5,000 per second: p99 | 37.9 / 12.4 ms | 5.3 / 16.1 ms | 3.3 / 3.2 ms |
| At 5,000 per second: CPUs used | 1.06 / 0.85 | 1.11 / 1.02 | 1.14 / 1.29 |

**What it shows**

- **At 1,000 requests per second, the language made no real difference.** All three used less than half of one CPU and were just as quick.
- **Go raised the limit.** At their best, Go behind Node.js answered about a third more requests than `route.ts`, and direct Go about two thirds more.
- **But not by using less CPU.** At the same rate, Go used as much CPU time as TypeScript or a little more. `route.ts` probably stopped first because JavaScript runs on one thread: it never used both CPUs fully, while Go did.
- **At the top, the database was full too.** At 10,000 requests per second, direct Go and PostgreSQL both used all of their 2 CPUs. A faster server alone would not have helped much more.

**Limits of this test**

- Now and then, everything stalled for a moment, in every version. We did not find out why. The median hides this, but the program also prints the slowest of the 5 runs, which was sometimes over 200 ms even at low rates. So don't read much into small differences in p99.
- Everything runs on one laptop, so there is no real network, and the three containers share the same machine.
- The mix of requests is made up. With heavier reports or slower queries, the result can be different.

## Trade-offs

- **Two languages.** You need the Go toolchain to build, and people who can maintain both.
- **Still an experiment.** The Next.js docs don't recommend Go routes for production yet, and the details may change.
- **A faster library is one more dependency.** go-json is not made by the Go team. Check that it handles your data the same way before you switch.
- **Always dynamic.** Go routes can't be prerendered or cached with ISR, and they need Turbopack.
- **One shared program.** All Go routes run in one process, so a crash in one affects them all.

## When to use it

- **Good fit:** routes that spend their time computing in JavaScript, or a team that already has the logic in Go.
- **Poor fit:** routes that mostly read and write JSON with the standard library, or that mostly wait for a database.

Measure your own route first. The answer can go either way.

## Used in the real world

The article gives Anthropic's move of an API from Python to Rust as an example of the same idea, with about 70% less CPU per request.

## Video and blog

- Video: –
- Blog: –

## References

- [Native Languages in Next.js](https://nextjs.org/blog/native-languages-in-nextjs)
- [route.go in the Next.js docs](https://nextjs.org/docs/app/api-reference/file-conventions/route-go)
- [encoding/json in the Go docs](https://pkg.go.dev/encoding/json)
- [go-json](https://github.com/goccy/go-json)
- [node-postgres](https://node-postgres.com/)
- [pgx](https://github.com/jackc/pgx)
