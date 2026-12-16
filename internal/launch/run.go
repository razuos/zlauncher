package launch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type Process struct {
	Cmd       *exec.Cmd
	Done      <-chan error
	StartedAt time.Time
}

// Start launches the process in gameDir, redirecting stdout and stderr to logPath.
func Start(argv []string, gameDir, logPath string) (*Process, error) {
	if len(argv) == 0 {
		return nil, errors.New("empty command")
	}
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, err
	}

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = gameDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, err
	}
	_ = logFile.Close()

	startedAt := time.Now()
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	return &Process{
		Cmd:       cmd,
		Done:      done,
		StartedAt: startedAt,
	}, nil
}
