package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// process is one row of the process table.
type process struct {
	pid, parent int
	cpu         time.Duration // user and system time since it started
}

// cpuTime is the CPU time used so far by a process alone, and together with all
// the processes below it.
type cpuTime struct{ root, tree time.Duration }

func readCPU(ctx context.Context, root int) (cpuTime, error) {
	list := listPS
	if runtime.GOOS == "linux" {
		list = listProc
	}
	processes, err := list(ctx)
	if err != nil {
		return cpuTime{}, err
	}
	return sumTree(processes, root)
}

func sumTree(processes []process, root int) (cpuTime, error) {
	children := make(map[int][]process)
	var total cpuTime
	found := false
	for _, p := range processes {
		children[p.parent] = append(children[p.parent], p)
		if p.pid == root {
			total.root = p.cpu
			found = true
		}
	}
	if !found {
		return cpuTime{}, fmt.Errorf("process %d is not running", root)
	}
	total.tree = total.root
	for queue := []int{root}; len(queue) > 0; queue = queue[1:] {
		for _, child := range children[queue[0]] {
			total.tree += child.cpu
			queue = append(queue, child.pid)
		}
	}
	return total, nil
}

// listPS is for macOS, where ps shows hundredths of a second.
func listPS(ctx context.Context) ([]process, error) {
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,time=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	var processes []process
	for line := range strings.Lines(string(out)) {
		p, err := parsePS(line)
		if err != nil {
			return nil, err
		}
		processes = append(processes, p)
	}
	return processes, nil
}

// parsePS reads a line such as "74641 74636 1:02.50".
func parsePS(line string) (process, error) {
	var p process
	var clock string
	if _, err := fmt.Sscan(line, &p.pid, &p.parent, &clock); err != nil {
		return p, fmt.Errorf("ps line %q: %w", line, err)
	}
	var seconds float64
	for part := range strings.SplitSeq(clock, ":") {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return p, fmt.Errorf("ps time %q: %w", clock, err)
		}
		seconds = seconds*60 + n
	}
	p.cpu = time.Duration(seconds * float64(time.Second)).Round(time.Millisecond)
	return p, nil
}

// listProc is for Linux, where ps only shows whole seconds.
func listProc(context.Context) ([]process, error) {
	paths, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		return nil, err
	}
	var processes []process
	for _, path := range paths {
		data, err := os.ReadFile(path) //nolint:gosec // only /proc/<pid>/stat
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			continue // it exited after Glob saw it
		}
		if err != nil {
			return nil, err
		}
		p, err := parseStat(string(data))
		if err != nil {
			return nil, err
		}
		processes = append(processes, p)
	}
	return processes, nil
}

// parseStat reads /proc/<pid>/stat, described in proc_pid_stat(5).
func parseStat(stat string) (process, error) {
	// Linux reports these times in ticks, which are 1/100 s on common systems.
	const tick = 10 * time.Millisecond

	// The name is in brackets and can itself contain spaces and brackets.
	open, end := strings.Index(stat, " ("), strings.LastIndex(stat, ") ")
	if open < 0 || end < open {
		return process{}, fmt.Errorf("unexpected stat %q", stat)
	}
	rest := strings.Fields(stat[end+2:]) // starts at field 3, the state
	if len(rest) < 13 {
		return process{}, fmt.Errorf("unexpected stat %q", stat)
	}
	pid, err1 := strconv.Atoi(stat[:open])
	parent, err2 := strconv.Atoi(rest[1])
	user, err3 := strconv.Atoi(rest[11])
	system, err4 := strconv.Atoi(rest[12])
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return process{}, err
	}
	return process{pid, parent, time.Duration(user+system) * tick}, nil
}
