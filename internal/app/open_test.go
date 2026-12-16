package app

import (
	"os"
	"testing"

	"zlauncher/internal/instance"
)

func TestOpenInstanceDirAndLog(t *testing.T) {
	a, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	in, err := a.store.Create(instance.Instance{
		Name:             "Test",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "vanilla"},
		MemoryMB:         2048,
	})
	if err != nil {
		t.Fatal(err)
	}

	var gotTarget string
	var gotIsDir bool
	orig := openWithOS
	t.Cleanup(func() { openWithOS = orig })
	openWithOS = func(target string, isDir bool) error {
		gotTarget = target
		gotIsDir = isDir
		return nil
	}

	if err := a.OpenInstanceDir(in.ID); err != nil {
		t.Fatalf("OpenInstanceDir: %v", err)
	}
	if gotTarget != a.InstanceDir(in.ID) || !gotIsDir {
		t.Fatalf("OpenInstanceDir called with (%q, %v), want (%q, true)", gotTarget, gotIsDir, a.InstanceDir(in.ID))
	}

	if err := a.OpenLog(in.ID); err != nil {
		t.Fatalf("OpenLog: %v", err)
	}
	if gotTarget != a.LogPath(in.ID) || gotIsDir {
		t.Fatalf("OpenLog called with (%q, %v), want (%q, false)", gotTarget, gotIsDir, a.LogPath(in.ID))
	}
	if _, err := os.Stat(a.LogPath(in.ID)); err != nil {
		t.Fatalf("expected log file to be created: %v", err)
	}

	if err := a.OpenInstanceDir("nonexistent"); err == nil {
		t.Fatal("expected error for missing instance dir")
	}
	if err := a.OpenLog("nonexistent"); err == nil {
		t.Fatal("expected error for missing instance log")
	}
}
