package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

const (
	startTimeout = 20 * time.Second
	stopTimeout  = 10 * time.Second
)

// server is a running next start.
type server struct {
	url    string
	cmd    *exec.Cmd
	output *bytes.Buffer // read only after exited is closed
	exited chan struct{}
}

func startServer(ctx context.Context, web string, newServer bool) (*server, error) {
	port, err := freePort(ctx)
	if err != nil {
		return nil, err
	}
	// Run node directly. With npx or npm in between, the first process would not
	// be the Node.js server.
	args := []string{"node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", strconv.Itoa(port)}
	if newServer {
		args = append(args, "--experimental-new-server")
	}
	// Not CommandContext: stop shuts Next.js down gently, also after Ctrl+C.
	cmd := exec.Command("node", args...) //nolint:gosec,noctx // fixed arguments, see above
	cmd.Dir = web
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
	return s, nil
}

func (s *server) pid() int { return s.cmd.Process.Pid }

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
