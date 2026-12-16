package meta

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatalf("read testdata/%s: %v", name, err)
	}
	return b
}

func sha1Sum(b []byte) string {
	h := sha1.Sum(b)
	return hex.EncodeToString(h[:])
}

func newTestManifestJSON(t *testing.T, baseURL, sha264 string) []byte {
	t.Helper()
	m := map[string]any{
		"latest": map[string]string{
			"release":  "26.4",
			"snapshot": "26w50a",
		},
		"versions": []map[string]any{
			{
				"id":          "26w50a",
				"type":        "snapshot",
				"url":         baseURL + "/versions/26w50a.json",
				"sha1":        "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				"releaseTime": "2026-12-10T12:00:00Z",
			},
			{
				"id":          "26.4",
				"type":        "release",
				"url":         baseURL + "/versions/26.4.json",
				"sha1":        sha264,
				"releaseTime": "2026-12-01T12:00:00Z",
			},
			{
				"id":          "26.3",
				"type":        "release",
				"url":         baseURL + "/versions/26.3.json",
				"sha1":        "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
				"releaseTime": "2026-09-01T12:00:00Z",
			},
			{
				"id":          "1.21",
				"type":        "release",
				"url":         baseURL + "/versions/1.21.json",
				"sha1":        "cccccccccccccccccccccccccccccccccccccccc",
				"releaseTime": "2024-06-13T08:24:03Z",
			},
			{
				"id":          "1.20.6",
				"type":        "release",
				"url":         baseURL + "/versions/1.20.6.json",
				"sha1":        "dddddddddddddddddddddddddddddddddddddddd",
				"releaseTime": "2024-04-29T11:37:52Z",
			},
		},
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return b
}

func newTestClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	c := NewClient(t.TempDir())
	c.HTTP = srv.Client()
	c.MojangManifestURL = srv.URL + "/mc/game/version_manifest_v2.json"
	c.FabricBase = srv.URL + "/v2"
	return c
}

func TestReleasesFilter(t *testing.T) {
	v264 := readTestdata(t, "mojang-26.4.json")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mc/game/version_manifest_v2.json" {
			w.Write(newTestManifestJSON(t, srv.URL, sha1Sum(v264)))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	releases, err := c.Releases(context.Background())
	if err != nil {
		t.Fatalf("Releases: %v", err)
	}

	var got []string
	for _, v := range releases {
		got = append(got, v.ID)
	}
	want := []string{"26.4", "26.3", "1.21"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Releases IDs = %v, want %v", got, want)
	}
}

func TestManifestFallsBackToCache(t *testing.T) {
	v264 := readTestdata(t, "mojang-26.4.json")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(newTestManifestJSON(t, srv.URL, sha1Sum(v264)))
	}))

	c := newTestClient(t, srv)
	first, err := c.Manifest(context.Background())
	if err != nil {
		t.Fatalf("first Manifest: %v", err)
	}

	srv.Close()

	second, err := c.Manifest(context.Background())
	if err != nil {
		t.Fatalf("second Manifest (cached): %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("cached manifest mismatch:\ngot:  %+v\nwant: %+v", second, first)
	}
}

func TestManifestNoCacheNoNet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	c := newTestClient(t, srv)
	srv.Close()

	if _, err := c.Manifest(context.Background()); err == nil {
		t.Fatal("want error when offline without cache, got nil")
	}
}

func TestVersionCachedNoNetwork(t *testing.T) {
	v264 := readTestdata(t, "mojang-26.4.json")
	var reqs atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs.Add(1)
		switch r.URL.Path {
		case "/mc/game/version_manifest_v2.json":
			w.Write(newTestManifestJSON(t, srv.URL, sha1Sum(v264)))
		case "/versions/26.4.json":
			w.Write(v264)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	v1, err := c.Version(context.Background(), "26.4")
	if err != nil {
		t.Fatalf("first Version: %v", err)
	}
	if v1.ID != "26.4" {
		t.Fatalf("Version.ID = %q, want 26.4", v1.ID)
	}

	afterFirst := reqs.Load()
	v2, err := c.Version(context.Background(), "26.4")
	if err != nil {
		t.Fatalf("second Version: %v", err)
	}
	if v2.ID != "26.4" {
		t.Fatalf("second Version.ID = %q, want 26.4", v2.ID)
	}
	if got := reqs.Load() - afterFirst; got != 0 {
		t.Fatalf("second Version made %d network requests, want 0", got)
	}
}

func TestVersionSha1Mismatch(t *testing.T) {
	v264 := readTestdata(t, "mojang-26.4.json")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mc/game/version_manifest_v2.json":
			w.Write(newTestManifestJSON(t, srv.URL, "0000000000000000000000000000000000000000"))
		case "/versions/26.4.json":
			w.Write(v264)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.Version(context.Background(), "26.4"); err == nil {
		t.Fatal("want error on sha1 mismatch, got nil")
	}
}

func TestFabricGames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/versions/game" {
			w.Write([]byte(`[{"version":"26.4","stable":true},{"version":"26.3","stable":true}]`))
			return
		}
		http.NotFound(w, r)
	}))

	c := newTestClient(t, srv)
	got, err := c.FabricGames(context.Background())
	if err != nil {
		t.Fatalf("FabricGames: %v", err)
	}
	want := []string{"26.4", "26.3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FabricGames = %v, want %v", got, want)
	}

	srv.Close()

	cached, err := c.FabricGames(context.Background())
	if err != nil {
		t.Fatalf("FabricGames (cached): %v", err)
	}
	if !reflect.DeepEqual(cached, want) {
		t.Fatalf("FabricGames (cached) = %v, want %v", cached, want)
	}
}

func TestLoadersAndProfile(t *testing.T) {
	fabricProfile := readTestdata(t, "fabric-0.20.1-26.4.json")
	var profileReqs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/versions/loader/26.4":
			w.Write([]byte(`[{"loader":{"version":"0.20.2","stable":false}},{"loader":{"version":"0.20.1","stable":true}}]`))
		case "/v2/versions/loader/empty":
			w.Write([]byte(`[]`))
		case "/v2/versions/loader/26.4/0.20.1/profile/json":
			profileReqs.Add(1)
			w.Write(fabricProfile)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)

	loaders, err := c.Loaders(context.Background(), "26.4")
	if err != nil {
		t.Fatalf("Loaders: %v", err)
	}
	wantLoaders := []LoaderVersion{
		{Version: "0.20.2", Stable: false},
		{Version: "0.20.1", Stable: true},
	}
	if !reflect.DeepEqual(loaders, wantLoaders) {
		t.Fatalf("Loaders = %+v, want %+v", loaders, wantLoaders)
	}

	if _, err := c.Loaders(context.Background(), "empty"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty Loaders err = %v, want ErrNotFound", err)
	}
	if _, err := c.Loaders(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 Loaders err = %v, want ErrNotFound", err)
	}

	p1, err := c.LoaderProfile(context.Background(), "26.4", "0.20.1")
	if err != nil {
		t.Fatalf("LoaderProfile: %v", err)
	}
	if p1.ID != "fabric-loader-0.20.1-26.4" {
		t.Fatalf("LoaderProfile.ID = %q, want fabric-loader-0.20.1-26.4", p1.ID)
	}
	p2, err := c.LoaderProfile(context.Background(), "26.4", "0.20.1")
	if err != nil {
		t.Fatalf("second LoaderProfile: %v", err)
	}
	if p2.ID != p1.ID {
		t.Fatalf("second LoaderProfile.ID = %q, want %q", p2.ID, p1.ID)
	}
	if profileReqs.Load() != 1 {
		t.Fatalf("LoaderProfile made %d network requests, want 1", profileReqs.Load())
	}
}

func TestLoaderProfile404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := c.LoaderProfile(ctx, "26.4", "0.99.0")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("LoaderProfile 404 err = %v, want ErrNotFound", err)
	}
}
