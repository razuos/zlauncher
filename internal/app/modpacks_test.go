//go:build linux

package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// mrpackBytes builds a minimal .mrpack for mc with no files.
func mrpackBytes(t *testing.T, mc string) []byte {
	t.Helper()
	idx, err := json.Marshal(map[string]any{
		"formatVersion": 1,
		"game":          "minecraft",
		"versionId":     "1",
		"name":          "Pack do servidor",
		"files":         []any{},
		"dependencies":  map[string]string{"minecraft": mc, "fabric-loader": "0.20.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("modrinth.index.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(idx); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// newModpackTestApp serves project P9: versions (built with the server URL) and the .mrpack at /cdn/pack.mrpack.
func newModpackTestApp(t *testing.T, versions func(packURL string) []map[string]any, pack []byte, packStatus int) *App {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/project/P9/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(versions(srv.URL + "/cdn/pack.mrpack"))
	})
	mux.HandleFunc("/cdn/pack.mrpack", func(w http.ResponseWriter, r *http.Request) {
		if packStatus != http.StatusOK {
			w.WriteHeader(packStatus)
			return
		}
		_, _ = w.Write(pack)
	})
	return newModTestApp(t, srv)
}

// modpackVersion is a Modrinth version of P9 whose primary file is the .mrpack at url.
func modpackVersion(url, vType string, gameVersions []string, pack []byte, date string) map[string]any {
	return map[string]any{
		"id":             vType + "-" + gameVersions[0],
		"project_id":     "P9",
		"version_number": "1",
		"version_type":   vType,
		"date_published": date,
		"game_versions":  gameVersions,
		"loaders":        []string{"fabric"},
		"files": []map[string]any{{
			"url":      url,
			"filename": "pack.mrpack",
			"primary":  true,
			"size":     len(pack),
			"hashes":   map[string]any{"sha1": sha1Hex(pack)},
		}},
		"dependencies": []any{},
	}
}

func TestInstallModpackPicksCompatibleRelease(t *testing.T) {
	pack := mrpackBytes(t, "26.4")
	a := newModpackTestApp(t, func(u string) []map[string]any {
		return []map[string]any{
			modpackVersion(u, "release", []string{"1.20.1"}, pack, "2026-03-01T00:00:00Z"),
			modpackVersion(u, "beta", []string{"26.4"}, pack, "2026-02-01T00:00:00Z"),
		}
	}, pack, http.StatusOK)
	in, err := a.InstallModpack("P9", "")
	if err != nil {
		t.Fatalf("InstallModpack: %v", err)
	}
	if in.MinecraftVersion != "26.4" || in.LoaderType != "fabric" {
		t.Fatalf("instance = %+v, want 26.4 fabric", in)
	}
}

func TestInstallModpackNoCompatibleVersion(t *testing.T) {
	pack := mrpackBytes(t, "1.20.1")
	a := newModpackTestApp(t, func(u string) []map[string]any {
		return []map[string]any{modpackVersion(u, "release", []string{"1.20.1"}, pack, "2026-03-01T00:00:00Z")}
	}, pack, http.StatusOK)
	_, err := a.InstallModpack("P9", "")
	wantErr(t, err, "Este modpack não tem versão compatível com o zlauncher.")
}

func TestInstallModpackRemovesTempFile(t *testing.T) {
	pack := mrpackBytes(t, "26.4")
	a := newModpackTestApp(t, func(u string) []map[string]any {
		return []map[string]any{modpackVersion(u, "release", []string{"26.4"}, pack, "2026-03-01T00:00:00Z")}
	}, pack, http.StatusInternalServerError)
	if _, err := a.InstallModpack("P9", ""); err == nil {
		t.Fatal("InstallModpack succeeded, want download error")
	}
	left, _ := filepath.Glob(filepath.Join(a.root, "tmp", "modpack-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}

func TestInstallModpackCustomName(t *testing.T) {
	pack := mrpackBytes(t, "26.4")
	a := newModpackTestApp(t, func(u string) []map[string]any {
		return []map[string]any{modpackVersion(u, "release", []string{"26.4"}, pack, "2026-03-01T00:00:00Z")}
	}, pack, http.StatusOK)
	in, err := a.InstallModpack("P9", "  Meu pack ")
	if err != nil {
		t.Fatalf("InstallModpack: %v", err)
	}
	if in.Name != "Meu pack" {
		t.Fatalf("name = %q, want %q", in.Name, "Meu pack")
	}
	saved, err := a.store.Get(in.ID)
	if err != nil || saved.Name != "Meu pack" {
		t.Fatalf("saved = %+v, %v; want name Meu pack", saved, err)
	}
}

func TestSearchModpacksBlankQuery(t *testing.T) {
	srv := httptest.NewServer(http.NewServeMux())
	defer srv.Close()
	a := newModTestApp(t, srv)
	hits, err := a.SearchModpacks("   ")
	if err != nil || len(hits) != 0 {
		t.Fatalf("SearchModpacks blank = %v, %v; want empty, nil", hits, err)
	}
}
