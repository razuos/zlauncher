package mods

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sha1Hex(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListMods(t *testing.T) {
	g := t.TempDir()
	m := Dir(g)
	writeFile(t, filepath.Join(m, "a.jar"), "A")
	writeFile(t, filepath.Join(m, "b.jar.disabled"), "B")
	writeFile(t, filepath.Join(m, "notes.txt"), "N")
	if err := os.MkdirAll(filepath.Join(m, "x.jar"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := List(g)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("List = %d items, want 2: %+v", len(got), got)
	}
	if got[0].File != "a.jar" || !got[0].Enabled || got[0].SHA1 != sha1Hex("A") {
		t.Errorf("a.jar = %+v", got[0])
	}
	if got[1].File != "b.jar.disabled" || got[1].Enabled {
		t.Errorf("b.jar.disabled = %+v", got[1])
	}
}

func TestListMissingDir(t *testing.T) {
	got, err := List(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []Mod{}) {
		t.Fatalf("List = %#v, want []Mod{}", got)
	}
}

func TestSetEnabled(t *testing.T) {
	g := t.TempDir()
	writeFile(t, filepath.Join(Dir(g), "a.jar"), "A")

	name, err := SetEnabled(g, "a.jar", false)
	if err != nil || name != "a.jar.disabled" {
		t.Fatalf("disable = %q, %v", name, err)
	}
	if _, err := os.Stat(filepath.Join(Dir(g), "a.jar.disabled")); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}

	name, err = SetEnabled(g, "a.jar.disabled", true)
	if err != nil || name != "a.jar" {
		t.Fatalf("enable = %q, %v", name, err)
	}

	name, err = SetEnabled(g, "a.jar", true)
	if err != nil || name != "a.jar" {
		t.Fatalf("no-op = %q, %v", name, err)
	}
}

func TestSetEnabledConflict(t *testing.T) {
	g := t.TempDir()
	writeFile(t, filepath.Join(Dir(g), "a.jar"), "A")
	writeFile(t, filepath.Join(Dir(g), "a.jar.disabled"), "B")

	_, err := SetEnabled(g, "a.jar", false)
	if err == nil || !strings.Contains(err.Error(), "Já existe") {
		t.Fatalf("err = %v, want Já existe", err)
	}
}

func TestRemoveRejectsBadNames(t *testing.T) {
	g := t.TempDir()
	writeFile(t, filepath.Join(Dir(g), "a.jar"), "A")
	writeFile(t, filepath.Join(Dir(g), "notes.txt"), "N")
	writeFile(t, filepath.Join(g, "instance.json"), "{}")

	for _, bad := range []string{"../instance.json", "notes.txt", "sub/a.jar"} {
		if err := Remove(g, bad); err == nil {
			t.Errorf("Remove(%q) = nil, want error", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(g, "instance.json")); err != nil {
		t.Errorf("instance.json was touched: %v", err)
	}

	if err := Remove(g, "a.jar"); err != nil {
		t.Fatalf("Remove(a.jar) = %v", err)
	}
	if _, err := os.Stat(filepath.Join(Dir(g), "a.jar")); !os.IsNotExist(err) {
		t.Errorf("a.jar still exists: %v", err)
	}
}

func TestCacheRoundTrip(t *testing.T) {
	c := &Cache{Dir: t.TempDir()}
	key := sha1Hex("A")
	in := Info{ProjectID: "P", Title: "Sodium"}

	if err := c.Put(key, in); err != nil {
		t.Fatal(err)
	}
	got, ok := c.Get(key)
	if !ok || got != in {
		t.Fatalf("Get = %+v, %v; want %+v, true", got, ok, in)
	}
	if _, ok := c.Get(sha1Hex("zzz")); ok {
		t.Error("Get(unknown) = true")
	}
	if _, ok := c.Get("../../etc/passwd"); ok {
		t.Error("Get with path separator = true")
	}
	if err := c.Put("../evil", in); err == nil {
		t.Error("Put with invalid sha1 = nil error")
	}
}

func TestListKeepsUnhashableJar(t *testing.T) {
	g := t.TempDir()
	writeFile(t, filepath.Join(Dir(g), "ok.jar"), "ok")
	// A symlink to a directory is not IsDir() in ReadDir, but reading it fails.
	if err := os.Symlink(t.TempDir(), filepath.Join(Dir(g), "bad.jar")); err != nil {
		t.Skip("symlinks unavailable")
	}
	list, err := List(g)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].File != "bad.jar" || list[0].SHA1 != "" || list[1].SHA1 != sha1Hex("ok") {
		t.Fatalf("list = %+v", list)
	}
}
