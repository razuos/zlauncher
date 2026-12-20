package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"zlauncher/internal/download"
	"zlauncher/internal/exportimport"
	"zlauncher/internal/i18n"
	"zlauncher/internal/instance"
	"zlauncher/internal/launch"
	"zlauncher/internal/meta"
	"zlauncher/internal/modrinth"
	"zlauncher/internal/mods"
	"zlauncher/internal/paths"
)

const (
	defaultLauncherVersion = "0.1.0"

	errInvalidPlayerName = "Nome inválido: use 3 a 16 letras, números ou _"
	errAlreadyRunning    = "Esta instância já está aberta"
	errOfflineNoCache    = "Sem conexão. Na primeira vez é preciso internet para baixar o jogo."
)

type Event struct {
	Name string `json:"name"`
	Data any    `json:"data"`
}

type PrepareProgressEvent struct {
	ID    string       `json:"id"`
	Phase launch.Phase `json:"phase"`
	Done  int          `json:"done"`
	Total int          `json:"total"`
}

type GameStartedEvent struct {
	ID string `json:"id"`
}

type GameExitedEvent struct {
	ID      string `json:"id"`
	Code    int    `json:"code"`
	Crashed bool   `json:"crashed"`
}

type ErrorEvent struct {
	ID      string `json:"id"`
	Message string `json:"message"`
	Warning bool   `json:"warning,omitempty"`
}

type InstanceView struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	MinecraftVersion string   `json:"minecraftVersion"`
	LoaderType       string   `json:"loaderType"`
	LoaderVersion    string   `json:"loaderVersion"`
	MemoryMB         int      `json:"memoryMB"`
	ExtraJVMArgs     []string `json:"extraJvmArgs"`
	Running          bool     `json:"running"`
}

type InstanceRequest struct {
	Name             string   `json:"name"`
	MinecraftVersion string   `json:"minecraftVersion"`
	LoaderType       string   `json:"loaderType"`
	LoaderVersion    string   `json:"loaderVersion"`
	MemoryMB         int      `json:"memoryMB"`
	ExtraJVMArgs     []string `json:"extraJvmArgs"`
}

type SystemInfo struct {
	TotalRAMMB      int `json:"totalRAMMB"`
	DefaultMemoryMB int `json:"defaultMemoryMB"`
	MaxMemoryMB     int `json:"maxMemoryMB"`
}

type App struct {
	root            string
	store           *instance.Store
	launcher        *launch.Launcher
	launcherVersion string

	mu           sync.Mutex
	running      map[string]*launch.Process
	preparing    map[string]context.CancelFunc
	forceStopped map[string]bool

	modrinth *modrinth.Client
	modCache *mods.Cache
	modDL    *download.Downloader
	modOps   map[string]bool // guarded by mu

	Emit func(Event)
}

func New(root string, emit func(Event)) (*App, error) {
	if root == "" {
		var err error
		root, err = paths.Root()
		if err != nil {
			return nil, err
		}
	}
	if s, err := instance.LoadSettings(root); err == nil && s.Locale != "" {
		i18n.SetLocale(s.Locale)
	}
	return &App{
		root:            root,
		store:           &instance.Store{Root: root},
		launcher:        launch.NewLauncher(root),
		launcherVersion: defaultLauncherVersion,
		running:         make(map[string]*launch.Process),
		preparing:       make(map[string]context.CancelFunc),
		forceStopped:    make(map[string]bool),
		modrinth:        modrinth.New("zlauncher/" + defaultLauncherVersion),
		modCache:        &mods.Cache{Dir: filepath.Join(root, "meta", "modrinth")},
		modDL:           &download.Downloader{},
		modOps:          make(map[string]bool),
		Emit:            emit,
	}, nil
}

func (a *App) emit(name string, data any) {
	if a.Emit != nil {
		a.Emit(Event{Name: name, Data: data})
	}
}

func (a *App) GetSettings() (instance.Settings, error) {
	s, err := instance.LoadSettings(a.root)
	if err != nil {
		return instance.Settings{}, err
	}
	return *s, nil
}

// SetLocale switches the backend messages to locale (pt-BR or en-US) and saves it in settings.
func (a *App) SetLocale(locale string) error {
	i18n.SetLocale(locale)
	s, err := instance.LoadSettings(a.root)
	if err != nil {
		return err
	}
	s.Locale = i18n.Locale()
	return instance.SaveSettings(a.root, s)
}

func (a *App) SetPlayerName(name string) error {
	if !instance.ValidPlayerName(name) {
		return errors.New(i18n.T(errInvalidPlayerName))
	}
	s, err := instance.LoadSettings(a.root)
	if err != nil {
		return err
	}
	s.PlayerName = name
	return instance.SaveSettings(a.root, s)
}

func (a *App) ListInstances() ([]InstanceView, error) {
	list, err := a.store.List()
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	views := make([]InstanceView, 0, len(list))
	for _, in := range list {
		views = append(views, a.toViewLocked(in))
	}
	return views, nil
}

func (a *App) EnsureFirstInstance(ctx context.Context) error {
	list, err := a.store.List()
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return nil
	}

	m, err := a.launcher.Meta.Manifest(ctx)
	if err != nil {
		log.Printf("zlauncher: fetch manifest for first instance: %v", err)
		return errors.New(friendlyError(err))
	}
	latest := m.Latest.Release
	if latest == "" {
		return errors.New(i18n.T("Não foi possível identificar a versão mais recente do Minecraft."))
	}

	mem := a.defaultMemoryMB()
	_, err = a.store.Create(instance.Instance{
		Name:             "Minecraft " + latest,
		MinecraftVersion: latest,
		Loader:           instance.Loader{Type: "vanilla"},
		MemoryMB:         mem,
		ExtraJVMArgs:     []string{},
	})
	return err
}

func (a *App) ListMinecraftVersions(ctx context.Context, loaderType string) ([]string, error) {
	releases, err := a.launcher.Meta.Releases(ctx)
	if err != nil {
		log.Printf("zlauncher: list minecraft releases: %v", err)
		return nil, errors.New(friendlyError(err))
	}

	switch loaderType {
	case "", "vanilla":
		ids := make([]string, len(releases))
		for i, r := range releases {
			ids[i] = r.ID
		}
		return ids, nil
	case "fabric":
		games, err := a.launcher.Meta.FabricGames(ctx)
		if err != nil {
			log.Printf("zlauncher: list fabric games: %v", err)
			return nil, errors.New(friendlyError(err))
		}
		supported := make(map[string]struct{}, len(games))
		for _, g := range games {
			supported[g] = struct{}{}
		}
		ids := make([]string, 0, len(releases))
		for _, r := range releases {
			if _, ok := supported[r.ID]; ok {
				ids = append(ids, r.ID)
			}
		}
		return ids, nil
	default:
		return nil, fmt.Errorf(i18n.T("Loader não suportado: %s"), loaderType)
	}
}

func (a *App) ListLoaderVersions(ctx context.Context, mc string) ([]meta.LoaderVersion, error) {
	loaders, err := a.launcher.Meta.Loaders(ctx, mc)
	if err != nil {
		log.Printf("zlauncher: list fabric loaders for %s: %v", mc, err)
		return nil, errors.New(friendlyError(err))
	}
	return loaders, nil
}

func (a *App) CreateInstance(req InstanceRequest) (InstanceView, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return InstanceView{}, errors.New(i18n.T("Informe um nome para a instância"))
	}
	mcVer := strings.TrimSpace(req.MinecraftVersion)
	if mcVer == "" {
		return InstanceView{}, errors.New(i18n.T("Selecione uma versão do Minecraft"))
	}

	loaderType := req.LoaderType
	if loaderType == "" {
		loaderType = "vanilla"
	}
	loaderVer := strings.TrimSpace(req.LoaderVersion)
	switch loaderType {
	case "vanilla":
		loaderVer = ""
	case "fabric":
		if loaderVer == "" {
			var err error
			loaderVer, err = a.firstStableLoader(context.Background(), mcVer)
			if err != nil {
				log.Printf("zlauncher: resolve default fabric loader for %s: %v", mcVer, err)
				return InstanceView{}, errors.New(friendlyError(err))
			}
		}
	default:
		return InstanceView{}, fmt.Errorf(i18n.T("Loader não suportado: %s"), loaderType)
	}

	mem := req.MemoryMB
	if mem <= 0 {
		mem = a.defaultMemoryMB()
	}
	if maxMem := instance.MaxMemoryMB(instance.TotalRAMMB()); mem > maxMem {
		mem = maxMem
	}

	extra := req.ExtraJVMArgs
	if extra == nil {
		extra = []string{}
	}

	created, err := a.store.Create(instance.Instance{
		Name:             name,
		MinecraftVersion: mcVer,
		Loader:           instance.Loader{Type: loaderType, Version: loaderVer},
		MemoryMB:         mem,
		ExtraJVMArgs:     extra,
	})
	if err != nil {
		return InstanceView{}, err
	}
	return a.toView(*created), nil
}

func (a *App) UpdateInstance(id string, req InstanceRequest) (InstanceView, error) {
	in, err := a.store.Get(id)
	if err != nil {
		return InstanceView{}, errors.New(i18n.T("Instância não encontrada"))
	}

	if name := strings.TrimSpace(req.Name); name != "" {
		in.Name = name
	}
	// Minecraft version and loader type are fixed at creation; only the Fabric loader version may change.
	if v := strings.TrimSpace(req.LoaderVersion); v != "" && in.Loader.Type == "fabric" {
		in.Loader.Version = v
	}

	if req.MemoryMB > 0 {
		mem := req.MemoryMB
		if maxMem := instance.MaxMemoryMB(instance.TotalRAMMB()); mem > maxMem {
			mem = maxMem
		}
		in.MemoryMB = mem
	}
	if req.ExtraJVMArgs != nil {
		in.ExtraJVMArgs = req.ExtraJVMArgs
	}

	a.mu.Lock()
	latest, err := a.store.Get(id)
	if err == nil {
		in.LastPlayedAt = latest.LastPlayedAt
		err = a.store.Save(in)
	}
	a.mu.Unlock()
	if err != nil {
		return InstanceView{}, err
	}
	return a.toView(*in), nil
}

func (a *App) DuplicateInstance(id string) (InstanceView, error) {
	dup, err := a.store.Duplicate(id, "")
	if err != nil {
		return InstanceView{}, err
	}
	return a.toView(*dup), nil
}

func (a *App) ListWorlds(id string) ([]string, error) {
	return a.store.ListWorlds(id)
}

// CopyWorld copies a world between instances and returns the name it got in the destination.
func (a *App) CopyWorld(srcID, world, dstID string) (string, error) {
	a.mu.Lock()
	busy := a.running[srcID] != nil
	a.mu.Unlock()
	if busy {
		// The game rewrites the world while open; a copy taken now could be half-saved.
		return "", errors.New(i18n.T("Feche o jogo dessa instância antes de copiar o mundo"))
	}
	return a.store.CopyWorld(srcID, world, dstID)
}

func (a *App) DeleteInstance(id string) error {
	a.mu.Lock()
	busy := a.running[id] != nil || a.preparing[id] != nil || a.modOps[id]
	a.mu.Unlock()
	if busy {
		return errors.New(i18n.T("Não é possível excluir uma instância enquanto ela está aberta"))
	}
	if err := a.store.Delete(id); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(a.root, "natives", id))
}

func (a *App) ExportInstance(id, destZip string, opt exportimport.ExportOptions) error {
	return exportimport.Export(a.store, id, opt, destZip, a.launcherVersion)
}

// ExportMrpack writes the instance as a Modrinth modpack; it needs Modrinth to identify the mods.
func (a *App) ExportMrpack(id, destPath string, includeOptions bool) error {
	err := exportimport.ExportMrpack(context.Background(), a.store, id, includeOptions, a.modrinth, destPath)
	if errors.Is(err, exportimport.ErrOffline) {
		return err
	}
	return modrinthError(err)
}

type ImportProgressEvent struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

func (a *App) ImportInstance(zipPath string) (InstanceView, error) {
	isMrpack, err := exportimport.IsMrpack(zipPath)
	if err != nil {
		return InstanceView{}, err
	}
	var in *instance.Instance
	if isMrpack {
		in, err = a.importMrpack(context.Background(), zipPath)
	} else {
		in, err = exportimport.Import(a.store, zipPath)
	}
	if err != nil {
		return InstanceView{}, err
	}
	return a.toView(*in), nil
}

// supportedMC reports whether a Minecraft version is one zlauncher can run (1.21 and newer).
func (a *App) supportedMC(ctx context.Context) (func(string) bool, error) {
	releases, err := a.launcher.Meta.Releases(ctx)
	if err != nil {
		return nil, errors.New(friendlyError(err))
	}
	supported := make(map[string]bool, len(releases))
	for _, r := range releases {
		supported[r.ID] = true
	}
	return func(mc string) bool { return supported[mc] }, nil
}

func (a *App) importMrpack(ctx context.Context, zipPath string) (*instance.Instance, error) {
	supported, err := a.supportedMC(ctx)
	if err != nil {
		return nil, err
	}
	in, err := exportimport.ImportMrpack(ctx, a.store, zipPath, exportimport.MrpackImportOptions{
		DL:          a.modDL,
		SupportedMC: supported,
		OnProgress: func(p download.Progress) {
			a.emit("import:progress", ImportProgressEvent{Done: p.Done, Total: p.Total})
		},
	})
	if errors.Is(err, exportimport.ErrMrpackDownload) {
		return nil, modrinthError(err)
	}
	return in, err
}

func (a *App) Play(id string) error {
	settings, err := a.GetSettings()
	if err != nil {
		return err
	}
	if !instance.ValidPlayerName(settings.PlayerName) {
		return errors.New(i18n.T(errInvalidPlayerName))
	}

	in, err := a.store.Get(id)
	if err != nil {
		return errors.New(i18n.T("Instância não encontrada"))
	}

	a.mu.Lock()
	if a.running[id] != nil || a.preparing[id] != nil {
		a.mu.Unlock()
		return errors.New(i18n.T(errAlreadyRunning))
	}
	if a.modOps[id] {
		a.mu.Unlock()
		return errors.New(i18n.T("Aguarde a operação atual terminar"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.preparing[id] = cancel
	a.mu.Unlock()

	go a.runInstance(ctx, in, settings.PlayerName)
	return nil
}

func (a *App) CancelPrepare(id string) {
	a.mu.Lock()
	cancel := a.preparing[id]
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

type PrepareCancelledEvent struct {
	ID string `json:"id"`
}

func (a *App) ForceStop(id string) error {
	a.mu.Lock()
	proc := a.running[id]
	if proc == nil {
		a.mu.Unlock()
		return errors.New(i18n.T("Esta instância não está aberta"))
	}
	a.forceStopped[id] = true
	a.mu.Unlock()

	if proc.Cmd != nil && proc.Cmd.Process != nil {
		if err := proc.Cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
	}
	return nil
}

func (a *App) InstanceDir(id string) string {
	return a.store.Dir(id)
}

func (a *App) LogPath(id string) string {
	return filepath.Join(a.store.Dir(id), "logs", "launcher-latest.log")
}

func (a *App) SystemInfo() SystemInfo {
	total := instance.TotalRAMMB()
	return SystemInfo{
		TotalRAMMB:      total,
		DefaultMemoryMB: instance.DefaultMemoryMB(total),
		MaxMemoryMB:     instance.MaxMemoryMB(total),
	}
}

func (a *App) runInstance(ctx context.Context, in *instance.Instance, playerName string) {
	finishCancelled := func() {
		a.finishPrepare(in.ID)
		a.emit("prepare:cancelled", PrepareCancelledEvent{ID: in.ID})
	}
	onProgress := func(p launch.PrepareProgress) {
		a.emit("prepare:progress", PrepareProgressEvent{
			ID:    in.ID,
			Phase: p.Phase,
			Done:  p.Done,
			Total: p.Total,
		})
	}

	spec := launch.Spec{
		MCVersion:     in.MinecraftVersion,
		LoaderType:    in.Loader.Type,
		LoaderVersion: in.Loader.Version,
	}

	resolved, javaExe, err := a.launcher.Prepare(ctx, spec, onProgress)
	if err != nil && in.Loader.Type == "fabric" && errors.Is(err, meta.ErrNotFound) {
		newVer, fbErr := a.firstStableLoader(ctx, in.MinecraftVersion)
		if fbErr != nil {
			if errors.Is(fbErr, context.Canceled) {
				finishCancelled()
				return
			}
			a.finishPrepare(in.ID)
			a.reportError(in.ID, fbErr)
			return
		}
		if newVer != in.Loader.Version {
			a.mu.Lock()
			latest, saveErr := a.store.Get(in.ID)
			if saveErr == nil {
				latest.Loader.Version = newVer
				saveErr = a.store.Save(latest)
			}
			a.mu.Unlock()
			if saveErr != nil {
				log.Printf("zlauncher: save fallback loader for %s: %v", in.ID, saveErr)
			}
			a.emit("error", ErrorEvent{
				ID:      in.ID,
				Message: i18n.Sprintf("Versão do loader indisponível; usando %s", newVer),
				Warning: true,
			})
			spec.LoaderVersion = newVer
			resolved, javaExe, err = a.launcher.Prepare(ctx, spec, onProgress)
		}
	}

	if err != nil {
		if errors.Is(err, context.Canceled) {
			finishCancelled()
			return
		}
		a.finishPrepare(in.ID)
		a.reportError(in.ID, err)
		return
	}

	nativesDir := filepath.Join(a.root, "natives", in.ID)
	if err := os.RemoveAll(nativesDir); err != nil {
		a.finishPrepare(in.ID)
		a.reportError(in.ID, fmt.Errorf("clean natives: %w", err))
		return
	}
	if err := os.MkdirAll(nativesDir, 0o755); err != nil {
		a.finishPrepare(in.ID)
		a.reportError(in.ID, fmt.Errorf("create natives dir: %w", err))
		return
	}

	mem := in.MemoryMB
	if mem <= 0 {
		mem = a.defaultMemoryMB()
	}
	gameDir := a.store.GameDir(in.ID)
	logPath := a.LogPath(in.ID)
	argv := launch.BuildCommand(resolved, javaExe, launch.Opts{
		Root:            a.root,
		InstanceID:      in.ID,
		GameDir:         gameDir,
		PlayerName:      playerName,
		MemoryMB:        mem,
		ExtraJVMArgs:    in.ExtraJVMArgs,
		LauncherVersion: a.launcherVersion,
	})

	if ctx.Err() != nil {
		finishCancelled()
		return
	}

	proc, err := launch.Start(argv, gameDir, logPath)

	a.mu.Lock()
	if cancel, ok := a.preparing[in.ID]; ok {
		cancel()
		delete(a.preparing, in.ID)
	}
	if err != nil {
		a.mu.Unlock()
		a.reportError(in.ID, fmt.Errorf("start process: %w", err))
		return
	}
	a.running[in.ID] = proc
	delete(a.forceStopped, in.ID)
	a.mu.Unlock()

	a.mu.Lock()
	latest, getErr := a.store.Get(in.ID)
	if getErr == nil {
		now := time.Now().UTC()
		latest.LastPlayedAt = &now
		getErr = a.store.Save(latest)
	}
	if getErr != nil {
		log.Printf("zlauncher: update lastPlayedAt for %s: %v", in.ID, getErr)
	}
	a.mu.Unlock()

	a.emit("game:started", GameStartedEvent{ID: in.ID})

	waitErr := <-proc.Done
	code := exitCode(waitErr)

	a.mu.Lock()
	delete(a.running, in.ID)
	forced := a.forceStopped[in.ID]
	delete(a.forceStopped, in.ID)
	a.mu.Unlock()

	a.emit("game:exited", GameExitedEvent{
		ID:      in.ID,
		Code:    code,
		Crashed: code != 0 && !forced,
	})
}

func (a *App) finishPrepare(id string) {
	a.mu.Lock()
	if cancel, ok := a.preparing[id]; ok {
		cancel()
		delete(a.preparing, id)
	}
	a.mu.Unlock()
}

func (a *App) reportError(id string, err error) {
	log.Printf("zlauncher: instance %s error: %v", id, err)
	a.appendInstanceLog(id, err)
	a.emit("error", ErrorEvent{
		ID:      id,
		Message: friendlyError(err),
	})
}

func (a *App) appendInstanceLog(id string, err error) {
	logPath := a.LogPath(id)
	if mkErr := os.MkdirAll(filepath.Dir(logPath), 0o755); mkErr != nil {
		return
	}
	f, openErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if openErr != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "[%s] error: %v\n", time.Now().UTC().Format(time.RFC3339), err)
}

func (a *App) firstStableLoader(ctx context.Context, mc string) (string, error) {
	loaders, err := a.launcher.Meta.Loaders(ctx, mc)
	if err != nil {
		return "", err
	}
	for _, lv := range loaders {
		if lv.Stable {
			return lv.Version, nil
		}
	}
	return "", fmt.Errorf("no stable fabric loader for %s: %w", mc, meta.ErrNotFound)
}

func (a *App) defaultMemoryMB() int {
	return instance.DefaultMemoryMB(instance.TotalRAMMB())
}

func (a *App) toView(in instance.Instance) InstanceView {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.toViewLocked(in)
}

func (a *App) toViewLocked(in instance.Instance) InstanceView {
	extra := in.ExtraJVMArgs
	if extra == nil {
		extra = []string{}
	}
	return InstanceView{
		ID:               in.ID,
		Name:             in.Name,
		MinecraftVersion: in.MinecraftVersion,
		LoaderType:       in.Loader.Type,
		LoaderVersion:    in.Loader.Version,
		MemoryMB:         in.MemoryMB,
		ExtraJVMArgs:     extra,
		Running:          a.running[in.ID] != nil,
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if c := exitErr.ExitCode(); c != 0 {
			return c
		}
	}
	return 1
}

func friendlyError(err error) string {
	var urlErr *url.Error
	var netErr net.Error
	if errors.As(err, &urlErr) || errors.As(err, &netErr) {
		return i18n.T(errOfflineNoCache)
	}
	if errors.Is(err, meta.ErrNotFound) {
		return i18n.T("Versão não encontrada.")
	}
	return i18n.T("Não foi possível iniciar o jogo. Veja o log para mais detalhes.")
}
