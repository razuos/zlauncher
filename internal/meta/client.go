package meta

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"zlauncher/internal/paths"
)

const (
	defaultMojangManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	defaultFabricBase        = "https://meta.fabricmc.net/v2"
)

var ErrNotFound = errors.New("not found")

type ManifestVersion struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	URL         string    `json:"url"`
	SHA1        string    `json:"sha1"`
	ReleaseTime time.Time `json:"releaseTime"`
}

type Manifest struct {
	Latest struct {
		Release string `json:"release"`
	} `json:"latest"`
	Versions []ManifestVersion `json:"versions"`
}

type LoaderVersion struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

type Client struct {
	HTTP              *http.Client
	CacheDir          string
	MojangManifestURL string
	FabricBase        string
}

func NewClient(cacheDir string) *Client {
	return &Client{
		HTTP:              &http.Client{Timeout: 30 * time.Second},
		CacheDir:          cacheDir,
		MojangManifestURL: defaultMojangManifestURL,
		FabricBase:        defaultFabricBase,
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) manifestURL() string {
	if c.MojangManifestURL != "" {
		return c.MojangManifestURL
	}
	return defaultMojangManifestURL
}

func (c *Client) fabricBase() string {
	base := c.FabricBase
	if base == "" {
		base = defaultFabricBase
	}
	return strings.TrimRight(base, "/")
}

func (c *Client) Manifest(ctx context.Context) (*Manifest, error) {
	data, err := c.fetchMutable(ctx, c.manifestURL())
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &m, nil
}

func (c *Client) Releases(ctx context.Context) ([]ManifestVersion, error) {
	m, err := c.Manifest(ctx)
	if err != nil {
		return nil, err
	}
	var cutoff time.Time
	found := false
	for _, v := range m.Versions {
		if v.ID == "1.21" {
			cutoff = v.ReleaseTime
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("version 1.21 not found in manifest")
	}

	var releases []ManifestVersion
	for _, v := range m.Versions {
		if v.Type == "release" && !v.ReleaseTime.Before(cutoff) {
			releases = append(releases, v)
		}
	}
	return releases, nil
}

func (c *Client) Version(ctx context.Context, id string) (*VersionJSON, error) {
	if v, ok := c.cachedVersion(id); ok {
		return v, nil
	}

	m, err := c.Manifest(ctx)
	if err != nil {
		return nil, err
	}
	mv, ok := findManifestVersion(m, id)
	if !ok {
		return nil, fmt.Errorf("version %q: %w", id, ErrNotFound)
	}

	data, err := c.fetchImmutable(ctx, mv.URL, mv.SHA1)
	if err != nil {
		return nil, err
	}
	return ParseVersion(data)
}

func (c *Client) cachedVersion(id string) (*VersionJSON, bool) {
	if c.CacheDir == "" {
		return nil, false
	}
	mPath, err := c.cachePath(c.manifestURL())
	if err != nil {
		return nil, false
	}
	mData, err := os.ReadFile(mPath)
	if err != nil {
		return nil, false
	}
	var m Manifest
	if err := json.Unmarshal(mData, &m); err != nil {
		return nil, false
	}
	mv, ok := findManifestVersion(&m, id)
	if !ok {
		return nil, false
	}
	vPath, err := c.cachePath(mv.URL)
	if err != nil {
		return nil, false
	}
	vData, err := os.ReadFile(vPath)
	if err != nil {
		return nil, false
	}
	if mv.SHA1 != "" && !sha1Match(vData, mv.SHA1) {
		return nil, false
	}
	v, err := ParseVersion(vData)
	if err != nil {
		return nil, false
	}
	return v, true
}

func findManifestVersion(m *Manifest, id string) (ManifestVersion, bool) {
	for _, v := range m.Versions {
		if v.ID == id {
			return v, true
		}
	}
	return ManifestVersion{}, false
}

func (c *Client) FabricGames(ctx context.Context) ([]string, error) {
	u := c.fabricBase() + "/versions/game"
	data, err := c.fetchMutable(ctx, u)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse fabric games: %w", err)
	}
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.Version
	}
	return ids, nil
}

func (c *Client) Loaders(ctx context.Context, mc string) ([]LoaderVersion, error) {
	u := fmt.Sprintf("%s/versions/loader/%s", c.fabricBase(), url.PathEscape(mc))
	data, err := c.fetchMutable(ctx, u)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Loader LoaderVersion `json:"loader"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse fabric loaders: %w", err)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no fabric loaders for %q: %w", mc, ErrNotFound)
	}
	out := make([]LoaderVersion, len(entries))
	for i, e := range entries {
		out[i] = e.Loader
	}
	return out, nil
}

func (c *Client) LoaderProfile(ctx context.Context, mc, loader string) (*VersionJSON, error) {
	u := fmt.Sprintf("%s/versions/loader/%s/%s/profile/json",
		c.fabricBase(), url.PathEscape(mc), url.PathEscape(loader))
	data, err := c.fetchImmutable(ctx, u, "")
	if err != nil {
		return nil, err
	}
	return ParseVersion(data)
}

func (c *Client) fetchMutable(ctx context.Context, rawURL string) ([]byte, error) {
	data, err := c.httpGet(ctx, rawURL)
	if err == nil {
		if !json.Valid(data) {
			err = fmt.Errorf("%s: invalid JSON response", rawURL)
		} else {
			if c.CacheDir != "" {
				if p, pErr := c.cachePath(rawURL); pErr == nil {
					if wErr := paths.WriteAtomic(p, data); wErr != nil {
						return nil, wErr
					}
				}
			}
			return data, nil
		}
	}
	if errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if c.CacheDir != "" {
		if p, pErr := c.cachePath(rawURL); pErr == nil {
			if cached, rErr := os.ReadFile(p); rErr == nil && json.Valid(cached) {
				return cached, nil
			}
		}
	}
	return nil, err
}

func (c *Client) fetchImmutable(ctx context.Context, rawURL, expectedSHA1 string) ([]byte, error) {
	var p string
	if c.CacheDir != "" {
		var err error
		p, err = c.cachePath(rawURL)
		if err != nil {
			return nil, err
		}
		if cached, err := os.ReadFile(p); err == nil {
			if expectedSHA1 == "" || sha1Match(cached, expectedSHA1) {
				return cached, nil
			}
		}
	}

	data, err := c.httpGet(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if expectedSHA1 != "" && !sha1Match(data, expectedSHA1) {
		return nil, fmt.Errorf("%s: sha1 mismatch", rawURL)
	}
	if p != "" {
		if err := paths.WriteAtomic(p, data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

// FetchMutable retrieves a mutable metadata resource, using and updating the local cache.
func (c *Client) FetchMutable(ctx context.Context, rawURL string) ([]byte, error) {
	return c.fetchMutable(ctx, rawURL)
}

// FetchImmutable retrieves a resource and validates it against its expected SHA-1.
func (c *Client) FetchImmutable(ctx context.Context, rawURL, expectedSHA1 string) ([]byte, error) {
	return c.fetchImmutable(ctx, rawURL, expectedSHA1)
}

func (c *Client) httpGet(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: %w", rawURL, ErrNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", rawURL, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) cachePath(rawURL string) (string, error) {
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
	return filepath.Join(c.CacheDir, host, filepath.FromSlash(cleanPath)), nil
}

func sha1Match(data []byte, expected string) bool {
	sum := sha1.Sum(data)
	return strings.EqualFold(hex.EncodeToString(sum[:]), expected)
}
