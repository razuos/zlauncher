package javart

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"zlauncher/internal/download"
)

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

type fakeJavaServer struct {
	srv *httptest.Server

	mu         sync.Mutex
	version    string
	javaBytes  []byte
	libBytes   []byte
	manifestID string

	requests atomic.Int32
}

func newFakeJavaServer(t *testing.T, version string, javaBytes, libBytes []byte) *fakeJavaServer {
	t.Helper()
	f := &fakeJavaServer{
		version:    version,
		javaBytes:  javaBytes,
		libBytes:   libBytes,
		manifestID: "m1",
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/all.json", func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		f.mu.Lock()
		ver := f.version
		mid := f.manifestID
		mBytes := f.manifestJSON()
		f.mu.Unlock()

		all := map[string]any{
			"linux": map[string]any{
				"java-runtime-epsilon": []any{
					map[string]any{
						"manifest": map[string]any{
							"sha1": sha1Hex(mBytes),
							"size": len(mBytes),
							"url":  f.srv.URL + "/manifest/" + mid + ".json",
						},
						"version": map[string]any{
							"name": ver,
						},
					},
				},
			},
			"windows-x64": map[string]any{
				"java-runtime-epsilon": []any{
					map[string]any{
						"manifest": map[string]any{
							"sha1": sha1Hex(mBytes),
							"size": len(mBytes),
							"url":  f.srv.URL + "/manifest/" + mid + ".json",
						},
						"version": map[string]any{
							"name": ver,
						},
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(all)
	})

	mux.HandleFunc("/manifest/", func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		f.mu.Lock()
		mBytes := f.manifestJSON()
		f.mu.Unlock()
		_, _ = w.Write(mBytes)
	})

	mux.HandleFunc("/files/java", func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		f.mu.Lock()
		b := f.javaBytes
		f.mu.Unlock()
		_, _ = w.Write(b)
	})

	mux.HandleFunc("/files/lib.so", func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		f.mu.Lock()
		b := f.libBytes
		f.mu.Unlock()
		_, _ = w.Write(b)
	})

	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeJavaServer) manifestJSON() []byte {
	javaRel := "bin/java"
	if runtime.GOOS == "windows" {
		javaRel = "bin/javaw.exe"
	}
	m := map[string]any{
		"files": map[string]any{
			"conf": map[string]any{
				"type": "directory",
			},
			javaRel: map[string]any{
				"type":       "file",
				"executable": true,
				"downloads": map[string]any{
					"raw": map[string]any{
						"sha1": sha1Hex(f.javaBytes),
						"size": len(f.javaBytes),
						"url":  f.srv.URL + "/files/java",
					},
				},
			},
			"lib/libfoo.so.1": map[string]any{
				"type":       "file",
				"executable": false,
				"downloads": map[string]any{
					"raw": map[string]any{
						"sha1": sha1Hex(f.libBytes),
						"size": len(f.libBytes),
						"url":  f.srv.URL + "/files/lib.so",
					},
				},
			},
			"lib/libfoo.so": map[string]any{
				"type":   "link",
				"target": "libfoo.so.1",
			},
		},
	}
	b, _ := json.Marshal(m)
	return b
}

func newTestInstaller(t *testing.T, srv *httptest.Server) *Installer {
	t.Helper()
	root := t.TempDir()
	return &Installer{
		HTTP: srv.Client(),
		DL: &download.Downloader{
			HTTP:    srv.Client(),
			Backoff: []time.Duration{0, 0, 0},
		},
		RuntimesDir: filepath.Join(root, "runtimes"),
		CacheDir:    filepath.Join(root, "meta"),
		IndexURL:    srv.URL + "/all.json",
	}
}

func TestEnsureInstalls(t *testing.T) {
	javaContent := []byte("#!/bin/sh\necho java-25.0.1\n")
	libContent := []byte("libfoo-v1")
	fs := newFakeJavaServer(t, "25.0.1", javaContent, libContent)
	inst := newTestInstaller(t, fs.srv)

	var lastProgress download.Progress
	exe, err := inst.Ensure(context.Background(), "java-runtime-epsilon", func(p download.Progress) {
		lastProgress = p
	})
	if err != nil {
		t.Fatalf("Ensure failed: %v", err)
	}

	rtDir := filepath.Join(inst.RuntimesDir, "java-runtime-epsilon")
	wantExe := JavaExe(rtDir)
	if exe != wantExe {
		t.Fatalf("exe = %q, want %q", exe, wantExe)
	}

	// Directory created
	dirInfo, err := os.Stat(filepath.Join(rtDir, "conf"))
	if err != nil || !dirInfo.IsDir() {
		t.Fatalf("expected conf directory, err=%v", err)
	}

	// Java file exists with expected content and executable mode on linux
	gotJava, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read java exe: %v", err)
	}
	if string(gotJava) != string(javaContent) {
		t.Fatalf("java content = %q, want %q", gotJava, javaContent)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(exe)
		if err != nil {
			t.Fatalf("stat java exe: %v", err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("java mode = %o, want 755", info.Mode().Perm())
		}
	}

	// Library file exists
	gotLib, err := os.ReadFile(filepath.Join(rtDir, "lib", "libfoo.so.1"))
	if err != nil || string(gotLib) != string(libContent) {
		t.Fatalf("lib file = %q (err=%v), want %q", gotLib, err, libContent)
	}

	// Link points to target
	linkPath := filepath.Join(rtDir, "lib", "libfoo.so")
	if runtime.GOOS != "windows" {
		target, err := os.Readlink(linkPath)
		if err != nil {
			t.Fatalf("readlink: %v", err)
		}
		if target != "libfoo.so.1" {
			t.Fatalf("symlink target = %q, want %q", target, "libfoo.so.1")
		}
	} else {
		gotLink, err := os.ReadFile(linkPath)
		if err != nil || string(gotLink) != string(libContent) {
			t.Fatalf("copied link = %q (err=%v), want %q", gotLink, err, libContent)
		}
	}

	// .version written
	verBytes, err := os.ReadFile(filepath.Join(rtDir, ".version"))
	if err != nil {
		t.Fatalf("read .version: %v", err)
	}
	if strings.TrimSpace(string(verBytes)) != "25.0.1" {
		t.Fatalf(".version = %q, want %q", string(verBytes), "25.0.1")
	}

	if lastProgress.Total != 2 || lastProgress.Done != 2 {
		t.Fatalf("progress = %+v, want Done=2 Total=2", lastProgress)
	}
}

func TestEnsureIdempotentOffline(t *testing.T) {
	fs := newFakeJavaServer(t, "25.0.1", []byte("java-v1"), []byte("lib-v1"))
	inst := newTestInstaller(t, fs.srv)

	exe1, err := inst.Ensure(context.Background(), "java-runtime-epsilon", nil)
	if err != nil {
		t.Fatalf("1st Ensure failed: %v", err)
	}

	// Close server so any network request fails.
	fs.srv.Close()

	exe2, err := inst.Ensure(context.Background(), "java-runtime-epsilon", nil)
	if err != nil {
		t.Fatalf("2nd Ensure (offline) failed: %v", err)
	}
	if exe2 != exe1 {
		t.Fatalf("exe2 = %q, want %q", exe2, exe1)
	}
}

func TestEnsureReinstallsOnNewVersion(t *testing.T) {
	fs := newFakeJavaServer(t, "25.0.1", []byte("java-v1"), []byte("lib-v1"))
	inst := newTestInstaller(t, fs.srv)

	exe, err := inst.Ensure(context.Background(), "java-runtime-epsilon", nil)
	if err != nil {
		t.Fatalf("1st Ensure failed: %v", err)
	}

	// Update server to serve a new version and new file contents.
	fs.mu.Lock()
	fs.version = "25.0.2"
	fs.manifestID = "m2"
	fs.javaBytes = []byte("java-v2")
	fs.libBytes = []byte("lib-v2")
	fs.mu.Unlock()

	exe2, err := inst.Ensure(context.Background(), "java-runtime-epsilon", nil)
	if err != nil {
		t.Fatalf("2nd Ensure failed: %v", err)
	}
	if exe2 != exe {
		t.Fatalf("exe2 = %q, want %q", exe2, exe)
	}

	gotJava, err := os.ReadFile(exe2)
	if err != nil {
		t.Fatalf("read java exe: %v", err)
	}
	if string(gotJava) != "java-v2" {
		t.Fatalf("java content = %q, want %q", gotJava, "java-v2")
	}

	rtDir := filepath.Join(inst.RuntimesDir, "java-runtime-epsilon")
	verBytes, err := os.ReadFile(filepath.Join(rtDir, ".version"))
	if err != nil {
		t.Fatalf("read .version: %v", err)
	}
	if strings.TrimSpace(string(verBytes)) != "25.0.2" {
		t.Fatalf(".version = %q, want %q", string(verBytes), "25.0.2")
	}
}
