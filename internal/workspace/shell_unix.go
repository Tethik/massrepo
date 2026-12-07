//go:build !windows

package workspace

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/moby/term"
)

// attachShell runs shell in the named container with a TTY, wired to the
// host's stdio. Output goes through a titleWriter so any title the container
// sets is prefixed with title.
func (m *Manager) attachShell(ctx context.Context, containerName, shell, title string) error {
	inFd, inTerm := term.GetFdInfo(os.Stdin)
	outFd, outTerm := term.GetFdInfo(os.Stdout)

	opts := container.ExecOptions{
		Tty:          true,
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		Cmd:          []string{shell},
	}
	if v, ok := os.LookupEnv("TERM"); ok {
		opts.Env = []string{"TERM=" + v}
	}
	if outTerm {
		if ws, err := term.GetWinsize(outFd); err == nil {
			opts.ConsoleSize = &[2]uint{uint(ws.Height), uint(ws.Width)}
		}
	}

	execResp, err := m.docker.ContainerExecCreate(ctx, containerName, opts)
	if err != nil {
		return fmt.Errorf("create exec: %v", err)
	}
	hijacked, err := m.docker.ContainerExecAttach(ctx, execResp.ID, container.ExecAttachOptions{
		Tty:         true,
		ConsoleSize: opts.ConsoleSize,
	})
	if err != nil {
		return fmt.Errorf("attach exec: %v", err)
	}
	defer hijacked.Close()

	if inTerm {
		state, err := term.SetRawTerminal(inFd)
		if err != nil {
			return fmt.Errorf("set raw terminal: %v", err)
		}
		defer func() { _ = term.RestoreTerminal(inFd, state) }()
	}

	if outTerm {
		stopResize := m.forwardResize(ctx, execResp.ID, outFd)
		defer stopResize()
	}

	stdin, stopStdin, err := cancellableStdin()
	if err != nil {
		return err
	}
	stdinDone := make(chan struct{})
	go func() {
		defer close(stdinDone)
		_, _ = io.Copy(hijacked.Conn, stdin)
		_ = hijacked.CloseWrite()
	}()

	var out io.Writer = os.Stdout
	if outTerm {
		out = newTitleWriter(os.Stdout, title)
	}
	_, copyErr := io.Copy(out, hijacked.Reader)

	// Stop forwarding stdin so later prompts can read it.
	stopStdin()
	<-stdinDone

	if copyErr != nil {
		return fmt.Errorf("shell output: %v", copyErr)
	}
	inspect, err := m.docker.ContainerExecInspect(ctx, execResp.ID)
	if err != nil {
		return fmt.Errorf("inspect exec: %v", err)
	}
	if inspect.ExitCode != 0 {
		return fmt.Errorf("exit status %d", inspect.ExitCode)
	}
	return nil
}

// forwardResize sets the exec's TTY size from the host terminal now and on
// every SIGWINCH. The returned function stops forwarding.
func (m *Manager) forwardResize(ctx context.Context, execID string, fd uintptr) func() {
	resize := func() {
		ws, err := term.GetWinsize(fd)
		if err != nil {
			return
		}
		_ = m.docker.ContainerExecResize(ctx, execID, container.ResizeOptions{
			Height: uint(ws.Height),
			Width:  uint(ws.Width),
		})
	}
	resize()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGWINCH)
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-done:
				return
			case <-sigs:
				resize()
			}
		}
	}()
	return func() {
		signal.Stop(sigs)
		close(done)
		<-stopped
	}
}

// cancellableStdin returns a reader over the host's stdin whose pending reads
// can be interrupted by calling stop. Without this, a goroutine blocked reading
// stdin would swallow input meant for prompts shown after the shell exits.
// stop must be called exactly once; it unblocks any pending read, closes the
// duplicate descriptor and restores stdin to blocking mode.
func cancellableStdin() (io.Reader, func(), error) {
	stdinFd := int(os.Stdin.Fd())
	fd, err := syscall.Dup(stdinFd)
	if err != nil {
		return nil, nil, fmt.Errorf("dup stdin: %v", err)
	}
	// O_NONBLOCK lives on the shared file description, so it applies to stdin
	// too; it is cleared again in stop. A non-blocking fd lets the runtime
	// poller service the read, which is what makes deadlines work.
	if err := syscall.SetNonblock(fd, true); err != nil {
		_ = syscall.Close(fd)
		return nil, nil, fmt.Errorf("set stdin non-blocking: %v", err)
	}
	f := os.NewFile(uintptr(fd), "stdin")
	stop := func() {
		_ = f.SetReadDeadline(time.Now())
		_ = f.Close()
		_ = syscall.SetNonblock(stdinFd, false)
	}
	return f, stop, nil
}
