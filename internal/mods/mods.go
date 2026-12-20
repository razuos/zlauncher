// Package mods lists, toggles and removes the .jar files in an instance's mods folder.
package mods

import (
	"zlauncher/internal/i18n"

	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const disabledSuffix = ".disabled"

// Mod is one jar in the mods folder. Metadata fields are filled by the caller from the Modrinth cache.
type Mod struct {
	File          string `json:"file"`
	Enabled       bool   `json:"enabled"`
	SHA1          string `json:"sha1"`
	ProjectID     string `json:"projectId"`
	Title         string `json:"title"`
	IconURL       string `json:"iconUrl"`
	VersionNumber string `json:"versionNumber"`
}

var errInvalidFile = i18n.Error("Arquivo de mod inválido")

// Dir returns the mods folder of an instance.
func Dir(gameDir string) string {
	return filepath.Join(gameDir, "mods")
}

// ValidFileName reports whether name is a bare mod file name (no path parts).
func ValidFileName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return false
	}
	return strings.HasSuffix(name, ".jar") || strings.HasSuffix(name, ".jar"+disabledSuffix)
}

// List returns the enabled and disabled jars of the mods folder, sorted by file name.
func List(gameDir string) ([]Mod, error) {
	entries, err := os.ReadDir(Dir(gameDir))
	if errors.Is(err, os.ErrNotExist) {
		return []Mod{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Mod{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !ValidFileName(name) {
			continue
		}
		sum, err := fileSHA1(filepath.Join(Dir(gameDir), name))
		if err != nil {
			log.Printf("zlauncher: mods: %v", err) // keep listing; the jar stays unidentified
			sum = ""
		}
		out = append(out, Mod{
			File:    name,
			Enabled: !strings.HasSuffix(name, disabledSuffix),
			SHA1:    sum,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out, nil
}

// SetEnabled renames file to its enabled or disabled form and returns the new name.
func SetEnabled(gameDir, file string, enabled bool) (string, error) {
	path, err := existingFile(gameDir, file)
	if err != nil {
		return "", err
	}
	isEnabled := !strings.HasSuffix(file, disabledSuffix)
	if isEnabled == enabled {
		return file, nil
	}
	next := strings.TrimSuffix(file, disabledSuffix)
	if !enabled {
		next += disabledSuffix
	}
	if _, err := os.Stat(filepath.Join(Dir(gameDir), next)); err == nil {
		return "", &DuplicateFileError{Name: next}
	}
	if err := os.Rename(path, filepath.Join(Dir(gameDir), next)); err != nil {
		return "", err
	}
	return next, nil
}

// Remove deletes a mod file from the mods folder.
func Remove(gameDir, file string) error {
	path, err := existingFile(gameDir, file)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// existingFile validates a mod file name and returns its full path, or errInvalidFile.
func existingFile(gameDir, file string) (string, error) {
	if !ValidFileName(file) {
		return "", errInvalidFile
	}
	path := filepath.Join(Dir(gameDir), file)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", errInvalidFile
	}
	return path, nil
}

func fileSHA1(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// DuplicateFileError means a mod file with the same name already exists in the mods folder.
type DuplicateFileError struct{ Name string }

func (e *DuplicateFileError) Error() string {
	return i18n.Sprintf("Já existe um arquivo %s na pasta de mods", e.Name)
}
