# System Design Samples

[![CI](https://github.com/pyaethu-aung/system-design/actions/workflows/ci.yml/badge.svg)](https://github.com/pyaethu-aung/system-design/actions/workflows/ci.yml)

Small sample projects that each show one system design pattern in working code. Most are in Go. They go with my videos and blog posts, and each one also stands on its own.

## Patterns

| Pattern | What it solves | Code | Video | Blog |
|---|---|---|---|---|
| [Bloom filter](bloom-filter/) | Check "definitely not" or "probably yes" using little memory | [Go](bloom-filter/) | – | – |
| [Counting Bloom filter](counting-bloom-filter/) | A Bloom filter that can also remove items | [Go](counting-bloom-filter/) | – | – |
| [Go routes in Next.js](nextjs-go-routes/) | Move CPU-heavy API routes from Node.js to Go, and measure if it helps | [Go and TypeScript](nextjs-go-routes/) | – | – |

## Run a sample

You need Go 1.26 or newer.

```bash
git clone https://github.com/pyaethu-aung/system-design.git
cd system-design
go run ./<pattern>   # run one demo
go test ./...        # test every Go sample
```

Each pattern's README explains the idea and how to run it.

## Add a pattern

1. Copy the template: `cp -r _template my-pattern`. Use a kebab-case name, and don't rename the folder once a video or post links to it.
2. Add the code. Go samples share the root `go.mod`. If a pattern already has a Go version, put another language in a subfolder, such as `my-pattern/python/`.
3. Fill in the pattern's README.
4. Add a row to the table above.

## Videos and blog

- YouTube: [Ant Dev Cafe](https://www.youtube.com/@antdevcafe)
- Blog: [blog.pyaethuaung.com](https://blog.pyaethuaung.com)

## License

[MIT](LICENSE)
