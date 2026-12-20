package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"zlauncher/internal/download"
	"zlauncher/internal/i18n"
	"zlauncher/internal/modrinth"
	"zlauncher/internal/mods"
)

const errNoCompatibleModpack = "Este modpack não tem versão compatível com o zlauncher."

func (a *App) SearchModpacks(query string) ([]modrinth.SearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []modrinth.SearchHit{}, nil
	}
	facets := [][]string{{"project_type:modpack"}, {"categories:fabric"}}
	hits, err := a.modrinth.Search(context.Background(), query, facets, 20)
	if err != nil {
		return nil, modrinthError(err)
	}
	return hits, nil
}

// InstallModpack creates a new instance from the newest compatible Fabric build of a Modrinth modpack.
func (a *App) InstallModpack(projectID, name string) (InstanceView, error) {
	ctx := context.Background()
	supported, err := a.supportedMC(ctx)
	if err != nil {
		return InstanceView{}, err
	}
	vs, err := a.modrinth.ProjectVersions(ctx, projectID, []string{"fabric"}, nil)
	if err != nil {
		return InstanceView{}, modrinthError(err)
	}
	v, ok := mods.PickVersion(vs, func(v modrinth.Version) bool {
		for _, gv := range v.GameVersions {
			if supported(gv) {
				return true
			}
		}
		return false
	})
	if !ok {
		return InstanceView{}, errors.New(i18n.T(errNoCompatibleModpack))
	}
	file, ok := mods.PrimaryFile(v)
	if !ok {
		return InstanceView{}, errors.New(i18n.T(errNoCompatibleModpack))
	}

	tmpDir := filepath.Join(a.root, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return InstanceView{}, err
	}
	f, err := os.CreateTemp(tmpDir, "modpack-*.mrpack")
	if err != nil {
		return InstanceView{}, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Close(); err != nil {
		return InstanceView{}, err
	}
	item := download.Item{URL: file.URL, Dest: tmp, SHA1: file.Hashes.SHA1, Size: file.Size}
	if err := a.modDL.Run(ctx, []download.Item{item}, nil); err != nil {
		return InstanceView{}, modrinthError(err)
	}

	in, err := a.importMrpack(ctx, tmp)
	if err != nil {
		return InstanceView{}, err
	}
	if n := strings.TrimSpace(name); n != "" {
		in.Name = a.store.UniqueName(n)
		if err := a.store.Save(in); err != nil {
			return InstanceView{}, err
		}
	}
	return a.toView(*in), nil
}
