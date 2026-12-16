package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

var openWithOS = func(target string, isDir bool) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		if isDir {
			cmd = exec.Command("explorer", target)
		} else {
			cmd = exec.Command("cmd", "/c", "start", "", target)
		}
	} else {
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// OpenInstanceDir opens the instance directory in the system file manager.
func (a *App) OpenInstanceDir(id string) error {
	if _, err := a.store.Get(id); err != nil {
		return errors.New("Instância não encontrada")
	}
	dir := a.store.Dir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return openWithOS(dir, true)
}

// OpenLog opens the instance's latest launcher log in the system's default viewer.
func (a *App) OpenLog(id string) error {
	if _, err := a.store.Get(id); err != nil {
		return errors.New("Instância não encontrada")
	}
	logPath := a.LogPath(id)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(logPath); errors.Is(err, os.ErrNotExist) {
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return openWithOS(logPath, false)
}
