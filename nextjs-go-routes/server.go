package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"
)

const (
	startTimeout = 20 * time.Second
	stopTimeout  = 10 * time.Second

	// The limits of each server container with -docker.
	serverCPUs   = "2"
	serverMemory = "512m"
)

// app says where the built Next.js app is and how to run it.
type app struct {
	web   string   // folder of the app
	image string   // run each server in a limited container of this image, if set
	env   []string // extra variables for the container
}

// server is a running next start.
type server struct {
	url    string
	pid    int // of Node.js
	cmd    *exec.Cmd
	output *bytes.Buffer // read only after exited is closed
	exited chan struct{}
}

func startServer(ctx context.Context, a app, newServer bool) (*server, error) {
	port, err := freePort(ctx)
	if err != nil {
		return nil, err
	}
	// Run node directly. With npx or npm in between, the first process would not
	// be the Node.js server.
	args := []string{"node", "node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", strconv.Itoa(port)}
	if newServer {
		args = append(args, "--experimental-new-server")
	}
	if a.image != "" {
		if args, err = inContainer(a, args); err != nil {
			return nil, err
		}
	}
	// Not CommandContext: stop shuts Next.js down gently, also after Ctrl+C.
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec,noctx // fixed arguments, see above
	cmd.Dir = a.web
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	s := &server{
		url:    fmt.Sprintf("http://127.0.0.1:%d", port),
		cmd:    cmd,
		output: new(bytes.Buffer),
		exited: make(chan struct{}),
	}
	cmd.Stdout, cmd.Stderr = s.output, s.output
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		_ = cmd.Wait()
		close(s.exited)
	}()

	if err := s.waitReady(ctx); err != nil {
		return nil, errors.Join(err, s.stop())
	}
	s.pid = cmd.Process.Pid
	if a.image != "" {
		// cmd is only the docker command, so look for Node.js itself.
		if s.pid, err = containerPID(ctx); err != nil {
			return nil, errors.Join(err, s.stop())
		}
	}
	return s, nil
}

// inContainer wraps args in a docker run with the limits. The new container
// shares the network and the process table of this one, so the benchmark can
// reach the server directly and read its CPU time, but stays outside the limits.
func inContainer(a app, args []string) ([]string, error) {
	self, err := os.Hostname() // the ID of this container
	if err != nil {
		return nil, err
	}
	web, err := filepath.Abs(a.web)
	if err != nil {
		return nil, err
	}
	command := []string{
		"docker", "run", "--rm",
		"--cpus", serverCPUs,
		"--memory", serverMemory, "--memory-swap", serverMemory, // no swap
		"--network", "container:" + self,
		"--pid", "container:" + self,
		"--workdir", web,
	}
	for _, e := range a.env {
		command = append(command, "--env", e)
	}
	return slices.Concat(command, []string{a.image}, args), nil
}

// containerPID finds the first process of the server container. Its parent is
// outside the shared process table, so it shows as 0. The same is true for
// process 1, which belongs to this container.
func containerPID(ctx context.Context) (int, error) {
	processes, err := listProc(ctx)
	if err != nil {
		return 0, err
	}
	for _, p := range processes {
		if p.parent == 0 && p.pid != 1 {
			return p.pid, nil
		}
	}
	return 0, errors.New("the server container is not visible, was this started with docker run?")
}

func (s *server) waitReady(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	client := newClient(1)
	for {
		if _, err := send(ctx, client, s.url, request{method: http.MethodGet, path: "/"}); err == nil {
			return nil
		}
		select {
		case <-s.exited:
			return fmt.Errorf("next start exited early:\n%s", s.output)
		case <-ctx.Done():
			return fmt.Errorf("next start did not become ready: %w", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// stop ends Node.js, which then ends its Go processes.
func (s *server) stop() error {
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-s.exited:
		return nil
	case <-time.After(stopTimeout):
		_ = s.cmd.Process.Kill()
		<-s.exited
		return errors.New("next start did not stop in time and was killed")
	}
}

func freePort(ctx context.Context) (int, error) {
	l, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	return port, l.Close()
}
