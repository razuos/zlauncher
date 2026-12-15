package paths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Root returns the OS-specific zlauncher data directory.
// Linux: $XDG_DATA_HOME/zlauncher (fallback ~/.local/share/zlauncher).
// Windows: %APPDATA%\zlauncher.
func Root() (string, error) {
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			return "", errors.New("APPDATA environment variable is not set")
		}
		return filepath.Join(appData, "zlauncher"), nil
	}

	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "zlauncher"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "zlauncher"), nil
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
