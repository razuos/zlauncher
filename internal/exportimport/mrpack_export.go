package exportimport

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zlauncher/internal/instance"
	"zlauncher/internal/modrinth"
	"zlauncher/internal/mods"
)

// ExportMrpack writes the instance as a Modrinth modpack: enabled mods Modrinth knows go to files,
// everything else to overrides. Worlds and resource or shader packs are left out on purpose.
func ExportMrpack(ctx context.Context, s *instance.Store, id string, includeOptions bool, c *modrinth.Client, destPath string) error {
	in, err := s.Get(id)
	if err != nil {
		return err
	}
	gameDir := s.GameDir(id)
	list, err := mods.List(gameDir)
	if err != nil {
		return err
	}

	var sha1s []string
	for _, m := range list {
		if m.Enabled {
			sha1s = append(sha1s, m.SHA1)
		}
	}
	// Identify before creating any file, so an offline export leaves nothing behind.
	versions, err := c.VersionsByHashes(ctx, sha1s)
	if err != nil {
		if isNetError(err) {
			return ErrOffline
		}
		return err
	}

	index := MrpackIndex{
		FormatVersion: 1,
		Game:          "minecraft",
		VersionID:     time.Now().UTC().Format("2006-01-02T15-04-05"),
		Name:          in.Name,
		Files:         []MrpackFile{},
		Dependencies:  map[string]string{"minecraft": in.MinecraftVersion},
	}
	if in.Loader.Type == "fabric" {
		index.Dependencies["fabric-loader"] = in.Loader.Version
	}

	var overrideMods []string
	for _, m := range list {
		if m.Enabled {
			if link, ok := downloadURL(versions[m.SHA1], m.SHA1); ok {
				p := filepath.Join(mods.Dir(gameDir), m.File)
				sum512, size, err := fileSHA512(p)
				if err != nil {
					return err
				}
				index.Files = append(index.Files, MrpackFile{
					Path:      "mods/" + m.File,
					Hashes:    map[string]string{"sha1": m.SHA1, "sha512": sum512},
					Downloads: []string{link},
					FileSize:  size,
				})
				continue
			}
		}
		overrideMods = append(overrideMods, m.File)
	}

	indexData, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	indexData = append(indexData, '\n')

	destDir := filepath.Dir(destPath)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(destDir, ".export-*.mrpack.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	zw := zip.NewWriter(tmp)
	mw, err := zw.Create("modrinth.index.json")
	if err != nil {
		return err
	}
	if _, err := mw.Write(indexData); err != nil {
		return err
	}

	for _, name := range overrideMods {
		p := filepath.Join(mods.Dir(gameDir), name)
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if err := addFileToZip(zw, p, "overrides/mods/"+name, info); err != nil {
			return err
		}
	}
	if err := addDirToZip(zw, filepath.Join(gameDir, "config"), "overrides/config"); err != nil {
		return err
	}
	if includeOptions {
		optPath := filepath.Join(gameDir, "options.txt")
		info, err := os.Stat(optPath)
		if err == nil && info.Mode().IsRegular() {
			if err := addFileToZip(zw, optPath, "overrides/options.txt", info); err != nil {
				return err
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, destPath); err != nil {
		return err
	}
	ok = true
	return nil
}

// downloadURL returns the download link of the file in v whose sha1 is the local one.
func downloadURL(v modrinth.Version, sha1 string) (string, bool) {
	for _, f := range v.Files {
		if strings.EqualFold(f.Hashes.SHA1, sha1) {
			return f.URL, true
		}
	}
	return "", false
}

func fileSHA512(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha512.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func isNetError(err error) bool {
	var urlErr *url.Error
	var netErr net.Error
	return errors.As(err, &urlErr) || errors.As(err, &netErr)
}
