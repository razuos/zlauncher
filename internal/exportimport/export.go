package exportimport

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"zlauncher/internal/instance"
)

type ExportOptions struct {
	IncludeOptions bool
	IncludeSaves   bool
}

type exportManifest struct {
	instance.Instance
	ExportedBy string `json:"exportedBy"`
}

func Export(s *instance.Store, id string, opt ExportOptions, destZip string, launcherVersion string) error {
	in, err := s.Get(id)
	if err != nil {
		return err
	}
	if in.FormatVersion == 0 {
		in.FormatVersion = 1
	}
	if in.ExtraJVMArgs == nil {
		in.ExtraJVMArgs = []string{}
	}

	exportedBy := "zlauncher"
	if v := strings.TrimSpace(launcherVersion); v != "" {
		exportedBy = "zlauncher " + v
	}

	manifestData, err := json.MarshalIndent(exportManifest{
		Instance:   *in,
		ExportedBy: exportedBy,
	}, "", "  ")
	if err != nil {
		return err
	}
	manifestData = append(manifestData, '\n')

	destDir := filepath.Dir(destZip)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(destDir, ".export-*.zip.tmp")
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

	mw, err := zw.Create("zlauncher-instance.json")
	if err != nil {
		return err
	}
	if _, err := mw.Write(manifestData); err != nil {
		return err
	}

	gameDir := s.GameDir(id)
	dirs := []string{"mods", "config", "resourcepacks", "shaderpacks"}
	if opt.IncludeSaves {
		dirs = append(dirs, "saves")
	}
	for _, sub := range dirs {
		if err := addDirToZip(zw, filepath.Join(gameDir, sub), path.Join("minecraft", sub)); err != nil {
			return err
		}
	}

	if opt.IncludeOptions {
		optPath := filepath.Join(gameDir, "options.txt")
		info, err := os.Stat(optPath)
		if err == nil && info.Mode().IsRegular() {
			if err := addFileToZip(zw, optPath, "minecraft/options.txt", info); err != nil {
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
	if err := os.Rename(tmpName, destZip); err != nil {
		return err
	}
	ok = true
	return nil
}

func addDirToZip(zw *zip.Writer, srcDir, zipPrefix string) error {
	if _, err := os.Stat(srcDir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	return filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		zipName := path.Join(zipPrefix, filepath.ToSlash(rel))
		return addFileToZip(zw, p, zipName, info)
	})
}

func addFileToZip(zw *zip.Writer, srcPath, zipName string, info fs.FileInfo) error {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = zipName
	hdr.Method = zip.Deflate

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(w, f)
	return err
}
