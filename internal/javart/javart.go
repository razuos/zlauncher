package javart

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"zlauncher/internal/download"
)

const defaultIndexURL = "https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"

var defaultHTTPClient = &http.Client{Timeout: 30 * time.Second}

type Installer struct {
	HTTP        *http.Client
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

	indexData, err := i.fetchMutable(ctx, i.indexURL())
	if err != nil {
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

	manifestData, err := i.fetchImmutable(ctx, entry.Manifest.URL, entry.Manifest.SHA1)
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
			})
			if f.Executable && runtime.GOOS != "windows" {
				execPaths = append(execPaths, dest)
			}
		case "link":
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

	if err := writeAtomic(versionPath, []byte(entry.Version.Name)); err != nil {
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

func (i *Installer) fetchMutable(ctx context.Context, rawURL string) ([]byte, error) {
	data, err := i.httpGet(ctx, rawURL)
	if err == nil {
		if i.CacheDir != "" {
			if p, pErr := i.cachePath(rawURL); pErr == nil {
				if wErr := writeAtomic(p, data); wErr != nil {
					return nil, wErr
				}
			}
		}
		return data, nil
	}
	if i.CacheDir != "" {
		if p, pErr := i.cachePath(rawURL); pErr == nil {
			if cached, rErr := os.ReadFile(p); rErr == nil {
				return cached, nil
			}
		}
	}
	return nil, err
}

func (i *Installer) fetchImmutable(ctx context.Context, rawURL, expectedSHA1 string) ([]byte, error) {
	var p string
	if i.CacheDir != "" {
		var err error
		p, err = i.cachePath(rawURL)
		if err != nil {
			return nil, err
		}
		if cached, err := os.ReadFile(p); err == nil {
			if expectedSHA1 == "" || sha1Match(cached, expectedSHA1) {
				return cached, nil
			}
		}
	}

	data, err := i.httpGet(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if expectedSHA1 != "" && !sha1Match(data, expectedSHA1) {
		return nil, fmt.Errorf("%s: sha1 mismatch", rawURL)
	}
	if p != "" {
		if err := writeAtomic(p, data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (i *Installer) httpGet(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := i.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", rawURL, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (i *Installer) cachePath(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	host := strings.ReplaceAll(u.Host, ":", "_")
	cleanPath := strings.TrimPrefix(path.Clean("/"+u.Path), "/")
	if cleanPath == "" {
		cleanPath = "index"
	}
	if !strings.HasSuffix(cleanPath, ".json") {
		cleanPath += ".json"
	}
	return filepath.Join(i.CacheDir, host, filepath.FromSlash(cleanPath)), nil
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

func sha1Match(data []byte, expected string) bool {
	sum := sha1.Sum(data)
	return strings.EqualFold(hex.EncodeToString(sum[:]), expected)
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

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func writeAtomic(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
