package app

import (
	"context"
	"errors"
	"log"
	"net"
	"net/url"
	"strings"
	"time"

	"zlauncher/internal/instance"
	"zlauncher/internal/modrinth"
	"zlauncher/internal/mods"
)

// modInstance returns the instance for a mod operation, which must exist and use Fabric.
func (a *App) modInstance(id string) (*instance.Instance, error) {
	in, err := a.store.Get(id)
	if err != nil {
		return nil, errors.New("Instância não encontrada")
	}
	if in.Loader.Type != "fabric" {
		return nil, errors.New("Mods só funcionam em instâncias Fabric")
	}
	return in, nil
}

// beginModOp marks a write to the instance's mods as running; the returned func ends it.
func (a *App) beginModOp(id string) (func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running[id] != nil || a.preparing[id] != nil {
		return nil, errors.New("Feche o jogo para alterar os mods")
	}
	if a.modOps[id] {
		return nil, errors.New("Aguarde a operação atual terminar")
	}
	a.modOps[id] = true
	return func() {
		a.mu.Lock()
		delete(a.modOps, id)
		a.mu.Unlock()
	}, nil
}

func (a *App) ListMods(id string) ([]mods.Mod, error) {
	if _, err := a.modInstance(id); err != nil {
		return nil, err
	}
	list, err := mods.List(a.store.GameDir(id))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return mods.Identify(ctx, a.modrinth, a.modCache, list), nil
}

func (a *App) SearchMods(id, query string) ([]modrinth.SearchHit, error) {
	in, err := a.modInstance(id)
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return []modrinth.SearchHit{}, nil
	}
	facets := [][]string{
		{"project_type:mod"},
		{"categories:fabric"},
		{"versions:" + in.MinecraftVersion},
	}
	hits, err := a.modrinth.Search(context.Background(), query, facets, 20)
	if err != nil {
		return nil, modrinthError(err)
	}
	return hits, nil
}

func (a *App) InstallMod(id, projectID string) error {
	in, err := a.modInstance(id)
	if err != nil {
		return err
	}
	release, err := a.beginModOp(id)
	if err != nil {
		return err
	}
	defer release()

	installed, err := a.ListMods(id)
	if err != nil {
		return err
	}
	ctx := context.Background()
	plan, err := mods.PlanInstall(ctx, a.modrinth, projectID, in.MinecraftVersion, installed)
	if err != nil {
		return modrinthError(err)
	}
	return modrinthError(mods.ApplyInstall(ctx, a.store.GameDir(id), a.modDL, plan))
}

func (a *App) SetModEnabled(id, file string, enabled bool) error {
	if _, err := a.modInstance(id); err != nil {
		return err
	}
	release, err := a.beginModOp(id)
	if err != nil {
		return err
	}
	defer release()
	_, err = mods.SetEnabled(a.store.GameDir(id), file, enabled)
	return err
}

func (a *App) RemoveMod(id, file string) error {
	if _, err := a.modInstance(id); err != nil {
		return err
	}
	release, err := a.beginModOp(id)
	if err != nil {
		return err
	}
	defer release()
	return mods.Remove(a.store.GameDir(id), file)
}

// modrinthError turns a Modrinth or download failure into a message for the user.
func modrinthError(err error) error {
	if err == nil {
		return nil
	}
	log.Printf("zlauncher: modrinth: %v", err)

	var noVersion *mods.NoVersionError
	if errors.As(err, &noVersion) {
		return err
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "Já existe um arquivo ") || msg == "Arquivo de mod inválido" {
		return err
	}

	var urlErr *url.Error
	var netErr net.Error
	if errors.As(err, &urlErr) || errors.As(err, &netErr) {
		return errors.New("Sem conexão com o Modrinth")
	}
	return errors.New("O Modrinth não respondeu. Tente de novo em instantes.")
}
