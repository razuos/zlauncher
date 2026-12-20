package exportimport

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"zlauncher/internal/download"
	"zlauncher/internal/i18n"
	"zlauncher/internal/instance"
)

const (
	mrpackIndexName = "modrinth.index.json"
	maxIndexBytes   = 16 << 20
)

var mrpackHosts = []string{"cdn.modrinth.com", "github.com", "raw.githubusercontent.com", "gitlab.com"}

// mrpackRedirectHosts are mrpackHosts plus the hosts GitHub releases redirect to; they are never valid initial URLs.
var mrpackRedirectHosts = append([]string{"objects.githubusercontent.com", "release-assets.githubusercontent.com"}, mrpackHosts...)

// mrpackCheckRedirect keeps pack downloads on https and on the allowlist across redirects.
func mrpackCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New(i18n.T("redirecionamentos demais"))
	}
	if req.URL.Scheme != "https" || !slices.Contains(mrpackRedirectHosts, req.URL.Hostname()) {
		return fmt.Errorf(i18n.T("redirecionamento não permitido: %s"), req.URL.Host)
	}
	return nil
}

// ErrMrpackDownload wraps a failure fetching the pack's files, so the caller can map it to a user message.
var ErrMrpackDownload = i18n.Error("falha ao baixar arquivos do modpack")

type MrpackImportOptions struct {
	DL          *download.Downloader
	SupportedMC func(mc string) bool
	OnProgress  func(download.Progress) // may be nil
}

type mrpackFetch struct {
	url, sha1, rel string
	size           int64
}

// IsMrpack reports whether the zip has modrinth.index.json at its root.
func IsMrpack(zipPath string) (bool, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return false, fmt.Errorf(i18n.T("não foi possível abrir o arquivo zip: %w"), err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == mrpackIndexName {
			return true, nil
		}
	}
	return false, nil
}

func ImportMrpack(ctx context.Context, s *instance.Store, zipPath string, opt MrpackImportOptions) (*instance.Instance, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("não foi possível abrir o arquivo zip: %w"), err)
	}
	defer zr.Close()

	if len(zr.File) > MaxEntries {
		return nil, errors.New(i18n.T("arquivo inválido: contém arquivos demais"))
	}

	// Step 1: validate everything before downloading or creating anything on disk.
	idx, err := readMrpackIndex(zr)
	if err != nil {
		return nil, err
	}
	if err := checkMrpackIndex(idx, opt.SupportedMC); err != nil {
		return nil, err
	}

	var fetches []mrpackFetch
	var totalSize int64
	seen := map[string]bool{}
	for _, f := range idx.Files {
		if f.Env != nil && f.Env.Client == "unsupported" {
			continue
		}
		rel, err := mrpackPath(f.Path)
		if err != nil {
			return nil, err
		}
		u, err := allowedDownload(f.Downloads)
		if err != nil {
			return nil, err
		}
		sha := f.Hashes["sha1"]
		if sha == "" {
			return nil, errors.New(i18n.T("arquivo inválido: hash sha1 ausente"))
		}
		if f.FileSize <= 0 {
			return nil, errors.New(i18n.T("arquivo inválido: tamanho de arquivo ausente"))
		}
		if f.FileSize > MaxUncompressed {
			return nil, errors.New(i18n.T("arquivo inválido: arquivo grande demais"))
		}
		totalSize += f.FileSize
		if totalSize > MaxUncompressed {
			return nil, errors.New(i18n.T("arquivo inválido: tamanho total grande demais"))
		}
		if seen[rel] {
			return nil, errors.New(i18n.T("arquivo inválido: caminho repetido"))
		}
		seen[rel] = true
		fetches = append(fetches, mrpackFetch{url: u, sha1: sha, rel: rel, size: f.FileSize})
	}

	var base, client []zipEntry
	for _, f := range zr.File {
		if err := checkEntryMode(f); err != nil {
			return nil, err
		}
		if f.Name == mrpackIndexName {
			continue
		}
		top, rest, _ := strings.Cut(f.Name, "/")
		switch top {
		case "overrides", "client-overrides", "server-overrides":
		default:
			return nil, fmt.Errorf(i18n.T("arquivo inválido: entrada não permitida: %s"), f.Name)
		}
		clean, err := validateEntryName("minecraft/" + rest)
		if err != nil {
			return nil, err
		}
		switch top {
		case "overrides":
			base = append(base, zipEntry{file: f, clean: clean})
		case "client-overrides":
			client = append(client, zipEntry{file: f, clean: clean})
		}
	}

	// Step 2: stage everything in a temp directory inside Root/instances.
	instancesDir := filepath.Join(s.Root, "instances")
	if err := os.MkdirAll(instancesDir, 0o755); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp(instancesDir, ".import-*")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmpDir)
		}
	}()
	gameDir := filepath.Join(tmpDir, "minecraft")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		return nil, err
	}

	items := make([]download.Item, 0, len(fetches))
	for _, fe := range fetches {
		dest := filepath.Join(tmpDir, filepath.FromSlash(fe.rel))
		if !isWithinDir(gameDir, dest) {
			return nil, errors.New(i18n.T("arquivo inválido: caminho fora do diretório destino"))
		}
		items = append(items, download.Item{URL: fe.url, Dest: dest, SHA1: fe.sha1, Size: fe.size})
	}
	if err := opt.DL.WithCheckRedirect(mrpackCheckRedirect).Run(ctx, items, opt.OnProgress); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMrpackDownload, err)
	}

	written := totalSize // downloads and overrides share one budget
	for _, list := range [][]zipEntry{base, client} {
		for _, e := range list {
			dest := filepath.Join(tmpDir, filepath.FromSlash(e.clean))
			if !isWithinDir(gameDir, dest) {
				return nil, errors.New(i18n.T("arquivo inválido: caminho fora do diretório destino"))
			}
			if e.file.FileInfo().IsDir() {
				if err := os.MkdirAll(dest, 0o755); err != nil {
					return nil, err
				}
				continue
			}
			n, err := extractFile(e.file, dest, MaxUncompressed-written)
			if err != nil {
				return nil, err
			}
			written += n
		}
	}

	name := strings.TrimSpace(idx.Name)
	if name == "" {
		name = i18n.T("Modpack importado")
	}
	in := &instance.Instance{
		FormatVersion:    1,
		Name:             s.UniqueName(name),
		MinecraftVersion: idx.Dependencies["minecraft"],
		Loader:           instance.Loader{Type: "vanilla"},
		MemoryMB:         instance.DefaultMemoryMB(instance.TotalRAMMB()),
		ExtraJVMArgs:     []string{},
		CreatedAt:        time.Now().UTC(),
	}
	if fl, has := idx.Dependencies["fabric-loader"]; has {
		in.Loader = instance.Loader{Type: "fabric", Version: fl}
	}
	id, err := s.NewID(in.Name)
	if err != nil {
		return nil, err
	}
	in.ID = id

	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(tmpDir, "instance.json"), data, 0o644); err != nil {
		return nil, err
	}

	// Step 3: atomic rename into final location.
	if err := os.Rename(tmpDir, s.Dir(id)); err != nil {
		return nil, err
	}
	ok = true
	return in, nil
}

func readMrpackIndex(zr *zip.ReadCloser) (*MrpackIndex, error) {
	const corrupt = "arquivo inválido: modrinth.index.json corrompido"
	for _, f := range zr.File {
		if f.Name != mrpackIndexName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, errors.New(i18n.T(corrupt))
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxIndexBytes+1))
		rc.Close()
		if err != nil || len(data) > maxIndexBytes {
			return nil, errors.New(i18n.T(corrupt))
		}
		var idx MrpackIndex
		if err := json.Unmarshal(data, &idx); err != nil {
			return nil, errors.New(i18n.T(corrupt))
		}
		return &idx, nil
	}
	return nil, errors.New(i18n.T("arquivo inválido: falta modrinth.index.json"))
}

func checkMrpackIndex(idx *MrpackIndex, supported func(string) bool) error {
	if idx.FormatVersion != 1 {
		return fmt.Errorf(i18n.T("versão de formato não suportada: %d"), idx.FormatVersion)
	}
	if idx.Game != "minecraft" {
		return fmt.Errorf(i18n.T("arquivo inválido: jogo não suportado: %s"), idx.Game)
	}
	var unknown []string
	for dep := range idx.Dependencies {
		if dep != "minecraft" && dep != "fabric-loader" {
			unknown = append(unknown, dep)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf(i18n.T("Este modpack usa %s, que o zlauncher não suporta."), unknown[0])
	}
	if fl, has := idx.Dependencies["fabric-loader"]; has && fl == "" {
		return errors.New(i18n.T("arquivo inválido: versão do fabric-loader ausente"))
	}
	mc := idx.Dependencies["minecraft"]
	if mc == "" {
		return errors.New(i18n.T("arquivo inválido: versão do Minecraft ausente"))
	}
	if !supported(mc) {
		return fmt.Errorf(i18n.T("Versão do Minecraft não suportada: %s"), mc)
	}
	return nil
}

// mrpackPath checks a files[].path and returns its clean form under "minecraft/".
func mrpackPath(p string) (string, error) {
	if p == "" || strings.HasSuffix(p, "/") {
		return "", errors.New(i18n.T("arquivo inválido: caminho inválido"))
	}
	// validateEntryName would accept "/x" and "C:/x" once prefixed with "minecraft/", so check them here.
	if strings.HasPrefix(p, "/") || (len(p) >= 2 && p[1] == ':') {
		return "", errors.New(i18n.T("arquivo inválido: caminho absoluto não é permitido"))
	}
	return validateEntryName("minecraft/" + p)
}

// allowedDownload returns the first https URL on an allowed host.
func allowedDownload(urls []string) (string, error) {
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" {
			continue
		}
		if slices.Contains(mrpackHosts, u.Hostname()) {
			return raw, nil
		}
	}
	return "", errors.New(i18n.T("arquivo inválido: download de origem não permitida"))
}

func checkEntryMode(f *zip.File) error {
	if f.Mode()&os.ModeSymlink != 0 {
		return errors.New(i18n.T("arquivo inválido: links simbólicos não são permitidos"))
	}
	if (f.Mode()&os.ModeType) != 0 && !f.Mode().IsDir() {
		return errors.New(i18n.T("arquivo inválido: tipo de entrada não suportado"))
	}
	return nil
}
