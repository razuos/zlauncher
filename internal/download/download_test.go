package download

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sha1Hex(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

func testDownloader(srv *httptest.Server) *Downloader {
	return &Downloader{
		HTTP:    srv.Client(),
		Workers: 4,
		Backoff: []time.Duration{0, 0, 0},
	}
}

func TestDownloadsAndVerifies(t *testing.T) {
	files := make(map[string][]byte, 20)
	for i := range 20 {
		name := fmt.Sprintf("/file-%02d.bin", i)
		files[name] = []byte(fmt.Sprintf("payload-%02d-content", i))
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dir := t.TempDir()
	items := make([]Item, 0, 20)
	for i := range 20 {
		name := fmt.Sprintf("/file-%02d.bin", i)
		dest := filepath.Join(dir, "sub", fmt.Sprintf("file-%02d.bin", i))
		items = append(items, Item{
			URL:  srv.URL + name,
			Dest: dest,
			SHA1: sha1Hex(files[name]),
		})
	}

	var last Progress
	dl := testDownloader(srv)
	if err := dl.Run(context.Background(), items, func(p Progress) { last = p }); err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if last.Done != 20 || last.Total != 20 {
		t.Fatalf("final progress = %+v, want {20 20}", last)
	}

	for i, it := range items {
		name := fmt.Sprintf("/file-%02d.bin", i)
		got, err := os.ReadFile(it.Dest)
		if err != nil {
			t.Fatalf("read %s: %v", it.Dest, err)
		}
		if string(got) != string(files[name]) {
			t.Fatalf("file %s content = %q, want %q", it.Dest, got, files[name])
		}
		if _, err := os.Stat(it.Dest + ".part"); !os.IsNotExist(err) {
			t.Fatalf("leftover .part file for %s", it.Dest)
		}
	}
}

func TestSkipsExistingValid(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("good"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "existing.bin")
	content := []byte("good")
	if err := os.WriteFile(dest, content, 0o644); err != nil {
		t.Fatal(err)
	}

	dl := testDownloader(srv)
	err := dl.Run(context.Background(), []Item{{
		URL:  srv.URL + "/existing.bin",
		Dest: dest,
		SHA1: sha1Hex(content),
	}}, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("server got %d requests, want 0", hits.Load())
	}
}

func TestReplacesCorruptExisting(t *testing.T) {
	want := []byte("valid-content")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(want)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "corrupt.bin")
	if err := os.WriteFile(dest, []byte("corrupt-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	dl := testDownloader(srv)
	err := dl.Run(context.Background(), []Item{{
		URL:  srv.URL + "/corrupt.bin",
		Dest: dest,
		SHA1: sha1Hex(want),
	}}, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

func TestRetryAfter500(t *testing.T) {
	var calls atomic.Int32
	want := []byte("recovered")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(want)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "retry.bin")
	dl := testDownloader(srv)
	err := dl.Run(context.Background(), []Item{{
		URL:  srv.URL + "/retry.bin",
		Dest: dest,
		SHA1: sha1Hex(want),
	}}, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("server calls = %d, want 2", calls.Load())
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

func TestShaMismatchFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("wrong-payload"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "bad.bin")
	url := srv.URL + "/bad.bin"
	dl := testDownloader(srv)
	err := dl.Run(context.Background(), []Item{{
		URL:  url,
		Dest: dest,
		SHA1: sha1Hex([]byte("expected-payload")),
	}}, nil)
	if err == nil {
		t.Fatal("want error on sha1 mismatch")
	}
	if !strings.Contains(err.Error(), url) {
		t.Fatalf("error %q does not contain URL %q", err.Error(), url)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("Dest should not exist after mismatch")
	}
}

func TestStalePartIgnored(t *testing.T) {
	want := []byte("fresh-data")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(want)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "stale.bin")
	if err := os.WriteFile(dest+".part", []byte("old-garbage-longer-than-fresh-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	dl := testDownloader(srv)
	err := dl.Run(context.Background(), []Item{{
		URL:  srv.URL + "/stale.bin",
		Dest: dest,
		SHA1: sha1Hex(want),
	}}, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("content = %q, want %q", got, want)
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Fatalf("leftover .part file")
	}
}

func TestNoShaSkipIfNonEmpty(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("server-data"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "nosha.bin")
	if err := os.WriteFile(dest, []byte("non-empty"), 0o644); err != nil {
		t.Fatal(err)
	}

	dl := testDownloader(srv)
	err := dl.Run(context.Background(), []Item{{
		URL:  srv.URL + "/nosha.bin",
		Dest: dest,
		SHA1: "",
	}}, nil)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("server got %d requests, want 0", hits.Load())
	}
}

func TestCancel(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()

	dl := testDownloader(srv)
	start := time.Now()
	err := dl.Run(ctx, []Item{{
		URL:  srv.URL + "/slow.bin",
		Dest: filepath.Join(t.TempDir(), "slow.bin"),
	}}, nil)
	elapsed := time.Since(start)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("cancel took %v, want fast return", elapsed)
	}
}

func TestOversizedBodyFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "big.bin")
	err := testDownloader(srv).Run(context.Background(), []Item{{URL: srv.URL + "/big.bin", Dest: dest, Size: 4}}, nil)
	if err == nil {
		t.Fatal("want error when body exceeds Item.Size")
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatal("Dest should not exist after oversized body")
	}
}
