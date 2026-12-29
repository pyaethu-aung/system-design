package main

import (
	"bytes"
	"fmt"
	"html"
	"os"
	"path/filepath"
)

type chart struct {
	title, subtitle string
	groups          []group
}

type group struct {
	name string // empty for no heading
	bars []bar
}

type bar struct {
	label string
	value float64
	text  string // the value as shown at the end of the bar
	isGo  bool
}

func writeCharts(dir string, cpu []cpuResult, tp throughputResults) error {
	cpuChart := chart{
		title:    "Cumulative active CPU time",
		subtitle: fmt.Sprintf("Seconds for %d requests, lower is better", cpuRequests),
	}
	for _, r := range cpu {
		g := group{name: r.workload}
		for i, route := range r.routes {
			seconds := route.used.Seconds()
			g.bars = append(g.bars, bar{route.name, seconds, fmt.Sprintf("%.2f s", seconds), i > 0})
		}
		cpuChart.groups = append(cpuChart.groups, g)
	}
	tpChart := chart{
		title:    "Throughput of route.go in next start",
		subtitle: fmt.Sprintf("Requests per second with %d connections, higher is better", connections),
		groups: []group{{"", []bar{
			{"Via Node.js", tp.viaNode.perSecond, thousands(tp.viaNode.perSecond), false},
			{"Direct Go", tp.direct.perSecond, thousands(tp.direct.perSecond), true},
		}}},
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for name, c := range map[string]chart{"cpu.svg": cpuChart, "throughput.svg": tpChart} {
		if err := os.WriteFile(filepath.Join(dir, name), c.svg(), 0o644); err != nil { //nolint:gosec // published image
			return err
		}
	}
	return nil
}

// thousands formats 25818 as "25,818".
func thousands(v float64) string {
	s := fmt.Sprintf("%.0f", v)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

const (
	chartWidth = 720
	margin     = 24
	barLeft    = 164
	barMax     = 440 // leaves room for the value after the longest bar
	barHeight  = 22
	barStep    = 32
	radius     = 4
)

// The colors follow the reader's light or dark setting. The background is part
// of the image, so it stays readable on any page.
const chartStyle = `<style>
text { font: 14px system-ui, -apple-system, "Segoe UI", sans-serif; fill: #191919 }
.title { font-size: 18px; font-weight: 600 }
.group { font-weight: 600 }
.muted { fill: #666666 }
.surface { fill: #ffffff }
.axis { stroke: #c2c2c2 }
.node { fill: #257de0 }
.go { fill: #f47230 }
@media (prefers-color-scheme: dark) {
  text { fill: #efefef }
  .muted { fill: #9c9c9c }
  .surface { fill: #191919 }
  .axis { stroke: #474747 }
  .node { fill: #338ced }
  .go { fill: #e76624 }
}
</style>
`

func (c chart) svg() []byte {
	var longest float64
	for _, g := range c.groups {
		for _, b := range g.bars {
			longest = max(longest, b.value)
		}
	}

	var body bytes.Buffer
	text := func(x, y int, class, anchor, s string) {
		fmt.Fprintf(&body, "<text x=\"%d\" y=\"%d\" class=\"%s\" text-anchor=\"%s\">%s</text>\n",
			x, y, class, anchor, html.EscapeString(s))
	}
	text(margin, 36, "title", "start", c.title)
	text(margin, 58, "muted", "start", c.subtitle)

	y := 80
	for _, g := range c.groups {
		if g.name != "" {
			text(margin, y+14, "group", "start", g.name)
			y += 26
		}
		top := y
		for _, b := range g.bars {
			class := "node"
			if b.isGo {
				class = "go"
			}
			width := 0
			if longest > 0 {
				width = max(int(b.value/longest*barMax), radius)
			}
			text(barLeft-12, y+16, "muted", "end", b.label)
			// Square where the bar starts, rounded where it ends.
			fmt.Fprintf(&body, "<path class=\"%s\" d=\"M%d %dh%da%d %d 0 0 1 %d %dv%da%d %d 0 0 1 -%d %dh-%dz\"/>\n",
				class, barLeft, y, width-radius, radius, radius, radius, radius,
				barHeight-2*radius, radius, radius, radius, radius, width-radius)
			text(barLeft+width+8, y+16, "value", "start", b.text)
			y += barStep
		}
		y += barHeight - barStep // no gap after the last bar
		fmt.Fprintf(&body, "<line class=\"axis\" x1=\"%d\" x2=\"%d\" y1=\"%d\" y2=\"%d\"/>\n", barLeft, barLeft, top-4, y+4)
		y += margin
	}

	var out bytes.Buffer
	fmt.Fprintf(&out, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%d\" height=\"%d\" viewBox=\"0 0 %d %d\" role=\"img\">\n",
		chartWidth, y, chartWidth, y)
	fmt.Fprintf(&out, "<title>%s</title>\n", html.EscapeString(c.title))
	out.WriteString(chartStyle)
	fmt.Fprintf(&out, "<rect class=\"surface\" width=\"%d\" height=\"%d\" rx=\"8\"/>\n", chartWidth, y)
	out.Write(body.Bytes())
	out.WriteString("</svg>\n")
	return out.Bytes()
}
