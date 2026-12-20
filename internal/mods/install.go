package mods

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"zlauncher/internal/download"
	"zlauncher/internal/modrinth"
)

// InstallPlan is everything an install will do, resolved before any download starts.
type InstallPlan struct {
	Files    []modrinth.File // to download into mods/
	Reenable []string        // disabled file names to rename back to .jar
}

// NoVersionError means a mod, or one of its required dependencies, has no build for the game version.
type NoVersionError struct {
	Name, MC   string
	Dependency bool
}

func (e *NoVersionError) Error() string {
	if e.Dependency {
		return fmt.Sprintf("Dependência %s não tem versão para Minecraft %s", e.Name, e.MC)
	}
	return fmt.Sprintf("Esse mod não tem versão para Minecraft %s", e.MC)
}

// PlanInstall resolves projectID and its required dependencies for Fabric on mcVersion.
// Already installed mods are skipped; disabled ones are queued to be re-enabled.
func PlanInstall(ctx context.Context, c *modrinth.Client, projectID, mcVersion string, installed []Mod) (InstallPlan, error) {
	var plan InstallPlan
	installedByProject := map[string]Mod{}
	for _, m := range installed {
		if m.ProjectID != "" {
			installedByProject[m.ProjectID] = m
		}
	}
	visited := map[string]bool{}

	var visit func(projectID, versionID string, isDep bool) error
	visit = func(projectID, versionID string, isDep bool) error {
		if visited[projectID] {
			return nil
		}
		visited[projectID] = true
		if m, ok := installedByProject[projectID]; ok {
			if !m.Enabled {
				plan.Reenable = append(plan.Reenable, m.File)
			}
			return nil
		}

		var v modrinth.Version
		if versionID != "" {
			got, err := c.Version(ctx, versionID)
			if err != nil {
				return err
			}
			v = *got
		} else {
			vs, err := c.ProjectVersions(ctx, projectID, []string{"fabric"}, []string{mcVersion})
			if err != nil {
				return err
			}
			picked, ok := PickVersion(vs, nil)
			if !ok {
				return noVersion(ctx, c, projectID, mcVersion, isDep)
			}
			v = picked
		}

		f, ok := PrimaryFile(v)
		if !ok {
			return noVersion(ctx, c, projectID, mcVersion, isDep)
		}
		plan.Files = append(plan.Files, f)

		for _, d := range v.Dependencies {
			if d.DependencyType == "required" && d.ProjectID != "" {
				if err := visit(d.ProjectID, d.VersionID, true); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if err := visit(projectID, "", false); err != nil {
		return InstallPlan{}, err
	}
	return plan, nil
}

// noVersion builds a NoVersionError named by the project title, falling back to its ID.
func noVersion(ctx context.Context, c *modrinth.Client, projectID, mcVersion string, isDep bool) error {
	name := projectID
	if ps, err := c.Projects(ctx, []string{projectID}); err == nil && len(ps) > 0 && ps[0].Title != "" {
		name = ps[0].Title
	}
	return &NoVersionError{Name: name, MC: mcVersion, Dependency: isDep}
}

// PrimaryFile returns the primary file of v, or its first file when none is marked primary.
func PrimaryFile(v modrinth.Version) (modrinth.File, bool) {
	for _, f := range v.Files {
		if f.Primary {
			return f, true
		}
	}
	if len(v.Files) > 0 {
		return v.Files[0], true
	}
	return modrinth.File{}, false
}

// ApplyInstall downloads the planned files into mods/ and re-enables the queued mods.
// It refuses to overwrite a different file with the same name before downloading anything.
func ApplyInstall(ctx context.Context, gameDir string, dl *download.Downloader, p InstallPlan) error {
	items := make([]download.Item, 0, len(p.Files))
	for _, f := range p.Files {
		if !ValidFileName(f.Filename) {
			return errInvalidFile
		}
		dest := filepath.Join(Dir(gameDir), f.Filename)
		if _, err := os.Stat(dest); err == nil {
			sum, err := fileSHA1(dest)
			if err != nil {
				return err
			}
			if sum != f.Hashes.SHA1 {
				return fmt.Errorf("Já existe um arquivo %s na pasta de mods", f.Filename)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		items = append(items, download.Item{URL: f.URL, Dest: dest, SHA1: f.Hashes.SHA1, Size: f.Size})
	}

	if err := dl.Run(ctx, items, nil); err != nil {
		return err
	}
	for _, name := range p.Reenable {
		if _, err := SetEnabled(gameDir, name, true); err != nil {
			return err
		}
	}
	return nil
}
