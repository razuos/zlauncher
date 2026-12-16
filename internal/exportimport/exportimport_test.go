package exportimport

import (
	"archive/zip"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zlauncher/internal/instance"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFileStr(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func makeTestZip(t *testing.T, path string, entries []struct {
	name string
	body string
	mode fs.FileMode
}) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func validManifestJSON(t *testing.T, in instance.Instance) string {
	t.Helper()
	payload := struct {
		instance.Instance
		ExportedBy string `json:"exportedBy"`
	}{
		Instance:   in,
		ExportedBy: "zlauncher 0.1.0",
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func assertNoInstancesDirEntries(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "instances"))
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no entries in instances dir, got %d (%s)", len(entries), entries[0].Name())
	}
}

func TestRoundTrip(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}

	orig, err := store.Create(instance.Instance{
		Name:             "Survival",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "fabric", Version: "0.20.1"},
		MemoryMB:         2048,
		ExtraJVMArgs:     []string{"-XX:+UseG1GC"},
	})
	if err != nil {
		t.Fatal(err)
	}

	gameDir := store.GameDir(orig.ID)
	writeFile(t, filepath.Join(gameDir, "mods", "a.jar"), "jar-bytes")
	writeFile(t, filepath.Join(gameDir, "config", "x.toml"), "key = 1\n")
	writeFile(t, filepath.Join(gameDir, "options.txt"), "fov:90\n")
	writeFile(t, filepath.Join(gameDir, "saves", "w", "level.dat"), "world")
	writeFile(t, filepath.Join(store.Dir(orig.ID), "logs", "l.txt"), "log-root")
	writeFile(t, filepath.Join(gameDir, "logs", "latest.log"), "log-game")

	zipPath := filepath.Join(t.TempDir(), "survival.zip")
	err = Export(store, orig.ID, ExportOptions{IncludeOptions: true, IncludeSaves: false}, zipPath, "0.1.0")
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}

	imp, err := Import(store, zipPath)
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	if imp.ID == orig.ID {
		t.Fatalf("expected new instance ID, got same %q", imp.ID)
	}
	if imp.Name != "Survival (2)" {
		t.Fatalf("got name %q, want %q", imp.Name, "Survival (2)")
	}
	if imp.MinecraftVersion != "26.4" || imp.Loader.Type != "fabric" || imp.Loader.Version != "0.20.1" {
		t.Fatalf("unexpected imported metadata: %+v", imp)
	}
	if len(imp.ExtraJVMArgs) != 1 || imp.ExtraJVMArgs[0] != "-XX:+UseG1GC" {
		t.Fatalf("unexpected extraJvmArgs: %v", imp.ExtraJVMArgs)
	}

	impGame := store.GameDir(imp.ID)
	if got := readFileStr(t, filepath.Join(impGame, "mods", "a.jar")); got != "jar-bytes" {
		t.Fatalf("mods/a.jar = %q", got)
	}
	if got := readFileStr(t, filepath.Join(impGame, "config", "x.toml")); got != "key = 1\n" {
		t.Fatalf("config/x.toml = %q", got)
	}
	if got := readFileStr(t, filepath.Join(impGame, "options.txt")); got != "fov:90\n" {
		t.Fatalf("options.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(impGame, "saves", "w", "level.dat")); !os.IsNotExist(err) {
		t.Fatalf("expected saves to be excluded, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(store.Dir(imp.ID), "logs", "l.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected logs to be excluded, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(impGame, "logs", "latest.log")); !os.IsNotExist(err) {
		t.Fatalf("expected minecraft/logs to be excluded, stat err = %v", err)
	}
}

func TestExportUsesForwardSlashes(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}

	in, err := store.Create(instance.Instance{
		Name:             "Pack",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "vanilla"},
		MemoryMB:         2048,
	})
	if err != nil {
		t.Fatal(err)
	}
	gameDir := store.GameDir(in.ID)
	writeFile(t, filepath.Join(gameDir, "mods", "sub", "m.jar"), "mod")
	writeFile(t, filepath.Join(gameDir, "resourcepacks", "rp.zip"), "rp")
	writeFile(t, filepath.Join(gameDir, "shaderpacks", "sp.zip"), "sp")
	writeFile(t, filepath.Join(gameDir, "options.txt"), "lang:pt_br\n")

	zipPath := filepath.Join(t.TempDir(), "pack.zip")
	if err := Export(store, in.ID, ExportOptions{IncludeOptions: true}, zipPath, "0.1.0"); err != nil {
		t.Fatalf("Export failed: %v", err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	seen := map[string]bool{}
	for _, f := range zr.File {
		if strings.Contains(f.Name, `\`) {
			t.Fatalf("zip entry contains backslash: %q", f.Name)
		}
		seen[f.Name] = true
	}
	for _, want := range []string{
		"zlauncher-instance.json",
		"minecraft/mods/sub/m.jar",
		"minecraft/resourcepacks/rp.zip",
		"minecraft/shaderpacks/sp.zip",
		"minecraft/options.txt",
	} {
		if !seen[want] {
			t.Fatalf("missing expected zip entry %q (seen: %v)", want, seen)
		}
	}
}

func TestImportRejectsZipSlip(t *testing.T) {
	manifest := validManifestJSON(t, instance.Instance{
		FormatVersion:    1,
		Name:             "Evil",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "vanilla"},
		MemoryMB:         2048,
	})

	cases := []string{
		"minecraft/../../evil.txt",
		"/abs.txt",
		"C:/x.txt",
		`minecraft\..\evil`,
	}

	for _, badName := range cases {
		t.Run(badName, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, "root")
			store := &instance.Store{Root: root}

			zipPath := filepath.Join(t.TempDir(), "evil.zip")
			makeTestZip(t, zipPath, []struct {
				name string
				body string
				mode fs.FileMode
			}{
				{name: "zlauncher-instance.json", body: manifest, mode: 0o644},
				{name: badName, body: "pwned", mode: 0o644},
			})

			if _, err := Import(store, zipPath); err == nil {
				t.Fatalf("expected error for %q, got nil", badName)
			}

			if _, err := os.Stat(filepath.Join(parent, "evil.txt")); !os.IsNotExist(err) {
				t.Fatalf("evil.txt was written outside root")
			}
			if _, err := os.Stat(filepath.Join(root, "evil.txt")); !os.IsNotExist(err) {
				t.Fatalf("evil.txt was written into root")
			}
			assertNoInstancesDirEntries(t, root)
		})
	}
}

func TestImportRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}

	manifest := validManifestJSON(t, instance.Instance{
		FormatVersion:    1,
		Name:             "Sym",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "vanilla"},
		MemoryMB:         2048,
	})

	zipPath := filepath.Join(t.TempDir(), "sym.zip")
	makeTestZip(t, zipPath, []struct {
		name string
		body string
		mode fs.FileMode
	}{
		{name: "zlauncher-instance.json", body: manifest, mode: 0o644},
		{name: "minecraft/mods/link.jar", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777},
	})

	if _, err := Import(store, zipPath); err == nil {
		t.Fatal("expected error for symlink entry, got nil")
	}
	assertNoInstancesDirEntries(t, root)
}

func TestImportRejectsMissingManifest(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}

	zipPath := filepath.Join(t.TempDir(), "nomanifest.zip")
	makeTestZip(t, zipPath, []struct {
		name string
		body string
		mode fs.FileMode
	}{
		{name: "minecraft/options.txt", body: "fov:70\n", mode: 0o644},
	})

	if _, err := Import(store, zipPath); err == nil {
		t.Fatal("expected error for missing manifest, got nil")
	}
	assertNoInstancesDirEntries(t, root)
}

func TestImportRejectsUnknownLoader(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}

	manifest := validManifestJSON(t, instance.Instance{
		FormatVersion:    1,
		Name:             "ForgePack",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "forge", Version: "1.0"},
		MemoryMB:         2048,
	})

	zipPath := filepath.Join(t.TempDir(), "forge.zip")
	makeTestZip(t, zipPath, []struct {
		name string
		body string
		mode fs.FileMode
	}{
		{name: "zlauncher-instance.json", body: manifest, mode: 0o644},
	})

	if _, err := Import(store, zipPath); err == nil {
		t.Fatal("expected error for unknown loader, got nil")
	}
	assertNoInstancesDirEntries(t, root)
}

func TestImportClampsMemory(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}

	manifest := validManifestJSON(t, instance.Instance{
		FormatVersion:    1,
		Name:             "BigMem",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "vanilla"},
		MemoryMB:         1024 * 1024,
	})

	zipPath := filepath.Join(t.TempDir(), "bigmem.zip")
	makeTestZip(t, zipPath, []struct {
		name string
		body string
		mode fs.FileMode
	}{
		{name: "zlauncher-instance.json", body: manifest, mode: 0o644},
	})

	imp, err := Import(store, zipPath)
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	wantMax := instance.MaxMemoryMB(instance.TotalRAMMB())
	if imp.MemoryMB != wantMax {
		t.Fatalf("got MemoryMB %d, want %d", imp.MemoryMB, wantMax)
	}
}
