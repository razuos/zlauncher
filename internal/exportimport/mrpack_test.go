package exportimport

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"zlauncher/internal/download"
	"zlauncher/internal/instance"
	"zlauncher/internal/modrinth"
)

func sha1Hex(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}

func readZip(t *testing.T, path string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestExportMrpack(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}
	in, err := store.Create(instance.Instance{
		Name:             "Survival",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "fabric", Version: "0.20.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	gameDir := store.GameDir(in.ID)
	knownBody := "known-jar-bytes"
	knownSHA1 := sha1Hex([]byte(knownBody))
	knownSHA512Sum := sha512.Sum512([]byte(knownBody))
	writeFile(t, filepath.Join(gameDir, "mods", "known.jar"), knownBody)
	writeFile(t, filepath.Join(gameDir, "mods", "manual.jar"), "manual-jar")
	writeFile(t, filepath.Join(gameDir, "mods", "off.jar.disabled"), "off-jar")
	writeFile(t, filepath.Join(gameDir, "config", "a.toml"), "x = 1\n")
	writeFile(t, filepath.Join(gameDir, "options.txt"), "fov:90\n")
	writeFile(t, filepath.Join(gameDir, "saves", "W", "level.dat"), "world")

	var gotHashes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/version_files" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Hashes []string `json:"hashes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		gotHashes = body.Hashes
		// The decoy file comes first and must not be picked.
		resp := map[string]modrinth.Version{
			knownSHA1: {
				ProjectID: "X",
				Files: []modrinth.File{
					{URL: "https://cdn.modrinth.com/data/X/other.jar", Filename: "other.jar", Hashes: modrinth.Hashes{SHA1: "0000"}},
					{URL: "https://cdn.modrinth.com/data/X/known.jar", Filename: "known.jar", Hashes: modrinth.Hashes{SHA1: knownSHA1}},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	c := modrinth.New("zlauncher/test")
	c.BaseURL = srv.URL

	dest := filepath.Join(t.TempDir(), "out", "pack.mrpack")
	if err := ExportMrpack(context.Background(), store, in.ID, true, c, dest); err != nil {
		t.Fatalf("ExportMrpack: %v", err)
	}
	if len(gotHashes) != 2 {
		t.Fatalf("expected only enabled mods to be identified, got hashes %v", gotHashes)
	}

	entries := readZip(t, dest)
	var index MrpackIndex
	if err := json.Unmarshal([]byte(entries["modrinth.index.json"]), &index); err != nil {
		t.Fatalf("index json: %v", err)
	}
	if index.FormatVersion != 1 || index.Game != "minecraft" || index.Name != "Survival" || index.VersionID == "" {
		t.Fatalf("bad index header: %+v", index)
	}
	wantDeps := map[string]string{"minecraft": "26.4", "fabric-loader": "0.20.1"}
	if !reflect.DeepEqual(index.Dependencies, wantDeps) {
		t.Fatalf("dependencies = %v, want %v", index.Dependencies, wantDeps)
	}
	if len(index.Files) != 1 {
		t.Fatalf("files = %+v, want exactly one entry", index.Files)
	}
	f := index.Files[0]
	if f.Path != "mods/known.jar" {
		t.Errorf("path = %q", f.Path)
	}
	if f.Hashes["sha1"] != knownSHA1 {
		t.Errorf("sha1 = %q, want %q", f.Hashes["sha1"], knownSHA1)
	}
	wantSHA512 := hex.EncodeToString(knownSHA512Sum[:])
	if f.Hashes["sha512"] != wantSHA512 {
		t.Errorf("sha512 = %q, want %q", f.Hashes["sha512"], wantSHA512)
	}
	if f.FileSize != int64(len(knownBody)) {
		t.Errorf("fileSize = %d, want %d", f.FileSize, len(knownBody))
	}
	if !reflect.DeepEqual(f.Downloads, []string{"https://cdn.modrinth.com/data/X/known.jar"}) {
		t.Errorf("downloads = %v", f.Downloads)
	}

	for _, name := range []string{"overrides/mods/manual.jar", "overrides/mods/off.jar.disabled", "overrides/config/a.toml", "overrides/options.txt"} {
		if _, ok := entries[name]; !ok {
			t.Errorf("zip missing %s; entries: %v", name, keys(entries))
		}
	}
	if _, ok := entries["overrides/mods/known.jar"]; ok {
		t.Error("identified mod must not be copied to overrides")
	}
	for name := range entries {
		if strings.Contains(name, "saves") {
			t.Errorf("zip must not contain worlds: %s", name)
		}
	}
}

func TestExportMrpackOffline(t *testing.T) {
	root := t.TempDir()
	store := &instance.Store{Root: root}
	in, err := store.Create(instance.Instance{
		Name:             "Survival",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "fabric", Version: "0.20.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(store.GameDir(in.ID), "mods", "known.jar"), "bytes")

	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // connection refused from here on

	c := modrinth.New("zlauncher/test")
	c.BaseURL = url

	dest := filepath.Join(t.TempDir(), "pack.mrpack")
	err = ExportMrpack(context.Background(), store, in.ID, false, c, dest)
	if !errors.Is(err, ErrOffline) {
		t.Fatalf("err = %v, want ErrOffline", err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("destination must not exist after failure, stat err = %v", statErr)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestAllowedDownload(t *testing.T) {
	cases := []struct {
		urls    []string
		want    string
		wantErr bool
	}{
		{[]string{"https://cdn.modrinth.com/x"}, "https://cdn.modrinth.com/x", false},
		{[]string{"http://cdn.modrinth.com/x"}, "", true},
		{[]string{"https://evil.com/x"}, "", true},
		{[]string{"https://cdn.modrinth.com.evil.com/x"}, "", true},
		{[]string{"https://evil.com/a", "https://github.com/b"}, "https://github.com/b", false},
	}
	for _, tc := range cases {
		got, err := allowedDownload(tc.urls)
		if tc.wantErr {
			if err == nil {
				t.Errorf("allowedDownload(%v) = %q, want error", tc.urls, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("allowedDownload(%v) = %q, %v; want %q", tc.urls, got, err, tc.want)
		}
	}
}

// rewriteTransport sends every request to the local test server, keeping the path.
type rewriteTransport struct{ target *url.URL }

func (rt rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme = rt.target.Scheme
	r.URL.Host = rt.target.Host
	r.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(r)
}

func mrpackDownloader(t *testing.T, h http.Handler) *download.Downloader {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &download.Downloader{
		HTTP:    &http.Client{Transport: rewriteTransport{target: target}},
		Backoff: []time.Duration{},
	}
}

func mrpackOpts(dl *download.Downloader) MrpackImportOptions {
	return MrpackImportOptions{DL: dl, SupportedMC: func(mc string) bool { return mc == "26.4" }}
}

func indexJSON(t *testing.T, idx MrpackIndex) string {
	t.Helper()
	b, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// buildMrpack writes a .mrpack with the given raw index and extra zip entries.
func buildMrpack(t *testing.T, index string, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	all := map[string]string{"modrinth.index.json": index}
	for name, body := range entries {
		all[name] = body
	}
	for name, body := range all {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "pack.mrpack")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func assertNoInstances(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "instances"))
	if err == nil && len(entries) > 0 {
		t.Fatalf("instances dir must be empty after failure, got %d entries", len(entries))
	}
}

func oneFileIndex(body string) MrpackIndex {
	return MrpackIndex{
		FormatVersion: 1,
		Game:          "minecraft",
		Name:          "Pack Teste",
		Dependencies:  map[string]string{"minecraft": "26.4", "fabric-loader": "0.20.1"},
		Files: []MrpackFile{{
			Path:      "mods/a.jar",
			Hashes:    map[string]string{"sha1": sha1Hex([]byte(body))},
			Downloads: []string{"https://cdn.modrinth.com/data/a.jar"},
			FileSize:  int64(len(body)),
		}},
	}
}

func TestIsMrpack(t *testing.T) {
	pack := buildMrpack(t, "{}", nil)
	ok, err := IsMrpack(pack)
	if err != nil || !ok {
		t.Fatalf("IsMrpack(pack) = %v, %v; want true", ok, err)
	}
	plain := filepath.Join(t.TempDir(), "plain.zip")
	if err := os.WriteFile(plain, buildZipBytes(t, map[string]string{"zlauncher-instance.json": "{}"}), 0o644); err != nil {
		t.Fatal(err)
	}
	ok, err = IsMrpack(plain)
	if err != nil || ok {
		t.Fatalf("IsMrpack(plain) = %v, %v; want false", ok, err)
	}
}

func buildZipBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportMrpackHappyPath(t *testing.T) {
	modBody := "mod-bytes"
	pack := buildMrpack(t, indexJSON(t, oneFileIndex(modBody)), map[string]string{
		"overrides/config/c.toml":        "base",
		"client-overrides/config/c.toml": "client",
	})

	root := t.TempDir()
	store := &instance.Store{Root: root}
	dl := mrpackDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, modBody)
	}))
	in, err := ImportMrpack(context.Background(), store, pack, mrpackOpts(dl))
	if err != nil {
		t.Fatalf("ImportMrpack: %v", err)
	}
	if in.Name != "Pack Teste" || in.MinecraftVersion != "26.4" || in.Loader.Type != "fabric" || in.Loader.Version != "0.20.1" {
		t.Fatalf("instance = %+v", in)
	}
	gameDir := store.GameDir(in.ID)
	if got := readFileStr(t, filepath.Join(gameDir, "mods", "a.jar")); got != modBody {
		t.Errorf("mods/a.jar = %q, want %q", got, modBody)
	}
	if got := readFileStr(t, filepath.Join(gameDir, "config", "c.toml")); got != "client" {
		t.Errorf("config/c.toml = %q, want client-overrides to win", got)
	}
	if _, err := os.Stat(filepath.Join(store.Dir(in.ID), "instance.json")); err != nil {
		t.Errorf("instance.json missing: %v", err)
	}
}

func TestImportMrpackRejects(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*MrpackIndex)
		raw     string
		entries map[string]string
		want    string
	}{
		{name: "parent traversal", mutate: func(i *MrpackIndex) { i.Files[0].Path = "../x.jar" }, want: "caminho fora do diretório destino"},
		{name: "absolute path", mutate: func(i *MrpackIndex) { i.Files[0].Path = "/abs.jar" }, want: "caminho absoluto não é permitido"},
		{name: "drive path", mutate: func(i *MrpackIndex) { i.Files[0].Path = "C:/x.jar" }, want: "caminho absoluto não é permitido"},
		{name: "forge loader", mutate: func(i *MrpackIndex) { i.Dependencies["forge"] = "1" }, want: "Este modpack usa forge, que o zlauncher não suporta."},
		{name: "unsupported minecraft", mutate: func(i *MrpackIndex) { i.Dependencies["minecraft"] = "1.20.1" }, want: "Versão do Minecraft não suportada: 1.20.1"},
		{name: "foreign host", mutate: func(i *MrpackIndex) { i.Files[0].Downloads = []string{"https://evil.com/a.jar"} }, want: "arquivo inválido: download de origem não permitida"},
		{name: "malformed index", raw: "{not json", want: "arquivo inválido: modrinth.index.json corrompido"},
		{name: "oversized index", raw: strings.Repeat(" ", 16<<20+1), want: "arquivo inválido: modrinth.index.json corrompido"},
		{name: "unknown top-level entry", entries: map[string]string{"other/x.txt": "x"}, want: "arquivo inválido: entrada não permitida: other/x.txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idx := oneFileIndex("body")
			if tc.mutate != nil {
				tc.mutate(&idx)
			}
			raw := tc.raw
			if raw == "" {
				raw = indexJSON(t, idx)
			}
			pack := buildMrpack(t, raw, tc.entries)
			root := t.TempDir()
			store := &instance.Store{Root: root}
			dl := mrpackDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected download %s", r.URL)
			}))
			_, err := ImportMrpack(context.Background(), store, pack, mrpackOpts(dl))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
			assertNoInstances(t, root)
		})
	}
}

func TestImportMrpackSkipsClientUnsupported(t *testing.T) {
	idx := MrpackIndex{
		FormatVersion: 1,
		Game:          "minecraft",
		Name:          "Server Only",
		Dependencies:  map[string]string{"minecraft": "26.4"},
		Files: []MrpackFile{{
			Path: "mods/server.jar",
			Env:  &MrpackEnv{Client: "unsupported", Server: "required"},
		}},
	}
	pack := buildMrpack(t, indexJSON(t, idx), nil)
	root := t.TempDir()
	store := &instance.Store{Root: root}
	dl := mrpackDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unsupported file must not be downloaded: %s", r.URL)
	}))
	in, err := ImportMrpack(context.Background(), store, pack, mrpackOpts(dl))
	if err != nil {
		t.Fatalf("ImportMrpack: %v", err)
	}
	if in.Loader.Type != "vanilla" {
		t.Errorf("loader = %+v, want vanilla", in.Loader)
	}
	if _, err := os.Stat(filepath.Join(store.GameDir(in.ID), "mods", "server.jar")); !os.IsNotExist(err) {
		t.Errorf("server.jar must not be installed, stat err = %v", err)
	}
}

func TestImportMrpackDownloadFailureCleansUp(t *testing.T) {
	pack := buildMrpack(t, indexJSON(t, oneFileIndex("body")), nil)
	root := t.TempDir()
	store := &instance.Store{Root: root}
	dl := mrpackDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	_, err := ImportMrpack(context.Background(), store, pack, mrpackOpts(dl))
	if !errors.Is(err, ErrMrpackDownload) {
		t.Fatalf("err = %v, want ErrMrpackDownload", err)
	}
	assertNoInstances(t, root)
}

func modsAndConfig(t *testing.T, gameDir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, sub := range []string{"mods", "config"} {
		_ = filepath.WalkDir(filepath.Join(gameDir, sub), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(gameDir, p)
			out[filepath.ToSlash(rel)] = readFileStr(t, p)
			return nil
		})
	}
	return out
}

func TestMrpackRoundTrip(t *testing.T) {
	store := &instance.Store{Root: t.TempDir()}
	in, err := store.Create(instance.Instance{
		Name:             "Survival",
		MinecraftVersion: "26.4",
		Loader:           instance.Loader{Type: "fabric", Version: "0.20.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	gameDir := store.GameDir(in.ID)
	knownBody := "known-jar-bytes"
	writeFile(t, filepath.Join(gameDir, "mods", "known.jar"), knownBody)
	writeFile(t, filepath.Join(gameDir, "mods", "manual.jar"), "manual-jar")
	writeFile(t, filepath.Join(gameDir, "config", "a.toml"), "x = 1\n")

	mr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version_files" {
			http.NotFound(w, r)
			return
		}
		resp := map[string]modrinth.Version{
			sha1Hex([]byte(knownBody)): {
				ProjectID: "X",
				Files: []modrinth.File{{
					URL:      "https://cdn.modrinth.com/data/X/known.jar",
					Filename: "known.jar",
					Hashes:   modrinth.Hashes{SHA1: sha1Hex([]byte(knownBody))},
				}},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer mr.Close()
	c := modrinth.New("zlauncher/test")
	c.BaseURL = mr.URL

	pack := filepath.Join(t.TempDir(), "pack.mrpack")
	if err := ExportMrpack(context.Background(), store, in.ID, false, c, pack); err != nil {
		t.Fatalf("ExportMrpack: %v", err)
	}

	store2 := &instance.Store{Root: t.TempDir()}
	dl := mrpackDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, knownBody)
	}))
	imp, err := ImportMrpack(context.Background(), store2, pack, mrpackOpts(dl))
	if err != nil {
		t.Fatalf("ImportMrpack: %v", err)
	}
	want := modsAndConfig(t, gameDir)
	if len(want) != 3 {
		t.Fatalf("source snapshot = %v, want 3 files", want)
	}
	if got := modsAndConfig(t, store2.GameDir(imp.ID)); !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip mismatch:\n got %v\nwant %v", got, want)
	}
}

func TestMrpackCheckRedirect(t *testing.T) {
	req := func(raw string) *http.Request {
		u, _ := url.Parse(raw)
		return &http.Request{URL: u}
	}
	for _, ok := range []string{"https://objects.githubusercontent.com/x", "https://release-assets.githubusercontent.com/x", "https://cdn.modrinth.com/x"} {
		if err := mrpackCheckRedirect(req(ok), nil); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://cdn.modrinth.com/x", "https://evil.example.com/x", "https://192.168.0.1/x"} {
		if err := mrpackCheckRedirect(req(bad), nil); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if err := mrpackCheckRedirect(req("https://cdn.modrinth.com/x"), make([]*http.Request, 5)); err == nil {
		t.Error("6th hop accepted")
	}
	// githubusercontent hosts are valid only as redirect targets.
	if _, err := allowedDownload([]string{"https://objects.githubusercontent.com/x"}); err == nil {
		t.Error("objects.githubusercontent.com accepted as initial URL")
	}
}

func TestImportMrpackRedirectOffAllowlist(t *testing.T) {
	body := "jar-bytes"
	dl := mrpackDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.com/a.jar", http.StatusFound)
	}))
	root := t.TempDir()
	store := &instance.Store{Root: root}
	pack := buildMrpack(t, indexJSON(t, oneFileIndex(body)), nil)
	if _, err := ImportMrpack(context.Background(), store, pack, mrpackOpts(dl)); err == nil {
		t.Fatal("want error for redirect to a non-allowlisted host")
	}
	assertNoInstances(t, root)
}

func TestImportMrpackMissingFileSize(t *testing.T) {
	idx := oneFileIndex("x")
	idx.Files[0].FileSize = 0
	root := t.TempDir()
	store := &instance.Store{Root: root}
	pack := buildMrpack(t, indexJSON(t, idx), nil)
	_, err := ImportMrpack(context.Background(), store, pack, mrpackOpts(&download.Downloader{}))
	if err == nil || err.Error() != "arquivo inválido: tamanho de arquivo ausente" {
		t.Fatalf("err = %v", err)
	}
	assertNoInstances(t, root)
}
