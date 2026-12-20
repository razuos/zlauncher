//go:build linux

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"zlauncher/internal/launch"
	"zlauncher/internal/modrinth"
	"zlauncher/internal/mods"
)

// newModTestApp returns a test app whose Modrinth client points at srv and whose downloads fail fast.
func newModTestApp(t *testing.T, srv *httptest.Server) *App {
	t.Helper()
	a, _ := newTestApp(t, "#!/bin/sh\nexit 0\n")
	a.modrinth.BaseURL = srv.URL
	a.modDL.Backoff = []time.Duration{}
	return a
}

func createModInstance(t *testing.T, a *App, loader string) string {
	t.Helper()
	req := InstanceRequest{Name: "F", MinecraftVersion: "26.4", LoaderType: loader}
	if loader == "fabric" {
		req.LoaderVersion = "0.20.1"
	}
	inst, err := a.CreateInstance(req)
	if err != nil {
		t.Fatalf("CreateInstance: %v", err)
	}
	return inst.ID
}

func wantErr(t *testing.T, err error, msg string) {
	t.Helper()
	if err == nil || err.Error() != msg {
		t.Fatalf("error = %v, want %q", err, msg)
	}
}

func TestModsRequireFabric(t *testing.T) {
	srv := httptest.NewServer(http.NewServeMux())
	defer srv.Close()
	a := newModTestApp(t, srv)
	id := createModInstance(t, a, "vanilla")

	_, err := a.ListMods(id)
	wantErr(t, err, "Mods só funcionam em instâncias Fabric")
}

func TestModOpsBlockedWhileRunning(t *testing.T) {
	srv := httptest.NewServer(http.NewServeMux())
	defer srv.Close()
	a := newModTestApp(t, srv)
	id := createModInstance(t, a, "fabric")

	a.mu.Lock()
	a.running[id] = &launch.Process{}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.running, id)
		a.mu.Unlock()
	}()

	wantErr(t, a.RemoveMod(id, "x.jar"), "Feche o jogo para alterar os mods")
}

func TestModOpsConcurrent(t *testing.T) {
	srv := httptest.NewServer(http.NewServeMux())
	defer srv.Close()
	a := newModTestApp(t, srv)
	id := createModInstance(t, a, "fabric")

	a.mu.Lock()
	a.modOps[id] = true
	a.mu.Unlock()

	wantErr(t, a.SetModEnabled(id, "x.jar", false), "Aguarde a operação atual terminar")
}

func TestModrinthErrorMessages(t *testing.T) {
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer busy.Close()
	a := newModTestApp(t, busy)
	id := createModInstance(t, a, "fabric")

	_, err := a.SearchMods(id, "sodium")
	wantErr(t, err, "O Modrinth não respondeu. Tente de novo em instantes.")

	closed := httptest.NewServer(http.NewServeMux())
	closedURL := closed.URL
	closed.Close()
	a.modrinth.BaseURL = closedURL

	_, err = a.SearchMods(id, "sodium")
	wantErr(t, err, "Sem conexão com o Modrinth")
}

func TestInstallModEndToEnd(t *testing.T) {
	jar := []byte("fake-mod-jar")
	sha := sha1Hex(jar)

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()

	version := map[string]any{
		"id":             "V1",
		"project_id":     "P1",
		"version_number": "1.0",
		"version_type":   "release",
		"date_published": "2026-01-01T00:00:00Z",
		"files": []map[string]any{{
			"url":      srv.URL + "/cdn/demo-1.0.jar",
			"filename": "demo-1.0.jar",
			"primary":  true,
			"size":     len(jar),
			"hashes":   map[string]any{"sha1": sha},
		}},
		"dependencies": []any{},
	}
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/project/P1/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, []any{version})
	})
	mux.HandleFunc("/version_files", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{sha: version})
	})
	mux.HandleFunc("/projects", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, []any{map[string]any{"id": "P1", "slug": "demo", "title": "Demo"}})
	})
	mux.HandleFunc("/cdn/demo-1.0.jar", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(jar) })

	a := newModTestApp(t, srv)
	id := createModInstance(t, a, "fabric")

	if err := a.InstallMod(id, "P1"); err != nil {
		t.Fatalf("InstallMod: %v", err)
	}
	list, err := a.ListMods(id)
	if err != nil {
		t.Fatalf("ListMods: %v", err)
	}
	for _, m := range list {
		if m.File == "demo-1.0.jar" && m.ProjectID == "P1" {
			return
		}
	}
	t.Fatalf("installed mod not listed with ProjectID; got %+v", list)
}

func TestModrinthErrorClassification(t *testing.T) {
	generic := "Não foi possível concluir a operação. Veja o log para mais detalhes."
	for _, err := range []error{
		errors.New("open /x: permission denied"),
		errors.New("download u: sha1 mismatch: got a, want b"),
		errors.New("download u: http status 404"),
	} {
		wantErr(t, modrinthError(err), generic)
	}
	wantErr(t, modrinthError(&modrinth.StatusError{Code: 500}), "O Modrinth não respondeu. Tente de novo em instantes.")
	wantErr(t, modrinthError(fmt.Errorf("x: %w", modrinth.ErrNotFound)), "O Modrinth não respondeu. Tente de novo em instantes.")
	wantErr(t, modrinthError(&url.Error{Op: "Get", URL: "u", Err: errors.New("dial")}), "Sem conexão com o Modrinth")
	wantErr(t, modrinthError(errors.New("Já existe um arquivo a.jar na pasta de mods")), "Já existe um arquivo a.jar na pasta de mods")
}

func TestInstallModAbortsWhenIdentifyFails(t *testing.T) {
	var projectReqs atomic.Int32
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/version_files", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	mux.HandleFunc("/project/", func(w http.ResponseWriter, r *http.Request) { projectReqs.Add(1) })

	a := newModTestApp(t, srv)
	id := createModInstance(t, a, "fabric")
	if err := os.MkdirAll(mods.Dir(a.store.GameDir(id)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mods.Dir(a.store.GameDir(id)), "a.jar"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}

	wantErr(t, a.InstallMod(id, "P1"), "O Modrinth não respondeu. Tente de novo em instantes.")
	if projectReqs.Load() != 0 {
		t.Fatal("must not plan after a failed identification")
	}
}

func TestPlayBlockedWhileModOp(t *testing.T) {
	srv := httptest.NewServer(http.NewServeMux())
	defer srv.Close()
	a := newModTestApp(t, srv)
	id := createModInstance(t, a, "fabric")
	if err := a.SetPlayerName("Steve"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.modOps[id] = true
	a.mu.Unlock()
	wantErr(t, a.Play(id), "Aguarde a operação atual terminar")
}
