# Go routes in Next.js

Next.js 16.5 can run API routes written in Go. This sample measures when that saves CPU time, and when it doesn't.

It repeats the two comparisons from the article [Native Languages in Next.js](https://nextjs.org/blog/native-languages-in-nextjs). The article shares its results but not its code, so the work done here is our own.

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
