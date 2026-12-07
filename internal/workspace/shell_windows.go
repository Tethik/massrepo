//go:build windows

package workspace

import (
	"context"
	"os"
	"os/exec"
)

// attachShell runs shell in the named container via the docker CLI. On
// Windows the container's title updates are not rewritten; the session title
// set before the shell starts is shown until something inside replaces it.
func (m *Manager) attachShell(ctx context.Context, containerName, shell, _ string) error {
	cmd := exec.CommandContext(ctx, "docker", "exec", "-it", containerName, shell)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
