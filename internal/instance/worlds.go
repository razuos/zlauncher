package instance

import (
	"zlauncher/internal/i18n"

	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func (s *Store) savesDir(id string) string {
	return filepath.Join(s.GameDir(id), "saves")
}

// ListWorlds returns the folder names under saves/ that contain a level.dat, sorted.
func (s *Store) ListWorlds(id string) ([]string, error) {
	if !validID(id) {
		return nil, fmt.Errorf("invalid instance id %q", id)
	}
	entries, err := os.ReadDir(s.savesDir(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, nil
		}
		return nil, err
	}
	worlds := []string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.savesDir(id), e.Name(), "level.dat")); err == nil {
			worlds = append(worlds, e.Name())
		}
	}
	sort.Strings(worlds)
	return worlds, nil
}

// CopyWorld copies saves/<world> of srcID into dstID's saves/, renaming to "<world> (N)"
// on conflict. Returns the folder name used in the destination. The source is never touched.
func (s *Store) CopyWorld(srcID, world, dstID string) (string, error) {
	if !validID(srcID) || !validID(dstID) {
		return "", errors.New(i18n.T("Instância inválida"))
	}
	if !validID(world) {
		return "", errors.New(i18n.T("Mundo inválido"))
	}
	src := filepath.Join(s.savesDir(srcID), world)
	if _, err := os.Stat(filepath.Join(src, "level.dat")); err != nil {
		return "", errors.New(i18n.T("Mundo não encontrado"))
	}
	if _, err := os.Stat(s.Dir(dstID)); err != nil {
		return "", errors.New(i18n.T("Instância de destino não encontrada"))
	}
	if err := os.MkdirAll(s.savesDir(dstID), 0o755); err != nil {
		return "", err
	}

	name := world
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(s.savesDir(dstID), name)); errors.Is(err, os.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s (%d)", world, i)
	}
	dst := filepath.Join(s.savesDir(dstID), name)
	// session.lock belongs to the running game, never copy it.
	if err := copyTree(src, dst, func(rel string, isDir bool) bool { return !isDir && rel == "session.lock" }); err != nil {
		os.RemoveAll(dst)
		return "", err
	}
	return name, nil
}
