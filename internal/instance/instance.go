package instance

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"zlauncher/internal/paths"
)

type Loader struct {
	Type    string `json:"type"`
	Version string `json:"version"`
}

type Instance struct {
	ID               string     `json:"-"`
	FormatVersion    int        `json:"formatVersion"`
	Name             string     `json:"name"`
	MinecraftVersion string     `json:"minecraftVersion"`
	Loader           Loader     `json:"loader"`
	MemoryMB         int        `json:"memoryMB"`
	ExtraJVMArgs     []string   `json:"extraJvmArgs"`
	CreatedAt        time.Time  `json:"createdAt"`
	LastPlayedAt     *time.Time `json:"lastPlayedAt"`
}

type Store struct {
	Root string
}

func (s *Store) instancesDir() string {
	return filepath.Join(s.Root, "instances")
}

func (s *Store) Dir(id string) string {
	return filepath.Join(s.instancesDir(), id)
}

func (s *Store) GameDir(id string) string {
	return filepath.Join(s.Dir(id), "minecraft")
}

func (s *Store) List() ([]Instance, error) {
	entries, err := os.ReadDir(s.instancesDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var list []Instance
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		in, err := s.Get(e.Name())
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		list = append(list, *in)
	}

	sort.Slice(list, func(i, j int) bool {
		a, b := list[i].LastPlayedAt, list[j].LastPlayedAt
		if a != nil && b != nil {
			if !a.Equal(*b) {
				return a.After(*b)
			}
		} else if a != nil {
			return true
		} else if b != nil {
			return false
		}
		return list[i].Name < list[j].Name
	})

	return list, nil
}

func (s *Store) Get(id string) (*Instance, error) {
	if !validID(id) {
		return nil, fmt.Errorf("invalid instance id %q", id)
	}
	data, err := os.ReadFile(filepath.Join(s.Dir(id), "instance.json"))
	if err != nil {
		return nil, err
	}
	var in Instance
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, fmt.Errorf("parse instance %s: %w", id, err)
	}
	in.ID = id
	return &in, nil
}

func (s *Store) Create(in Instance) (*Instance, error) {
	id, err := s.NewID(in.Name)
	if err != nil {
		return nil, err
	}
	in.ID = id
	if in.FormatVersion == 0 {
		in.FormatVersion = 1
	}
	if in.CreatedAt.IsZero() {
		in.CreatedAt = time.Now().UTC()
	}
	if in.ExtraJVMArgs == nil {
		in.ExtraJVMArgs = []string{}
	}
	if err := os.MkdirAll(s.GameDir(id), 0o755); err != nil {
		return nil, err
	}
	if err := s.Save(&in); err != nil {
		return nil, err
	}
	return &in, nil
}

func (s *Store) Save(in *Instance) error {
	if in == nil || !validID(in.ID) {
		return errors.New("invalid instance")
	}
	if in.FormatVersion == 0 {
		in.FormatVersion = 1
	}
	if in.ExtraJVMArgs == nil {
		in.ExtraJVMArgs = []string{}
	}
	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return paths.WriteAtomic(filepath.Join(s.Dir(in.ID), "instance.json"), data)
}

func (s *Store) Duplicate(id, newName string) (*Instance, error) {
	src, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if newName == "" {
		newName = s.UniqueName(src.Name)
	}
	newID, err := s.NewID(newName)
	if err != nil {
		return nil, err
	}

	dup := *src
	dup.ID = newID
	dup.Name = newName
	dup.CreatedAt = time.Now().UTC()
	dup.LastPlayedAt = nil
	if src.ExtraJVMArgs != nil {
		dup.ExtraJVMArgs = append([]string(nil), src.ExtraJVMArgs...)
	} else {
		dup.ExtraJVMArgs = []string{}
	}

	srcDir := s.Dir(id)
	dstDir := s.Dir(newID)
	if err := copyInstanceDir(srcDir, dstDir); err != nil {
		os.RemoveAll(dstDir)
		return nil, err
	}
	if err := os.MkdirAll(s.GameDir(newID), 0o755); err != nil {
		os.RemoveAll(dstDir)
		return nil, err
	}
	if err := s.Save(&dup); err != nil {
		os.RemoveAll(dstDir)
		return nil, err
	}
	return &dup, nil
}

func (s *Store) Delete(id string) error {
	if !validID(id) {
		return fmt.Errorf("invalid instance id %q", id)
	}
	return os.RemoveAll(s.Dir(id))
}

func (s *Store) UniqueName(name string) string {
	list, err := s.List()
	if err != nil {
		return name
	}
	used := make(map[string]struct{}, len(list))
	for _, in := range list {
		used[in.Name] = struct{}{}
	}
	if _, exists := used[name]; !exists {
		return name
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s (%d)", name, i)
		if _, exists := used[cand]; !exists {
			return cand
		}
	}
}

func (s *Store) NewID(name string) (string, error) {
	base := Slug(name)
	for range 16 {
		var buf [2]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		id := base + "-" + hex.EncodeToString(buf[:])
		if _, err := os.Stat(s.Dir(id)); errors.Is(err, os.ErrNotExist) {
			return id, nil
		}
	}
	return "", errors.New("could not generate unique instance id")
}

func validID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`)
}

func copyInstanceDir(srcDir, dstDir string) error {
	return copyTree(srcDir, dstDir, func(slashRel string, isDir bool) bool {
		if isDir {
			return slashRel == "logs" || slashRel == "minecraft/logs"
		}
		return slashRel == "instance.json"
	})
}

// copyTree copies regular files and dirs from srcDir to dstDir; skip may be nil.
func copyTree(srcDir, dstDir string, skip func(slashRel string, isDir bool) bool) error {
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dstDir, 0o755)
		}
		if skip != nil && skip(filepath.ToSlash(rel), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dstPath := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dstPath, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(path, dstPath)
	})
}

func copyFile(src, dst string) error { return paths.CopyFile(src, dst) }
