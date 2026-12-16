package javart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"zlauncher/internal/download"
	"zlauncher/internal/meta"
	"zlauncher/internal/paths"
)

const defaultIndexURL = "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"

var defaultHTTPClient = &http.Client{Timeout: 30 * time.Second}

type Installer struct {
	HTTP        *http.Client
	Meta        *meta.Client
	DL          *download.Downloader
	RuntimesDir string // <root>/runtimes
	CacheDir    string // <root>/meta (cache do all.json)
	IndexURL    string // padrão: defaultIndexURL
	Platform    string // padrão: "linux" ou "windows-x64" conforme GOOS
}

type runtimeEntry struct {
	Manifest struct {
		SHA1 string `json:"sha1"`
		Size int64  `json:"size"`
		URL  string `json:"url"`
	} `json:"manifest"`
	Version struct {
		Name string `json:"name"`
	} `json:"version"`
}

type runtimeManifest struct {
	Files map[string]manifestFile `json:"files"`
}

type manifestFile struct {
	Type       string `json:"type"`
	Executable bool   `json:"executable"`
	Target     string `json:"target"`
	Downloads  *struct {
		Raw *struct {
			SHA1 string `json:"sha1"`
			Size int64  `json:"size"`
			URL  string `json:"url"`
		} `json:"raw"`
	} `json:"downloads"`
}

func JavaExe(runtimeDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(runtimeDir, "bin", "javaw.exe")
	}
	return filepath.Join(runtimeDir, "bin", "java")
}

func (i *Installer) Ensure(ctx context.Context, component string, onProgress func(download.Progress)) (string, error) {
	runtimeDir := filepath.Join(i.RuntimesDir, component)
	exePath := JavaExe(runtimeDir)
	versionPath := filepath.Join(runtimeDir, ".version")

	installedVer := readInstalledVersion(versionPath)
	exeExists := fileExists(exePath)

	fetchCtx := ctx
	var cancel context.CancelFunc
	if installedVer != "" && exeExists {
		fetchCtx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	indexData, err := i.metadataClient().FetchMutable(fetchCtx, i.indexURL())
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) && installedVer != "" && exeExists {
			return exePath, nil
		}
		if installedVer != "" && exeExists {
			return exePath, nil
		}
		return "", fmt.Errorf("fetch java runtime index: %w", err)
	}

	var all map[string]map[string][]runtimeEntry
	if err := json.Unmarshal(indexData, &all); err != nil {
		return "", fmt.Errorf("parse java runtime index: %w", err)
	}

	plat := i.platform()
	entries := all[plat][component]
	if len(entries) == 0 {
		return "", fmt.Errorf("java runtime %q not available for %s", component, plat)
	}
	entry := entries[0]

	if installedVer != "" && installedVer == entry.Version.Name && exeExists {
		return exePath, nil
	}

	if installedVer != "" && installedVer != entry.Version.Name {
		if err := os.RemoveAll(runtimeDir); err != nil {
			return "", fmt.Errorf("clean old java runtime: %w", err)
		}
	}

	manifestData, err := i.metadataClient().FetchImmutable(ctx, entry.Manifest.URL, entry.Manifest.SHA1)
	if err != nil {
		return "", fmt.Errorf("fetch java runtime manifest: %w", err)
	}

	var manifest runtimeManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return "", fmt.Errorf("parse java runtime manifest: %w", err)
	}

	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		return "", err
	}

	type linkEntry struct {
		dest   string
		target string
	}

	var (
		items     []download.Item
		execPaths []string
		links     []linkEntry
	)

	for relPath, f := range manifest.Files {
		dest, err := safeJoin(runtimeDir, relPath)
		if err != nil {
			return "", err
		}
		switch f.Type {
		case "directory":
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return "", err
			}
		case "file":
			if f.Downloads == nil || f.Downloads.Raw == nil {
				return "", fmt.Errorf("java runtime file %q missing raw download", relPath)
			}
			items = append(items, download.Item{
				URL:  f.Downloads.Raw.URL,
				Dest: dest,
				SHA1: f.Downloads.Raw.SHA1,
				Size: f.Downloads.Raw.Size,
			})
			if f.Executable && runtime.GOOS != "windows" {
				execPaths = append(execPaths, dest)
			}
		case "link":
			if err := validateLinkTarget(runtimeDir, dest, f.Target); err != nil {
				return "", err
			}
			links = append(links, linkEntry{dest: dest, target: f.Target})
		}
	}

	if err := i.downloader().Run(ctx, items, onProgress); err != nil {
		return "", err
	}

	for _, p := range execPaths {
		if err := os.Chmod(p, 0o755); err != nil {
			return "", err
		}
	}

	for _, l := range links {
		if err := os.MkdirAll(filepath.Dir(l.dest), 0o755); err != nil {
			return "", err
		}
		if runtime.GOOS == "windows" {
			src := filepath.Join(filepath.Dir(l.dest), filepath.FromSlash(l.target))
			if err := copyFile(src, l.dest); err != nil {
				return "", err
			}
		} else {
			_ = os.Remove(l.dest)
			if err := os.Symlink(l.target, l.dest); err != nil {
				return "", err
			}
		}
	}

	if err := paths.WriteAtomic(versionPath, []byte(entry.Version.Name)); err != nil {
		return "", err
	}

	return exePath, nil
}

func (i *Installer) httpClient() *http.Client {
	if i.HTTP != nil {
		return i.HTTP
	}
	return defaultHTTPClient
}

func (i *Installer) metadataClient() *meta.Client {
	if i.Meta != nil {
		return i.Meta
	}
	return &meta.Client{HTTP: i.httpClient(), CacheDir: i.CacheDir}
}

func (i *Installer) downloader() *download.Downloader {
	if i.DL != nil {
		return i.DL
	}
	return &download.Downloader{HTTP: i.HTTP}
}

func (i *Installer) indexURL() string {
	if i.IndexURL != "" {
		return i.IndexURL
	}
	return defaultIndexURL
}

func (i *Installer) platform() string {
	if i.Platform != "" {
		return i.Platform
	}
	if runtime.GOOS == "windows" {
		return "windows-x64"
	}
	return "linux"
}

func readInstalledVersion(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func safeJoin(base, rel string) (string, error) {
	if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", fmt.Errorf("invalid runtime path %q", rel)
	}
	dest := filepath.Join(base, filepath.FromSlash(rel))
	r, err := filepath.Rel(base, dest)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid runtime path %q", rel)
	}
	return dest, nil
}

func copyFile(src, dst string) error { return paths.CopyFile(src, dst) }

func validateLinkTarget(runtimeDir, dest, target string) error {
	if target == "" || filepath.IsAbs(target) || filepath.IsAbs(filepath.FromSlash(target)) || filepath.VolumeName(target) != "" {
		return fmt.Errorf("invalid runtime link target %q", target)
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(dest), filepath.FromSlash(target)))
	rel, err := filepath.Rel(runtimeDir, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("invalid runtime link target %q", target)
	}
	return nil
}
