package paths

import (
	"fmt"
	"io"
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

// WriteAtomic writes data to a temporary sibling and renames it into place.
func WriteAtomic(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, dest); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// CopyFile copies a regular file and preserves its permission bits.
func CopyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
