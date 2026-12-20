package download

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

const progressThrottle = 100 * time.Millisecond

var (
	defaultBackoff    = []time.Duration{1 * time.Second, 3 * time.Second, 9 * time.Second}
	defaultHTTPClient = &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   16,
		},
	}
)

type Item struct {
	URL, Dest, SHA1 string
	Size            int64
}

type Progress struct {
	Done, Total int
}

type Downloader struct {
	HTTP    *http.Client
	Workers int             // 0 → 8
	Backoff []time.Duration // nil → {1s, 3s, 9s}
}

// WithCheckRedirect returns a copy of d whose HTTP client calls check on every redirect.
func (d *Downloader) WithCheckRedirect(check func(*http.Request, []*http.Request) error) *Downloader {
	c := *defaultHTTPClient
	if d.HTTP != nil {
		c = *d.HTTP
	}
	c.CheckRedirect = check
	nd := *d
	nd.HTTP = &c
	return &nd
}

func (d *Downloader) Run(ctx context.Context, items []Item, onProgress func(Progress)) error {
	workers := d.Workers
	if workers <= 0 {
		workers = 8
	}
	backoff := d.Backoff
	if backoff == nil {
		backoff = defaultBackoff
	}
	client := d.HTTP
	if client == nil {
		client = defaultHTTPClient
	}

	total := len(items)
	if total == 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if onProgress != nil {
			onProgress(Progress{Done: 0, Total: 0})
		}
		return nil
	}

	var (
		mu       sync.Mutex
		done     int
		lastEmit time.Time
	)

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(workers)

	for _, item := range items {
		if gctx.Err() != nil {
			break
		}
		g.Go(func() error {
			if err := fetchWithRetry(gctx, client, item, backoff); err != nil {
				return err
			}
			mu.Lock()
			done++
			now := time.Now()
			if onProgress != nil && now.Sub(lastEmit) >= progressThrottle {
				lastEmit = now
				onProgress(Progress{Done: done, Total: total})
			}
			mu.Unlock()
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(Progress{Done: done, Total: total})
	}
	return nil
}

func fetchWithRetry(ctx context.Context, client *http.Client, item Item, backoff []time.Duration) error {
	if isValid(item.Dest, item.SHA1, item.Size) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(item.Dest), 0o755); err != nil {
		return fmt.Errorf("download %s: %w", item.URL, err)
	}

	var lastErr error
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		lastErr = fetchOnce(ctx, client, item)
		if lastErr == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt >= len(backoff) {
			return fmt.Errorf("download %s: %w", item.URL, lastErr)
		}
		if wait := backoff[attempt]; wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
	}
}

func fetchOnce(ctx context.Context, client *http.Client, item Item) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, item.URL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http status %d", resp.StatusCode)
	}

	partPath := item.Dest + ".part"
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	var dst io.Writer = f
	var h hash.Hash
	if item.SHA1 != "" {
		h = sha1.New()
		dst = io.MultiWriter(f, h)
	}

	var body io.Reader = resp.Body
	if item.Size > 0 {
		body = io.LimitReader(resp.Body, item.Size+1) // one extra byte detects an oversized body
	}
	n, copyErr := io.Copy(dst, body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(partPath)
		return copyErr
	}
	if item.Size > 0 && n > item.Size {
		_ = os.Remove(partPath)
		return fmt.Errorf("body larger than expected size %d", item.Size)
	}
	if closeErr != nil {
		_ = os.Remove(partPath)
		return closeErr
	}

	if h != nil {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, item.SHA1) {
			_ = os.Remove(partPath)
			return fmt.Errorf("sha1 mismatch: got %s, want %s", got, item.SHA1)
		}
	}

	if err := os.Rename(partPath, item.Dest); err != nil {
		_ = os.Remove(partPath)
		return err
	}
	return nil
}

func isValid(dest, wantSHA1 string, wantSize int64) bool {
	info, err := os.Stat(dest)
	if err != nil || info.IsDir() {
		return false
	}
	if wantSize > 0 && info.Size() == wantSize {
		return true
	}
	if wantSHA1 == "" {
		return info.Size() > 0
	}
	f, err := os.Open(dest)
	if err != nil {
		return false
	}
	defer f.Close()

	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), wantSHA1)
}
