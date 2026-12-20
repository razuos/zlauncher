//go:build linux

package app

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"zlauncher/internal/download"
	"zlauncher/internal/i18n"
	"zlauncher/internal/instance"
	"zlauncher/internal/javart"
	"zlauncher/internal/launch"
	"zlauncher/internal/meta"
)

func sha1Hex(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

type eventCollector struct {
	mu     sync.Mutex
	events []Event
	ch     chan Event
}

func newEventCollector() *eventCollector {
	return &eventCollector{ch: make(chan Event, 128)}
}

func (c *eventCollector) emit(e Event) {
	c.mu.Lock()
	c.events = append(c.events, e)
	c.mu.Unlock()
	select {
	case c.ch <- e:
	default:
	}
}

func (c *eventCollector) waitFor(t *testing.T, name string, timeout time.Duration) Event {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case e := <-c.ch:
			if e.Name == name {
				return e
			}
		case <-deadline:
			c.mu.Lock()
			got := append([]Event(nil), c.events...)
			c.mu.Unlock()
			t.Fatalf("timed out waiting for event %q; got %+v", name, got)
		}
	}
}

func (c *eventCollector) snapshot() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Event(nil), c.events...)
}

func newTestApp(t *testing.T, javaScript string) (*App, *eventCollector) {
	t.Helper()

	libBytes := []byte("fake-library-jar")
	fabricLibBytes := []byte("fake-fabric-loader-jar")
	clientBytes := []byte("fake-client-jar")
	assetBytes := []byte("asset-one-data")
	javaBytes := []byte(javaScript)

	assetHash := sha1Hex(assetBytes)
	assetIndexJSON, err := json.Marshal(map[string]any{
		"objects": map[string]any{
			"sounds/a.ogg": map[string]any{"hash": assetHash, "size": len(assetBytes)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	srvURL := srv.URL

	javaManifestJSON, err := json.Marshal(map[string]any{
		"files": map[string]any{
			"bin": map[string]any{"type": "directory"},
			"bin/java": map[string]any{
				"type":       "file",
				"executable": true,
				"downloads": map[string]any{
					"raw": map[string]any{
						"url":  srvURL + "/java/bin/java",
						"sha1": sha1Hex(javaBytes),
						"size": len(javaBytes),
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	javaAllJSON, err := json.Marshal(map[string]any{
		"linux": map[string]any{
			"java-runtime-test": []map[string]any{
				{
					"manifest": map[string]any{
						"url":  srvURL + "/java/manifest.json",
						"sha1": sha1Hex(javaManifestJSON),
						"size": len(javaManifestJSON),
					},
					"version": map[string]any{"name": "25.0.1"},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	versionJSON, err := json.Marshal(map[string]any{
		"id":        "26.4",
		"mainClass": "net.minecraft.client.main.Main",
		"type":      "release",
		"javaVersion": map[string]any{
			"component":    "java-runtime-test",
			"majorVersion": 25,
		},
		"assetIndex": map[string]any{
			"id":        "36",
			"sha1":      sha1Hex(assetIndexJSON),
			"url":       srvURL + "/assets/indexes/36.json",
			"size":      len(assetIndexJSON),
			"totalSize": len(assetBytes),
		},
		"downloads": map[string]any{
			"client": map[string]any{
				"sha1": sha1Hex(clientBytes),
				"size": len(clientBytes),
				"url":  srvURL + "/client.jar",
			},
		},
		"libraries": []map[string]any{
			{
				"name": "com.example:demo:1.0",
				"downloads": map[string]any{
					"artifact": map[string]any{
						"path": "com/example/demo/1.0/demo-1.0.jar",
						"sha1": sha1Hex(libBytes),
						"size": len(libBytes),
						"url":  srvURL + "/libs/demo-1.0.jar",
					},
				},
			},
		},
		"arguments": map[string]any{
			"jvm":  []any{"-cp", "${classpath}"},
			"game": []any{"--username", "${auth_player_name}"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	manifestJSON, err := json.Marshal(map[string]any{
		"latest": map[string]any{"release": "26.4"},
		"versions": []map[string]any{
			{
				"id":          "26.4",
				"type":        "release",
				"url":         srvURL + "/versions/26.4.json",
				"sha1":        sha1Hex(versionJSON),
				"releaseTime": "2026-12-15T00:00:00Z",
			},
			{
				"id":          "1.21",
				"type":        "release",
				"url":         srvURL + "/versions/1.21.json",
				"sha1":        sha1Hex(versionJSON),
				"releaseTime": "2024-06-13T00:00:00Z",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	fabricGamesJSON, err := json.Marshal([]map[string]any{
		{"version": "26.4", "stable": true},
	})
	if err != nil {
		t.Fatal(err)
	}

	fabricLoadersJSON, err := json.Marshal([]map[string]any{
		{"loader": map[string]any{"version": "0.20.2-beta", "stable": false}},
		{"loader": map[string]any{"version": "0.20.1", "stable": true}},
	})
	if err != nil {
		t.Fatal(err)
	}

	fabricProfileJSON, err := json.Marshal(map[string]any{
		"id":           "fabric-loader-0.20.1-26.4",
		"inheritsFrom": "26.4",
		"mainClass":    "net.fabricmc.loader.impl.launch.knot.KnotClient",
		"arguments": map[string]any{
			"jvm":  []any{"-DFabricMcEmu= net.minecraft.client.main.Main "},
			"game": []any{},
		},
		"libraries": []map[string]any{
			{
				"name": "net.fabricmc:fabric-loader:0.20.1",
				"url":  srvURL + "/maven/",
				"sha1": sha1Hex(fabricLibBytes),
				"size": len(fabricLibBytes),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(manifestJSON) })
	mux.HandleFunc("/versions/26.4.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(versionJSON) })
	mux.HandleFunc("/libs/demo-1.0.jar", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(libBytes) })
	mux.HandleFunc("/maven/net/fabricmc/fabric-loader/0.20.1/fabric-loader-0.20.1.jar", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(fabricLibBytes) })
	mux.HandleFunc("/client.jar", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(clientBytes) })
	mux.HandleFunc("/assets/indexes/36.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(assetIndexJSON) })
	mux.HandleFunc(fmt.Sprintf("/objects/%s/%s", assetHash[:2], assetHash), func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(assetBytes) })
	mux.HandleFunc("/java/all.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(javaAllJSON) })
	mux.HandleFunc("/java/manifest.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(javaManifestJSON) })
	mux.HandleFunc("/java/bin/java", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(javaBytes) })
	mux.HandleFunc("/fabric/versions/game", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(fabricGamesJSON) })
	mux.HandleFunc("/fabric/versions/loader/26.4", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(fabricLoadersJSON) })
	mux.HandleFunc("/fabric/versions/loader/26.4/0.20.1/profile/json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(fabricProfileJSON) })

	root := t.TempDir()
	collector := newEventCollector()
	a, err := New(root, collector.emit)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	dl := &download.Downloader{HTTP: srv.Client(), Backoff: []time.Duration{}}
	a.launcher = &launch.Launcher{
		Root: root,
		Meta: &meta.Client{
			HTTP:              srv.Client(),
			CacheDir:          filepath.Join(root, "meta"),
			MojangManifestURL: srvURL + "/manifest.json",
			FabricBase:        srvURL + "/fabric",
		},
		DL: dl,
		Java: &javart.Installer{
			HTTP:        srv.Client(),
			DL:          dl,
			RuntimesDir: filepath.Join(root, "runtimes"),
			CacheDir:    filepath.Join(root, "meta"),
			IndexURL:    srvURL + "/java/all.json",
			Platform:    "linux",
		},
		AssetsBase: srvURL + "/objects",
	}

	return a, collector
}

func TestPlayEmitsSequence(t *testing.T) {
	a, col := newTestApp(t, "#!/bin/sh\nexit 0\n")
	if err := a.SetPlayerName("Steve"); err != nil {
		t.Fatalf("SetPlayerName: %v", err)
	}
	inst, err := a.CreateInstance(InstanceRequest{
		Name:             "Vanilla",
		MinecraftVersion: "26.4",
		LoaderType:       "vanilla",
	})
	if err != nil {
		t.Fatalf("CreateInstance: %v", err)
	}

	if err := a.Play(inst.ID); err != nil {
		t.Fatalf("Play: %v", err)
	}

	exited := col.waitFor(t, "game:exited", 10*time.Second)
	data, ok := exited.Data.(GameExitedEvent)
	if !ok {
		t.Fatalf("game:exited data type = %T, want GameExitedEvent", exited.Data)
	}
	if data.ID != inst.ID || data.Code != 0 || data.Crashed {
		t.Fatalf("game:exited = %+v, want {ID:%s Code:0 Crashed:false}", data, inst.ID)
	}

	events := col.snapshot()
	var sawProgress, sawStarted, sawExited bool
	startedIdx, exitedIdx := -1, -1
	for i, e := range events {
		switch e.Name {
		case "prepare:progress":
			sawProgress = true
		case "game:started":
			sawStarted = true
			startedIdx = i
		case "game:exited":
			sawExited = true
			exitedIdx = i
		}
	}
	if !sawProgress || !sawStarted || !sawExited {
		t.Fatalf("missing expected events: progress=%v started=%v exited=%v (events=%+v)", sawProgress, sawStarted, sawExited, events)
	}
	if startedIdx >= exitedIdx {
		t.Fatalf("expected game:started (%d) before game:exited (%d)", startedIdx, exitedIdx)
	}
}

func TestPlayCrashDetected(t *testing.T) {
	a, col := newTestApp(t, "#!/bin/sh\nexit 1\n")
	if err := a.SetPlayerName("Steve"); err != nil {
		t.Fatalf("SetPlayerName: %v", err)
	}
	inst, err := a.CreateInstance(InstanceRequest{
		Name:             "Crashy",
		MinecraftVersion: "26.4",
		LoaderType:       "vanilla",
	})
	if err != nil {
		t.Fatalf("CreateInstance: %v", err)
	}

	if err := a.Play(inst.ID); err != nil {
		t.Fatalf("Play: %v", err)
	}

	exited := col.waitFor(t, "game:exited", 10*time.Second)
	data, ok := exited.Data.(GameExitedEvent)
	if !ok {
		t.Fatalf("game:exited data type = %T, want GameExitedEvent", exited.Data)
	}
	if data.Code != 1 || !data.Crashed {
		t.Fatalf("game:exited = %+v, want Code=1 Crashed=true", data)
	}
}

func TestForceStopNotCrash(t *testing.T) {
	a, col := newTestApp(t, "#!/bin/sh\nexec sleep 30\n")
	if err := a.SetPlayerName("Steve"); err != nil {
		t.Fatalf("SetPlayerName: %v", err)
	}
	inst, err := a.CreateInstance(InstanceRequest{
		Name:             "LongRun",
		MinecraftVersion: "26.4",
		LoaderType:       "vanilla",
	})
	if err != nil {
		t.Fatalf("CreateInstance: %v", err)
	}

	if err := a.Play(inst.ID); err != nil {
		t.Fatalf("Play: %v", err)
	}

	col.waitFor(t, "game:started", 10*time.Second)

	if err := a.ForceStop(inst.ID); err != nil {
		t.Fatalf("ForceStop: %v", err)
	}

	exited := col.waitFor(t, "game:exited", 10*time.Second)
	data, ok := exited.Data.(GameExitedEvent)
	if !ok {
		t.Fatalf("game:exited data type = %T, want GameExitedEvent", exited.Data)
	}
	if data.Crashed {
		t.Fatalf("game:exited = %+v, want Crashed=false after ForceStop", data)
	}
}

func TestPlayRejectsInvalidName(t *testing.T) {
	a, _ := newTestApp(t, "#!/bin/sh\nexit 0\n")
	inst, err := a.CreateInstance(InstanceRequest{
		Name:             "Vanilla",
		MinecraftVersion: "26.4",
		LoaderType:       "vanilla",
	})
	if err != nil {
		t.Fatalf("CreateInstance: %v", err)
	}

	// Player name is initially empty (invalid).
	if err := a.Play(inst.ID); err == nil {
		t.Fatal("Play succeeded with empty player name, want error")
	}
	if err := a.SetPlayerName("bad name!"); err == nil {
		t.Fatal("SetPlayerName accepted invalid name, want error")
	}
}

func TestPlayRejectsWhileRunning(t *testing.T) {
	a, col := newTestApp(t, "#!/bin/sh\nexec sleep 30\n")
	if err := a.SetPlayerName("Steve"); err != nil {
		t.Fatalf("SetPlayerName: %v", err)
	}
	inst, err := a.CreateInstance(InstanceRequest{
		Name:             "Busy",
		MinecraftVersion: "26.4",
		LoaderType:       "vanilla",
	})
	if err != nil {
		t.Fatalf("CreateInstance: %v", err)
	}

	if err := a.Play(inst.ID); err != nil {
		t.Fatalf("Play: %v", err)
	}
	col.waitFor(t, "game:started", 10*time.Second)
	t.Cleanup(func() {
		_ = a.ForceStop(inst.ID)
	})

	if err := a.Play(inst.ID); err == nil {
		t.Fatal("second Play while running succeeded, want error")
	}
	if err := a.DeleteInstance(inst.ID); err == nil {
		t.Fatal("DeleteInstance while running succeeded, want error")
	}

	_ = a.ForceStop(inst.ID)
	col.waitFor(t, "game:exited", 10*time.Second)
}

func TestLoaderFallbackOn404(t *testing.T) {
	a, col := newTestApp(t, "#!/bin/sh\nexit 0\n")
	if err := a.SetPlayerName("Steve"); err != nil {
		t.Fatalf("SetPlayerName: %v", err)
	}
	// Create a Fabric instance pinned to a loader version that 404s on the server.
	created, err := a.store.Create(instance.Instance{
		Name:             "FabricOld",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "fabric", Version: "0.19.0"},
		MemoryMB:         2048,
	})
	if err != nil {
		t.Fatalf("store.Create: %v", err)
	}

	if err := a.Play(created.ID); err != nil {
		t.Fatalf("Play: %v", err)
	}

	exited := col.waitFor(t, "game:exited", 10*time.Second)
	data := exited.Data.(GameExitedEvent)
	if data.Code != 0 || data.Crashed {
		t.Fatalf("game:exited = %+v, want clean exit", data)
	}

	// Verify instance.json was updated to the first stable loader ("0.20.1").
	updated, err := a.store.Get(created.ID)
	if err != nil {
		t.Fatalf("store.Get: %v", err)
	}
	if updated.Loader.Version != "0.20.1" {
		t.Fatalf("updated Loader.Version = %q, want %q", updated.Loader.Version, "0.20.1")
	}

	// Verify warning event was emitted.
	var sawWarning bool
	for _, e := range col.snapshot() {
		if e.Name == "error" {
			if errEv, ok := e.Data.(ErrorEvent); ok && errEv.Warning && errEv.ID == created.ID {
				sawWarning = true
			}
		}
	}
	if !sawWarning {
		t.Fatalf("expected non-blocking warning error event; got %+v", col.snapshot())
	}
}

func TestEnsureFirstInstance(t *testing.T) {
	a, _ := newTestApp(t, "#!/bin/sh\nexit 0\n")

	if err := a.EnsureFirstInstance(context.Background()); err != nil {
		t.Fatalf("first EnsureFirstInstance: %v", err)
	}
	list, err := a.ListInstances()
	if err != nil {
		t.Fatalf("ListInstances: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("len(list) = %d, want 1", len(list))
	}
	if list[0].Name != "Minecraft 26.4" || list[0].MinecraftVersion != "26.4" || list[0].LoaderType != "vanilla" {
		t.Fatalf("unexpected first instance: %+v", list[0])
	}

	// Second call must not create another instance.
	if err := a.EnsureFirstInstance(context.Background()); err != nil {
		t.Fatalf("second EnsureFirstInstance: %v", err)
	}
	list, err = a.ListInstances()
	if err != nil {
		t.Fatalf("ListInstances: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("len(list) after second EnsureFirstInstance = %d, want 1", len(list))
	}
}

func TestSetLocalePersistsToSettings(t *testing.T) {
	prev := i18n.Locale()
	t.Cleanup(func() { i18n.SetLocale(prev) })
	root := t.TempDir()
	a, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLocale("en-US"); err != nil {
		t.Fatal(err)
	}
	s, err := instance.LoadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	if s.Locale != "en-US" {
		t.Fatalf("saved locale = %q, want en-US", s.Locale)
	}
	if err := a.SetLocale("xx"); err != nil {
		t.Fatal(err)
	}
	if s, _ = instance.LoadSettings(root); s.Locale != "pt-BR" {
		t.Fatalf("saved locale after invalid = %q, want pt-BR", s.Locale)
	}
	i18n.SetLocale("pt-BR")
	if err := instance.SaveSettings(root, &instance.Settings{PlayerName: "Steve", Locale: "en-US"}); err != nil {
		t.Fatal(err)
	}
	if _, err := New(root, nil); err != nil {
		t.Fatal(err)
	}
	if got := i18n.Locale(); got != "en-US" {
		t.Fatalf("locale after New = %q, want en-US", got)
	}
}
