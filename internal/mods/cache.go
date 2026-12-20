package mods

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"zlauncher/internal/i18n"
	"zlauncher/internal/paths"
)

// Info is the Modrinth identity of a jar, keyed by its SHA1.
type Info struct {
	ProjectID     string `json:"projectId"`
	Title         string `json:"title"`
	IconURL       string `json:"iconUrl"`
	VersionNumber string `json:"versionNumber"`
}

// Cache stores Info as <Dir>/<sha1>.json.
type Cache struct {
	Dir string
}

// Get returns the cached Info for sha1, or false when missing or invalid.
func (c *Cache) Get(sha1 string) (Info, bool) {
	var in Info
	if !validSHA1(sha1) {
		return in, false
	}
	data, err := os.ReadFile(filepath.Join(c.Dir, sha1+".json"))
	if err != nil {
		return in, false
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return Info{}, false
	}
	return in, true
}

// Put writes the Info for sha1 atomically.
func (c *Cache) Put(sha1 string, in Info) error {
	if !validSHA1(sha1) {
		return errors.New(i18n.T("sha1 inválido"))
	}
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return paths.WriteAtomic(filepath.Join(c.Dir, sha1+".json"), data)
}

// validSHA1 keeps cache keys to 40 lowercase hex chars so they cannot escape Dir.
func validSHA1(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
