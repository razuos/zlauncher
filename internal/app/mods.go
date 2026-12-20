package app

import (
	"context"
	"errors"
	"log"
	"net"
	"net/url"
	"strings"
	"time"

	"zlauncher/internal/i18n"
	"zlauncher/internal/instance"
	"zlauncher/internal/modrinth"
	"zlauncher/internal/mods"
)

// modInstance returns the instance for a mod operation, which must exist and use Fabric.
func (a *App) modInstance(id string) (*instance.Instance, error) {
	in, err := a.store.Get(id)
	if err != nil {
		return nil, errors.New(i18n.T("Instância não encontrada"))
	}
	if in.Loader.Type != "fabric" {
		return nil, errors.New(i18n.T("Mods só funcionam em instâncias Fabric"))
	}
	return in, nil
}

// beginModOp marks a write to the instance's mods as running; the returned func ends it.
func (a *App) beginModOp(id string) (func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running[id] != nil || a.preparing[id] != nil {
		return nil, errors.New(i18n.T("Feche o jogo para alterar os mods"))
	}
	if a.modOps[id] {
		return nil, errors.New(i18n.T("Aguarde a operação atual terminar"))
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

	ctx := context.Background()
	list, err := mods.List(a.store.GameDir(id))
	if err != nil {
		return modrinthError(err)
	}
	// Planning from a partial identification could install a mod twice, so a failed lookup aborts.
	installed, err := mods.IdentifyStrict(ctx, a.modrinth, a.modCache, list)
	if err != nil {
		return modrinthError(err)
	}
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

// modrinthError turns a failure into a message for the user: only network and Modrinth API
// errors are blamed on Modrinth; everything else is logged and reported generically.
func modrinthError(err error) error {
	if err == nil {
		return nil
	}
	var noVersion *mods.NoVersionError
	if errors.As(err, &noVersion) {
		return err
	}
	msg := err.Error()
	var dupErr *mods.DuplicateFileError
	if errors.As(err, &dupErr) || msg == i18n.T("Arquivo de mod inválido") {
		return err
	}

	var statusErr *modrinth.StatusError
	if errors.As(err, &statusErr) || errors.Is(err, modrinth.ErrNotFound) {
		return errors.New(i18n.T("O Modrinth não respondeu. Tente de novo em instantes."))
	}
	var urlErr *url.Error
	var netErr net.Error
	if errors.As(err, &urlErr) || errors.As(err, &netErr) {
		return errors.New(i18n.T("Sem conexão com o Modrinth"))
	}
	log.Printf("zlauncher: %v", err)
	return errors.New(i18n.T("Não foi possível concluir a operação. Veja o log para mais detalhes."))
}
