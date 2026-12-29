package main

import (
	"os"
	"testing"
	"time"
)

func TestSumTree(t *testing.T) {
	processes := []process{
		{pid: 13, parent: 12, cpu: 4}, // grandchild, listed before its parent
		{pid: 10, parent: 1, cpu: 1},
		{pid: 11, parent: 10, cpu: 2},
		{pid: 12, parent: 10, cpu: 3},
		{pid: 20, parent: 1, cpu: 100}, // not in the tree
	}
	got, err := sumTree(processes, 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := (cpuTime{root: 1, tree: 10}); got != want {
		t.Errorf("sumTree = %+v, want %+v", got, want)
	}
	if _, err := sumTree(processes, 99); err == nil {
		t.Error("want an error for a process that is not running")
	}
}

func TestParsePS(t *testing.T) {
	tests := []struct {
		line string
		want process
	}{
		{"  741   740   0:01.05\n", process{741, 740, 1050 * time.Millisecond}},
		{"741 1 102:03.50", process{741, 1, 102*time.Minute + 3500*time.Millisecond}},
		{"741 1 1:02:03.00", process{741, 1, time.Hour + 2*time.Minute + 3*time.Second}},
	}
	for _, tt := range tests {
		got, err := parsePS(tt.line)
		if err != nil || got != tt.want {
			t.Errorf("parsePS(%q) = %+v, %v, want %+v", tt.line, got, err, tt.want)
		}
	}
	if _, err := parsePS("741 1 abc"); err == nil {
		t.Error("want an error for a bad time")
	}
}

func TestParseStat(t *testing.T) {
	stat := "741 (next (v16) x) S 740 741 741 0 -1 4194304 100 0 0 0 150 25 0 0 20 0 11 0 1"
	got, err := parseStat(stat)
	if want := (process{741, 740, 1750 * time.Millisecond}); err != nil || got != want {
		t.Errorf("parseStat = %+v, %v, want %+v", got, err, want)
	}
	if _, err := parseStat("741 (short) S 1"); err == nil {
		t.Error("want an error for a short line")
	}
}

func TestReadCPU(t *testing.T) {
	before, err := readCPU(t.Context(), os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); time.Since(start) < 200*time.Millisecond; {
	}
	after, err := readCPU(t.Context(), os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if after.root <= before.root || after.tree < after.root {
		t.Errorf("CPU time went from %+v to %+v after 200ms of work", before, after)
	}
}
