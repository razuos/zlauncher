package launch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
	cmd.Env = gameEnv(os.Environ(), runtime.GOOS, hasLibdecorCairo())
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

// libdecor-gtk rejects non-main threads (getpid() != gettid()), which JVM main always uses,
// leaving GNOME Wayland without window controls unless libdecor-cairo is installed or SDL3 uses XWayland.
func gameEnv(environ []string, goos string, hasCairoPlugin bool) []string {
	if goos != "linux" || hasCairoPlugin {
		return environ
	}
	var sdlDriver, wayland, display, desktop string
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case "SDL_VIDEO_DRIVER":
			sdlDriver = v
		case "WAYLAND_DISPLAY":
			wayland = v
		case "DISPLAY":
			display = v
		case "XDG_CURRENT_DESKTOP":
			desktop = v
		}
	}
	if sdlDriver != "" || wayland == "" || display == "" || !strings.Contains(strings.ToUpper(desktop), "GNOME") {
		return environ
	}
	out := make([]string, len(environ), len(environ)+1)
	copy(out, environ)
	return append(out, "SDL_VIDEO_DRIVER=x11")
}

func hasLibdecorCairo() bool {
	for _, p := range []string{
		"/usr/lib/x86_64-linux-gnu/libdecor/plugins-1/libdecor-cairo.so",
		"/usr/lib64/libdecor/plugins-1/libdecor-cairo.so",
		"/usr/lib/libdecor/plugins-1/libdecor-cairo.so",
	} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
