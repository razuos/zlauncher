package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Root returns the portable zlauncher data directory next to the executable (<exe-dir>/data),
// or ZLAUNCHER_ROOT if set (useful during development with `go run` / `wails3 dev`).
func Root() (string, error) {
	if override := os.Getenv("ZLAUNCHER_ROOT"); override != "" {
		return filepath.Abs(override)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Join(filepath.Dir(exe), "data"), nil
}

// MavenPath converts a Maven coordinate "group:artifact:version[:classifier]"
// into its relative slash-separated repository path.
func MavenPath(coord string) (string, error) {
	parts := strings.Split(coord, ":")
	if len(parts) < 3 || len(parts) > 4 {
		return "", fmt.Errorf("invalid maven coordinate %q", coord)
	}
	group, artifact, version := parts[0], parts[1], parts[2]
	if group == "" || artifact == "" || version == "" {
		return "", fmt.Errorf("invalid maven coordinate %q", coord)
	}

	file := artifact + "-" + version
	if len(parts) == 4 && parts[3] != "" {
		file += "-" + parts[3]
	}
	file += ".jar"

	groupPath := strings.ReplaceAll(group, ".", "/")
	return groupPath + "/" + artifact + "/" + version + "/" + file, nil
}

// MavenURL joins a Maven repository base URL with the path for coord.
func MavenURL(base, coord string) (string, error) {
	p, err := MavenPath(coord)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + p, nil
}

// ClasspathSep returns the OS classpath separator (";" on Windows, ":" on Linux).
func ClasspathSep() string {
	if runtime.GOOS == "windows" {
		return ";"
	}
	return ":"
}
