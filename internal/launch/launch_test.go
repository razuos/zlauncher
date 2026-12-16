package launch

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"zlauncher/internal/download"
	"zlauncher/internal/javart"
	"zlauncher/internal/meta"
	"zlauncher/internal/profile"
)

func TestOfflineUUID(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"Steve", "5627dd98-e6be-3c21-b8a8-e92344183641"},
		{"Notch", "b50ad385-829d-3141-a216-7e7d7539ba7f"},
	}
	for _, tc := range tests {
		got := OfflineUUID(tc.name)
		if got != tc.want {
			t.Errorf("OfflineUUID(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func loadResolved(t *testing.T, withFabric bool) *profile.Resolved {
	t.Helper()
	vanillaBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "mojang-26.4.json"))
	if err != nil {
		t.Fatalf("read mojang fixture: %v", err)
	}
	vanilla, err := meta.ParseVersion(vanillaBytes)
	if err != nil {
		t.Fatalf("parse mojang fixture: %v", err)
	}

	var loader *meta.VersionJSON
	if withFabric {
		fabricBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fabric-0.20.1-26.4.json"))
		if err != nil {
			t.Fatalf("read fabric fixture: %v", err)
		}
		loader, err = meta.ParseVersion(fabricBytes)
		if err != nil {
			t.Fatalf("parse fabric fixture: %v", err)
		}
	}

	resolved, err := profile.Resolve(vanilla, loader, profile.Env{OS: "linux"})
	if err != nil {
		t.Fatalf("resolve profile: %v", err)
	}
	return resolved
}

func argAfter(t *testing.T, argv []string, flag string) string {
	t.Helper()
	idx := slices.Index(argv, flag)
	if idx == -1 || idx+1 >= len(argv) {
		t.Fatalf("flag %q with following value not found in argv: %q", flag, argv)
	}
	return argv[idx+1]
}

func TestBuildCommandVanilla(t *testing.T) {
	r := loadResolved(t, false)
	javaExe := "/data root/zl/runtimes/java-runtime-epsilon/bin/java"
	opts := Opts{
		Root:            "/data root/zl",
		InstanceID:      "dev",
		GameDir:         "/data root/zl/instances/dev/minecraft",
		PlayerName:      "Steve",
		MemoryMB:        4096,
		LauncherVersion: "0.1.0",
	}

	argv := BuildCommand(r, javaExe, opts)

	if len(argv) == 0 || argv[0] != javaExe {
		t.Fatalf("argv[0] = %q, want %q", argv[0], javaExe)
	}
	if !slices.Contains(argv, "-Xmx4096m") {
		t.Errorf("argv missing -Xmx4096m: %q", argv)
	}
	wantNativeArg := "-Djava.library.path=" + filepath.Join(opts.Root, "natives", "dev") + "/java"
	if !slices.Contains(argv, wantNativeArg) {
		t.Errorf("argv missing %q as a single element: %q", wantNativeArg, argv)
	}

	mainIdx := slices.Index(argv, "net.minecraft.client.main.Main")
	userIdx := slices.Index(argv, "--username")
	if mainIdx == -1 || userIdx == -1 || mainIdx >= userIdx {
		t.Errorf("expected mainClass (idx %d) before --username (idx %d)", mainIdx, userIdx)
	}

	if got := argAfter(t, argv, "--username"); got != "Steve" {
		t.Errorf("--username = %q, want %q", got, "Steve")
	}
	if got := argAfter(t, argv, "--uuid"); got != OfflineUUID("Steve") {
		t.Errorf("--uuid = %q, want %q", got, OfflineUUID("Steve"))
	}
	if got := argAfter(t, argv, "--accessToken"); got != "0" {
		t.Errorf("--accessToken = %q, want %q", got, "0")
	}
	if got := argAfter(t, argv, "--version"); got != "26.4" {
		t.Errorf("--version = %q, want %q", got, "26.4")
	}

	cp := argAfter(t, argv, "-cp")
	wantSuffix := filepath.Join(opts.Root, "versions", "26.4", "26.4.jar")
	if !strings.HasSuffix(cp, wantSuffix) {
		t.Errorf("-cp %q does not end with %q", cp, wantSuffix)
	}

	for _, a := range argv {
		if strings.Contains(a, "${") {
			t.Errorf("unexpanded placeholder in arg %q", a)
		}
	}
}

func TestBuildCommandFabricKeepsSpacedArg(t *testing.T) {
	r := loadResolved(t, true)
	argv := BuildCommand(r, "/opt/java/bin/java", Opts{
		Root:            "/tmp/zl",
		InstanceID:      "devfab",
		GameDir:         "/tmp/zl/instances/devfab/minecraft",
		PlayerName:      "Steve",
		MemoryMB:        4096,
		LauncherVersion: "0.1.0",
	})

	wantSpaced := "-DFabricMcEmu= net.minecraft.client.main.Main "
	if !slices.Contains(argv, wantSpaced) {
		t.Errorf("argv missing spaced arg %q: %q", wantSpaced, argv)
	}
	if !slices.Contains(argv, "net.fabricmc.loader.impl.launch.knot.KnotClient") {
		t.Errorf("argv missing Fabric KnotClient mainClass: %q", argv)
	}
	if got := argAfter(t, argv, "--version"); got != "fabric-loader-0.20.1-26.4" {
		t.Errorf("--version = %q, want %q", got, "fabric-loader-0.20.1-26.4")
	}
}

func sha1Hex(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

func TestPrepareOffline(t *testing.T) {
	libBytes := []byte("fake-library-jar")
	clientBytes := []byte("fake-client-jar")
	asset1Bytes := []byte("asset-one-data")
	asset2Bytes := []byte("asset-two-data")
	javaBytes := []byte("#!/bin/sh\necho fake-java\n")

	asset1Hash := sha1Hex(asset1Bytes)
	asset2Hash := sha1Hex(asset2Bytes)

	assetIndexJSON, err := json.Marshal(map[string]any{
		"objects": map[string]any{
			"sounds/a.ogg": map[string]any{"hash": asset1Hash, "size": len(asset1Bytes)},
			"sounds/b.ogg": map[string]any{"hash": asset2Hash, "size": len(asset2Bytes)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var srvURL string
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	javaRel := "bin/java"
	plat := "linux"
	if runtime.GOOS == "windows" {
		javaRel = "bin/javaw.exe"
		plat = "windows-x64"
	}

	javaManifestJSON, err := json.Marshal(map[string]any{
		"files": map[string]any{
			"bin": map[string]any{"type": "directory"},
			javaRel: map[string]any{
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
		plat: map[string]any{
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
			"totalSize": len(asset1Bytes) + len(asset2Bytes),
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
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(manifestJSON) })
	mux.HandleFunc("/versions/26.4.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(versionJSON) })
	mux.HandleFunc("/libs/demo-1.0.jar", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(libBytes) })
	mux.HandleFunc("/client.jar", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(clientBytes) })
	mux.HandleFunc("/assets/indexes/36.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(assetIndexJSON) })
	mux.HandleFunc(fmt.Sprintf("/objects/%s/%s", asset1Hash[:2], asset1Hash), func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(asset1Bytes) })
	mux.HandleFunc(fmt.Sprintf("/objects/%s/%s", asset2Hash[:2], asset2Hash), func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(asset2Bytes) })
	mux.HandleFunc("/java/all.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(javaAllJSON) })
	mux.HandleFunc("/java/manifest.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(javaManifestJSON) })
	mux.HandleFunc("/java/bin/java", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(javaBytes) })

	root := t.TempDir()
	dl := &download.Downloader{HTTP: srv.Client(), Backoff: []time.Duration{}}
	launcher := &Launcher{
		Root: root,
		Meta: &meta.Client{
			HTTP:              srv.Client(),
			CacheDir:          filepath.Join(root, "meta"),
			MojangManifestURL: srvURL + "/manifest.json",
		},
		DL: dl,
		Java: &javart.Installer{
			HTTP:        srv.Client(),
			DL:          dl,
			RuntimesDir: filepath.Join(root, "runtimes"),
			CacheDir:    filepath.Join(root, "meta"),
			IndexURL:    srvURL + "/java/all.json",
			Platform:    plat,
		},
		AssetsBase: srvURL + "/objects",
	}

	var phases []Phase
	resolved, javaExe, err := launcher.Prepare(context.Background(), Spec{
		MCVersion:  "26.4",
		LoaderType: "vanilla",
	}, func(p PrepareProgress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
	})
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if resolved.ID != "26.4" {
		t.Errorf("resolved.ID = %q, want 26.4", resolved.ID)
	}

	wantPaths := []string{
		javaExe,
		filepath.Join(root, "libraries", "com", "example", "demo", "1.0", "demo-1.0.jar"),
		filepath.Join(root, "versions", "26.4", "26.4.jar"),
		filepath.Join(root, "assets", "indexes", "36.json"),
		filepath.Join(root, "assets", "objects", asset1Hash[:2], asset1Hash),
		filepath.Join(root, "assets", "objects", asset2Hash[:2], asset2Hash),
	}
	for _, p := range wantPaths {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected file %q to exist: %v", p, err)
		}
	}

	wantPhases := []Phase{PhaseMetadata, PhaseJava, PhaseLibraries, PhaseClient, PhaseAssets}
	if !slices.Equal(phases, wantPhases) {
		t.Errorf("phases = %v, want %v", phases, wantPhases)
	}
}

func TestGameEnvGNOMEWaylandFallback(t *testing.T) {
	base := []string{"WAYLAND_DISPLAY=wayland-0", "DISPLAY=:0", "XDG_CURRENT_DESKTOP=ubuntu:GNOME"}

	got := gameEnv(base, "linux", false)
	if !slices.Contains(got, "SDL_VIDEO_DRIVER=x11") {
		t.Fatalf("expected SDL_VIDEO_DRIVER=x11, got %v", got)
	}
	if slices.Contains(base, "SDL_VIDEO_DRIVER=x11") {
		t.Fatalf("gameEnv mutated input slice")
	}

	// Unchanged when libdecor-cairo is present, non-GNOME, non-linux, no DISPLAY, or user already set SDL_VIDEO_DRIVER.
	cases := []struct {
		name  string
		env   []string
		goos  string
		cairo bool
	}{
		{"has cairo", base, "linux", true},
		{"windows", base, "windows", false},
		{"kde", []string{"WAYLAND_DISPLAY=wayland-0", "DISPLAY=:0", "XDG_CURRENT_DESKTOP=KDE"}, "linux", false},
		{"no display", []string{"WAYLAND_DISPLAY=wayland-0", "XDG_CURRENT_DESKTOP=GNOME"}, "linux", false},
		{"explicit driver", append(slices.Clone(base), "SDL_VIDEO_DRIVER=wayland"), "linux", false},
	}
	for _, tc := range cases {
		if got := gameEnv(tc.env, tc.goos, tc.cairo); slices.Contains(got, "SDL_VIDEO_DRIVER=x11") {
			t.Errorf("%s: unexpected x11 fallback in %v", tc.name, got)
		}
	}
}
