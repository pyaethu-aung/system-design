package main

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestThousands(t *testing.T) {
	for v, want := range map[float64]string{0: "0", 999: "999", 1000: "1,000", 25817.6: "25,818", 1234567: "1,234,567"} {
		if got := thousands(v); got != want {
			t.Errorf("thousands(%v) = %q, want %q", v, got, want)
		}
	}
}

func TestChartSVG(t *testing.T) {
	c := chart{title: "A < B", groups: []group{{"g", []bar{
		{"route.ts", 10, "10 s", false},
		{"route.go", 5, "5 s", true},
		{"zero", 0, "0 s", true},
	}}}}
	svg := string(c.svg())

	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		if _, err := d.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("not valid XML: %v", err)
		}
	}
	// The longest bar is barMax wide, and half the value is half as wide.
	for _, want := range []string{"A &lt; B", "h436a", "h216a", "10 s", "5 s"} {
		if !strings.Contains(svg, want) {
			t.Errorf("chart does not contain %q", want)
		}
	}
}
