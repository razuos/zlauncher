package instance

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestListAndCopyWorld(t *testing.T) {
	store := &Store{Root: t.TempDir()}
	a, err := store.Create(Instance{Name: "A", MinecraftVersion: "26.4", Loader: Loader{Type: "vanilla"}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.Create(Instance{Name: "B", MinecraftVersion: "26.4", Loader: Loader{Type: "vanilla"}})
	if err != nil {
		t.Fatal(err)
	}

	world := filepath.Join(store.GameDir(a.ID), "saves", "Mundo")
	mustWrite(t, filepath.Join(world, "level.dat"), "lvl")
	mustWrite(t, filepath.Join(world, "region", "r.0.0.mca"), "region")
	mustWrite(t, filepath.Join(world, "session.lock"), "lock")
	mustWrite(t, filepath.Join(store.GameDir(a.ID), "saves", "lixo", "x.txt"), "not a world")

	got, err := store.ListWorlds(a.ID)
	if err != nil || !reflect.DeepEqual(got, []string{"Mundo"}) {
		t.Fatalf("ListWorlds = %v, %v; want [Mundo]", got, err)
	}
	if got, err := store.ListWorlds(b.ID); err != nil || len(got) != 0 {
		t.Fatalf("ListWorlds empty = %v, %v", got, err)
	}

	name, err := store.CopyWorld(a.ID, "Mundo", b.ID)
	if err != nil || name != "Mundo" {
		t.Fatalf("CopyWorld = %q, %v", name, err)
	}
	dst := filepath.Join(store.GameDir(b.ID), "saves", "Mundo")
	if data, err := os.ReadFile(filepath.Join(dst, "region", "r.0.0.mca")); err != nil || string(data) != "region" {
		t.Fatalf("region not copied: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "session.lock")); !os.IsNotExist(err) {
		t.Fatalf("session.lock copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(world, "level.dat")); err != nil {
		t.Fatalf("source touched: %v", err)
	}

	if name, err := store.CopyWorld(a.ID, "Mundo", b.ID); err != nil || name != "Mundo (2)" {
		t.Fatalf("second CopyWorld = %q, %v; want Mundo (2)", name, err)
	}

	for _, bad := range []string{"..", "../x", "lixo", "nope", ""} {
		if _, err := store.CopyWorld(a.ID, bad, b.ID); err == nil {
			t.Errorf("CopyWorld(%q) succeeded, want error", bad)
		}
	}
}

func mustWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}
