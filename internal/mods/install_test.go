package mods

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zlauncher/internal/download"
	"zlauncher/internal/modrinth"
)

func newFakeModrinth(t *testing.T, routes map[string]any) (*modrinth.Client, *httptest.Server) {
	t.Helper()
	mux := http.NewServeMux()
	for path, body := range routes {
		body := body
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &modrinth.Client{HTTP: srv.Client(), BaseURL: srv.URL, UserAgent: "test"}, srv
}

func release(id, projectID, file string, deps ...modrinth.Dependency) modrinth.Version {
	return modrinth.Version{
		ID:            id,
		ProjectID:     projectID,
		VersionType:   "release",
		DatePublished: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Files:         []modrinth.File{{Filename: file, Primary: true, URL: "http://unused/" + file}},
		Dependencies:  deps,
	}
}

func TestPickVersion(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.AddDate(0, 5, 0)
	rel := modrinth.Version{ID: "rel", VersionType: "release", DatePublished: t0}
	beta := modrinth.Version{ID: "beta", VersionType: "beta", DatePublished: t1}

	if v, ok := PickVersion([]modrinth.Version{beta, rel}, nil); !ok || v.ID != "rel" {
		t.Fatalf("release should win over newer beta, got %q ok=%v", v.ID, ok)
	}
	beta2 := modrinth.Version{ID: "beta2", VersionType: "beta", DatePublished: t0}
	if v, ok := PickVersion([]modrinth.Version{beta2, beta}, nil); !ok || v.ID != "beta" {
		t.Fatalf("newest beta when no release, got %q ok=%v", v.ID, ok)
	}
	if _, ok := PickVersion(nil, nil); ok {
		t.Fatal("empty list should return false")
	}
	if _, ok := PickVersion([]modrinth.Version{rel}, func(modrinth.Version) bool { return false }); ok {
		t.Fatal("accept rejecting all should return false")
	}
}

func TestPlanInstallResolvesRequiredDeps(t *testing.T) {
	c, _ := newFakeModrinth(t, map[string]any{
		"/v2/project/MOD/version": []modrinth.Version{release("mv", "MOD", "mod.jar",
			modrinth.Dependency{ProjectID: "API", DependencyType: "required"},
			modrinth.Dependency{ProjectID: "OPT", DependencyType: "optional"})},
		"/v2/project/API/version": []modrinth.Version{release("av", "API", "api.jar")},
	})
	c.BaseURL += "/v2"

	plan, err := PlanInstall(context.Background(), c, "MOD", "26.4", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 2 || plan.Files[0].Filename != "mod.jar" || plan.Files[1].Filename != "api.jar" {
		t.Fatalf("files = %+v, want mod.jar then api.jar (no optional)", plan.Files)
	}
	if len(plan.Reenable) != 0 {
		t.Fatalf("reenable = %v, want none", plan.Reenable)
	}
}

func TestPlanInstallSkipsInstalledAndReenablesDisabled(t *testing.T) {
	c, _ := newFakeModrinth(t, map[string]any{
		"/v2/project/MOD/version": []modrinth.Version{release("mv", "MOD", "mod.jar",
			modrinth.Dependency{ProjectID: "API", DependencyType: "required"})},
	})
	c.BaseURL += "/v2"

	installed := []Mod{{ProjectID: "API", Enabled: false, File: "api.jar.disabled"}}
	plan, err := PlanInstall(context.Background(), c, "MOD", "26.4", installed)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 1 || plan.Files[0].Filename != "mod.jar" {
		t.Fatalf("files = %+v, want only mod.jar", plan.Files)
	}
	if len(plan.Reenable) != 1 || plan.Reenable[0] != "api.jar.disabled" {
		t.Fatalf("reenable = %v, want [api.jar.disabled]", plan.Reenable)
	}
}

func TestPlanInstallCycle(t *testing.T) {
	c, _ := newFakeModrinth(t, map[string]any{
		"/v2/project/MOD/version": []modrinth.Version{release("mv", "MOD", "mod.jar",
			modrinth.Dependency{ProjectID: "API", DependencyType: "required"})},
		"/v2/project/API/version": []modrinth.Version{release("av", "API", "api.jar",
			modrinth.Dependency{ProjectID: "MOD", DependencyType: "required"})},
	})
	c.BaseURL += "/v2"

	plan, err := PlanInstall(context.Background(), c, "MOD", "26.4", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 2 {
		t.Fatalf("files = %+v, want 2", plan.Files)
	}
}

func TestPlanInstallDepWithoutVersion(t *testing.T) {
	c, _ := newFakeModrinth(t, map[string]any{
		"/v2/project/MOD/version": []modrinth.Version{release("mv", "MOD", "mod.jar",
			modrinth.Dependency{ProjectID: "API", DependencyType: "required"})},
		"/v2/project/API/version": []modrinth.Version{},
		"/v2/projects":            []modrinth.Project{{ID: "API", Title: "Fabric API"}},
	})
	c.BaseURL += "/v2"

	_, err := PlanInstall(context.Background(), c, "MOD", "26.4", nil)
	var nv *NoVersionError
	if !errors.As(err, &nv) {
		t.Fatalf("err = %v, want *NoVersionError", err)
	}
	if !nv.Dependency {
		t.Fatal("NoVersionError.Dependency = false, want true")
	}
	want := "Dependência Fabric API não tem versão para Minecraft 26.4"
	if nv.Error() != want {
		t.Fatalf("message = %q, want %q", nv.Error(), want)
	}
}

func TestApplyInstallRefusesOverwrite(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("new"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	gameDir := t.TempDir()
	writeFile(t, filepath.Join(gameDir, "mods", "sodium.jar"), "other content")

	plan := InstallPlan{Files: []modrinth.File{{
		URL:      srv.URL + "/files/sodium.jar",
		Filename: "sodium.jar",
		Size:     3,
		Hashes:   modrinth.Hashes{SHA1: sha1Hex("new")},
	}}}
	dl := &download.Downloader{HTTP: srv.Client(), Backoff: []time.Duration{}}

	err := ApplyInstall(context.Background(), gameDir, dl, plan)
	if err == nil || !strings.Contains(err.Error(), "Já existe um arquivo sodium.jar") {
		t.Fatalf("err = %v, want overwrite refusal", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("server got %d file requests, want 0", hits.Load())
	}
}

func TestApplyInstallDownloadsAndReenables(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("jar"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	gameDir := t.TempDir()
	writeFile(t, filepath.Join(gameDir, "mods", "api.jar.disabled"), "old")
	plan := InstallPlan{
		Files: []modrinth.File{{
			URL:      srv.URL + "/files/mod.jar",
			Filename: "mod.jar",
			Size:     3,
			Hashes:   modrinth.Hashes{SHA1: sha1Hex("jar")},
		}},
		Reenable: []string{"api.jar.disabled"},
	}
	dl := &download.Downloader{HTTP: srv.Client(), Backoff: []time.Duration{}}

	if err := ApplyInstall(context.Background(), gameDir, dl, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, "mods", "mod.jar")); err != nil {
		t.Fatalf("mod.jar not downloaded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, "mods", "api.jar")); err != nil {
		t.Fatalf("api.jar not re-enabled: %v", err)
	}
}

func TestIdentifyUsesCacheAndSurvivesOffline(t *testing.T) {
	shaA, shaB := sha1Hex("A"), sha1Hex("B")
	cache := &Cache{Dir: t.TempDir()}
	if err := cache.Put(shaA, Info{ProjectID: "P", Title: "Mod A"}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	c := &modrinth.Client{HTTP: srv.Client(), BaseURL: srv.URL, UserAgent: "test"}
	srv.Close()

	out := Identify(context.Background(), c, cache, []Mod{
		{File: "a.jar", SHA1: shaA},
		{File: "b.jar", SHA1: shaB},
	})
	if len(out) != 2 {
		t.Fatalf("len = %d, want 2", len(out))
	}
	if out[0].Title != "Mod A" || out[0].ProjectID != "P" {
		t.Fatalf("cached mod = %+v", out[0])
	}
	if out[1].Title != "" {
		t.Fatalf("uncached mod title = %q, want empty", out[1].Title)
	}
}

func TestIdentifyFetchesAndCaches(t *testing.T) {
	shaA := sha1Hex("A")
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/version_files", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]modrinth.Version{
			shaA: {ID: "v1", ProjectID: "P", VersionNumber: "1.2.3"},
		})
	})
	mux.HandleFunc("/v2/projects", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]modrinth.Project{{ID: "P", Title: "Mod A", IconURL: "icon"}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := &modrinth.Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v2", UserAgent: "test"}
	cache := &Cache{Dir: t.TempDir()}

	out := Identify(context.Background(), c, cache, []Mod{{File: "a.jar", SHA1: shaA}})
	if out[0].Title != "Mod A" || out[0].IconURL != "icon" || out[0].VersionNumber != "1.2.3" || out[0].ProjectID != "P" {
		t.Fatalf("identified mod = %+v", out[0])
	}
	if info, ok := cache.Get(shaA); !ok || info.Title != "Mod A" {
		t.Fatalf("cache not filled: %+v ok=%v", info, ok)
	}
}
