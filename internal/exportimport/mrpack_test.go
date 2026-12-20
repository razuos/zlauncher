package exportimport

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"zlauncher/internal/instance"
	"zlauncher/internal/modrinth"
)

func sha1Hex(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}

func readZip(t *testing.T, path string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestExportMrpack(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}
	in, err := store.Create(instance.Instance{
		Name:             "Survival",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "fabric", Version: "0.20.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	gameDir := store.GameDir(in.ID)
	knownBody := "known-jar-bytes"
	knownSHA1 := sha1Hex([]byte(knownBody))
	knownSHA512Sum := sha512.Sum512([]byte(knownBody))
	writeFile(t, filepath.Join(gameDir, "mods", "known.jar"), knownBody)
	writeFile(t, filepath.Join(gameDir, "mods", "manual.jar"), "manual-jar")
	writeFile(t, filepath.Join(gameDir, "mods", "off.jar.disabled"), "off-jar")
	writeFile(t, filepath.Join(gameDir, "config", "a.toml"), "x = 1\n")
	writeFile(t, filepath.Join(gameDir, "options.txt"), "fov:90\n")
	writeFile(t, filepath.Join(gameDir, "saves", "W", "level.dat"), "world")

	var gotHashes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/version_files" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Hashes []string `json:"hashes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		gotHashes = body.Hashes
		// The decoy file comes first and must not be picked.
		resp := map[string]modrinth.Version{
			knownSHA1: {
				ProjectID: "X",
				Files: []modrinth.File{
					{URL: "https://cdn.modrinth.com/data/X/other.jar", Filename: "other.jar", Hashes: modrinth.Hashes{SHA1: "0000"}},
					{URL: "https://cdn.modrinth.com/data/X/known.jar", Filename: "known.jar", Hashes: modrinth.Hashes{SHA1: knownSHA1}},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := modrinth.New("zlauncher/test")
	c.BaseURL = srv.URL

	dest := filepath.Join(t.TempDir(), "out", "pack.mrpack")
	if err := ExportMrpack(context.Background(), store, in.ID, true, c, dest); err != nil {
		t.Fatalf("ExportMrpack: %v", err)
	}
	if len(gotHashes) != 2 {
		t.Fatalf("expected only enabled mods to be identified, got hashes %v", gotHashes)
	}

	entries := readZip(t, dest)
	var index MrpackIndex
	if err := json.Unmarshal([]byte(entries["modrinth.index.json"]), &index); err != nil {
		t.Fatalf("index json: %v", err)
	}
	if index.FormatVersion != 1 || index.Game != "minecraft" || index.Name != "Survival" || index.VersionID == "" {
		t.Fatalf("bad index header: %+v", index)
	}
	wantDeps := map[string]string{"minecraft": "26.4", "fabric-loader": "0.20.1"}
	if !reflect.DeepEqual(index.Dependencies, wantDeps) {
		t.Fatalf("dependencies = %v, want %v", index.Dependencies, wantDeps)
	}
	if len(index.Files) != 1 {
		t.Fatalf("files = %+v, want exactly one entry", index.Files)
	}
	f := index.Files[0]
	if f.Path != "mods/known.jar" {
		t.Errorf("path = %q", f.Path)
	}
	if f.Hashes["sha1"] != knownSHA1 {
		t.Errorf("sha1 = %q, want %q", f.Hashes["sha1"], knownSHA1)
	}
	wantSHA512 := hex.EncodeToString(knownSHA512Sum[:])
	if f.Hashes["sha512"] != wantSHA512 {
		t.Errorf("sha512 = %q, want %q", f.Hashes["sha512"], wantSHA512)
	}
	if f.FileSize != int64(len(knownBody)) {
		t.Errorf("fileSize = %d, want %d", f.FileSize, len(knownBody))
	}
	if !reflect.DeepEqual(f.Downloads, []string{"https://cdn.modrinth.com/data/X/known.jar"}) {
		t.Errorf("downloads = %v", f.Downloads)
	}

	for _, name := range []string{"overrides/mods/manual.jar", "overrides/mods/off.jar.disabled", "overrides/config/a.toml", "overrides/options.txt"} {
		if _, ok := entries[name]; !ok {
			t.Errorf("zip missing %s; entries: %v", name, keys(entries))
		}
	}
	if _, ok := entries["overrides/mods/known.jar"]; ok {
		t.Error("identified mod must not be copied to overrides")
	}
	for name := range entries {
		if strings.Contains(name, "saves") {
			t.Errorf("zip must not contain worlds: %s", name)
		}
	}
}

func TestExportMrpackOffline(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}
	in, err := store.Create(instance.Instance{
		Name:             "Survival",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "fabric", Version: "0.20.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(store.GameDir(in.ID), "mods", "known.jar"), "bytes")

	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // connection refused from here on

	c := modrinth.New("zlauncher/test")
	c.BaseURL = url

	dest := filepath.Join(t.TempDir(), "pack.mrpack")
	err = ExportMrpack(context.Background(), store, in.ID, false, c, dest)
	if !errors.Is(err, ErrOffline) {
		t.Fatalf("err = %v, want ErrOffline", err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("destination must not exist after failure, stat err = %v", statErr)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
