package instance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlug(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Survival com amigos", "survival-com-amigos"},
		{"Café ☕", "cafe"},
		{"???", "instancia"},
		{"", "instancia"},
		{strings.Repeat("a", 50), strings.Repeat("a", 32)},
		{"CON", "con"},
		{"  Olá---Mundo!  ", "ola-mundo"},
	}
	for _, tc := range cases {
		if got := Slug(tc.in); got != tc.want {
			t.Errorf("Slug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCreateListGetDelete(t *testing.T) {
	store := &Store{Root: t.TempDir()}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List empty: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("List empty len = %d, want 0", len(list))
	}

	t1 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	a, err := store.Create(Instance{
		Name:             "Beta",
		MinecraftVersion: "26.4",
		Loader:           Loader{Type: "vanilla"},
		MemoryMB:         4096,
	})
	if err != nil {
		t.Fatalf("Create a: %v", err)
	}
	if !strings.HasPrefix(a.ID, "beta-") || len(a.ID) != len("beta-")+4 {
		t.Fatalf("unexpected ID %q", a.ID)
	}
	if info, err := os.Stat(store.GameDir(a.ID)); err != nil || !info.IsDir() {
		t.Fatalf("GameDir not created: %v", err)
	}

	b, err := store.Create(Instance{
		Name:             "Alpha",
		MinecraftVersion: "26.4",
		Loader:           Loader{Type: "fabric", Version: "0.20.1"},
		MemoryMB:         4096,
		LastPlayedAt:     &t1,
	})
	if err != nil {
		t.Fatalf("Create b: %v", err)
	}

	c, err := store.Create(Instance{
		Name:             "Gamma",
		MinecraftVersion: "26.4",
		Loader:           Loader{Type: "vanilla"},
		MemoryMB:         2048,
		LastPlayedAt:     &t2,
	})
	if err != nil {
		t.Fatalf("Create c: %v", err)
	}

	d, err := store.Create(Instance{
		Name:             "Aardvark",
		MinecraftVersion: "26.4",
		Loader:           Loader{Type: "vanilla"},
		MemoryMB:         2048,
	})
	if err != nil {
		t.Fatalf("Create d: %v", err)
	}

	list, err = store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("List len = %d, want 4", len(list))
	}
	// Order: LastPlayedAt desc (Gamma t2, Alpha t1), then Name asc (Aardvark, Beta).
	wantOrder := []string{c.ID, b.ID, d.ID, a.ID}
	for i, wantID := range wantOrder {
		if list[i].ID != wantID {
			t.Errorf("list[%d].ID = %q, want %q", i, list[i].ID, wantID)
		}
	}

	got, err := store.Get(b.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ID != b.ID || got.Name != "Alpha" || got.Loader.Type != "fabric" || got.Loader.Version != "0.20.1" {
		t.Errorf("Get returned unexpected instance: %+v", got)
	}

	if err := store.Delete(b.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(b.ID); err == nil {
		t.Fatalf("Get after Delete should fail")
	}
	list, err = store.List()
	if err != nil {
		t.Fatalf("List after Delete: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("List after Delete len = %d, want 3", len(list))
	}
}

func TestSaveIsAtomicAndRoundTrips(t *testing.T) {
	store := &Store{Root: t.TempDir()}

	in, err := store.Create(Instance{
		Name:             "Survival com amigos",
		MinecraftVersion: "26.4",
		Loader:           Loader{Type: "fabric", Version: "0.20.1"},
		MemoryMB:         4096,
		ExtraJVMArgs:     []string{"-XX:+UseZGC"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	in.MemoryMB = 6144
	if err := store.Save(in); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Verify no temp files remain in the instance directory.
	entries, err := os.ReadDir(store.Dir(in.ID))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") || strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover temp file: %s", e.Name())
		}
	}

	raw, err := os.ReadFile(filepath.Join(store.Dir(in.ID), "instance.json"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("Unmarshal raw: %v", err)
	}
	if fv, ok := m["formatVersion"].(float64); !ok || fv != 1 {
		t.Errorf("formatVersion = %v, want 1", m["formatVersion"])
	}
	loaderObj, ok := m["loader"].(map[string]any)
	if !ok || loaderObj["type"] != "fabric" || loaderObj["version"] != "0.20.1" {
		t.Errorf("loader = %v, want {type:fabric, version:0.20.1}", m["loader"])
	}
	if _, hasID := m["ID"]; hasID {
		t.Errorf("ID should not be serialized in instance.json")
	}

	got, err := store.Get(in.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.MemoryMB != 6144 || len(got.ExtraJVMArgs) != 1 || got.ExtraJVMArgs[0] != "-XX:+UseZGC" {
		t.Errorf("round-trip mismatch: %+v", got)
	}
}

func TestUniqueName(t *testing.T) {
	store := &Store{Root: t.TempDir()}

	if got := store.UniqueName("Survival"); got != "Survival" {
		t.Fatalf("UniqueName empty = %q, want Survival", got)
	}
	if _, err := store.Create(Instance{Name: "Survival", MinecraftVersion: "26.4", Loader: Loader{Type: "vanilla"}}); err != nil {
		t.Fatal(err)
	}
	if got := store.UniqueName("Survival"); got != "Survival (2)" {
		t.Fatalf("UniqueName 2nd = %q, want Survival (2)", got)
	}
	if _, err := store.Create(Instance{Name: "Survival (2)", MinecraftVersion: "26.4", Loader: Loader{Type: "vanilla"}}); err != nil {
		t.Fatal(err)
	}
	if got := store.UniqueName("Survival"); got != "Survival (3)" {
		t.Fatalf("UniqueName 3rd = %q, want Survival (3)", got)
	}
}

func TestDuplicateSkipsLogs(t *testing.T) {
	store := &Store{Root: t.TempDir()}

	src, err := store.Create(Instance{
		Name:             "Original",
		MinecraftVersion: "26.4",
		Loader:           Loader{Type: "fabric", Version: "0.20.1"},
		MemoryMB:         4096,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Write files in minecraft/ and logs/
	modFile := filepath.Join(store.GameDir(src.ID), "mods", "example.jar")
	if err := os.MkdirAll(filepath.Dir(modFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modFile, []byte("jar-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(store.Dir(src.ID), "logs", "launcher-latest.log")
	if err := os.MkdirAll(filepath.Dir(logFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logFile, []byte("old log"), 0o644); err != nil {
		t.Fatal(err)
	}

	dup, err := store.Duplicate(src.ID, "Cópia")
	if err != nil {
		t.Fatalf("Duplicate: %v", err)
	}
	if dup.ID == src.ID {
		t.Fatalf("Duplicate reused ID %q", dup.ID)
	}
	if dup.Name != "Cópia" {
		t.Errorf("dup.Name = %q, want Cópia", dup.Name)
	}
	if dup.LastPlayedAt != nil {
		t.Errorf("dup.LastPlayedAt should be nil")
	}

	copiedMod, err := os.ReadFile(filepath.Join(store.GameDir(dup.ID), "mods", "example.jar"))
	if err != nil || string(copiedMod) != "jar-bytes" {
		t.Errorf("copied mod mismatch: %q, err=%v", copiedMod, err)
	}
	if _, err := os.Stat(filepath.Join(store.Dir(dup.ID), "logs")); !os.IsNotExist(err) {
		t.Errorf("logs/ should not be copied, stat err=%v", err)
	}
}

func TestValidPlayerName(t *testing.T) {
	cases := []struct {
		name string
		ok   bool
	}{
		{"Steve", true},
		{"ab", false},
		{"nome com espaço", false},
		{"12345678901234567", false},
		{"a_b_9", true},
		{"abc", true},
		{"1234567890123456", true},
		{"", false},
		{"Café", false},
	}
	for _, tc := range cases {
		if got := ValidPlayerName(tc.name); got != tc.ok {
			t.Errorf("ValidPlayerName(%q) = %v, want %v", tc.name, got, tc.ok)
		}
	}
}

func TestDefaultMemory(t *testing.T) {
	cases := []struct {
		total int
		want  int
	}{
		{8192, 2048},
		{16384, 4096},
		{32768, 6144},
		{4096, 2048},
		{18000, 4096},
	}
	for _, tc := range cases {
		if got := DefaultMemoryMB(tc.total); got != tc.want {
			t.Errorf("DefaultMemoryMB(%d) = %d, want %d", tc.total, got, tc.want)
		}
	}
}

func TestMaxMemoryAndSettings(t *testing.T) {
	if got := MaxMemoryMB(16384); got != 14336 {
		t.Errorf("MaxMemoryMB(16384) = %d, want 14336", got)
	}
	if got := MaxMemoryMB(3072); got != 2048 {
		t.Errorf("MaxMemoryMB(3072) = %d, want 2048", got)
	}
	if ram := TotalRAMMB(); ram <= 0 {
		t.Errorf("TotalRAMMB() = %d, want > 0", ram)
	}

	root := t.TempDir()
	s, err := LoadSettings(root)
	if err != nil {
		t.Fatalf("LoadSettings missing: %v", err)
	}
	if s.PlayerName != "" || s.DefaultMemoryMB < 2048 {
		t.Errorf("default settings unexpected: %+v", s)
	}

	s.PlayerName = "Steve"
	s.DefaultMemoryMB = 4096
	if err := SaveSettings(root, s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	s2, err := LoadSettings(root)
	if err != nil {
		t.Fatalf("LoadSettings saved: %v", err)
	}
	if s2.PlayerName != "Steve" || s2.DefaultMemoryMB != 4096 {
		t.Errorf("settings round-trip mismatch: %+v", s2)
	}
}
