package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"zlauncher/frontend"
	"zlauncher/internal/app"
	"zlauncher/internal/paths"
)

func init() {
	application.RegisterEvent[app.PrepareProgressEvent]("prepare:progress")
	application.RegisterEvent[app.ImportProgressEvent]("import:progress")
	application.RegisterEvent[app.GameStartedEvent]("game:started")
	application.RegisterEvent[app.GameExitedEvent]("game:exited")
	application.RegisterEvent[app.ErrorEvent]("error")
}

func prepareLinuxWebviewEnv(root string) func() {
	if runtime.GOOS != "linux" {
		return func() {}
	}
	origCache, hadCache := os.LookupEnv("XDG_CACHE_HOME")
	origData, hadData := os.LookupEnv("XDG_DATA_HOME")

	cacheDir := filepath.Join(root, "webview", "cache")
	dataDir := filepath.Join(root, "webview", "share")
	_ = os.MkdirAll(cacheDir, 0o755)
	_ = os.MkdirAll(dataDir, 0o755)
	_ = os.Setenv("XDG_CACHE_HOME", cacheDir)
	_ = os.Setenv("XDG_DATA_HOME", dataDir)

	var once sync.Once
	return func() {
		once.Do(func() {
			if hadCache {
				_ = os.Setenv("XDG_CACHE_HOME", origCache)
			} else {
				_ = os.Unsetenv("XDG_CACHE_HOME")
			}
			if hadData {
				_ = os.Setenv("XDG_DATA_HOME", origData)
			} else {
				_ = os.Unsetenv("XDG_DATA_HOME")
			}
		})
	}
}

func main() {
	root, err := paths.Root()
	if err != nil {
		log.Fatalf("zlauncher: resolve data dir: %v", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		log.Fatalf("zlauncher: create data dir: %v", err)
	}

	restoreWebviewEnv := prepareLinuxWebviewEnv(root)
	defer restoreWebviewEnv()

	coreApp, err := app.New(root, nil)
	if err != nil {
		log.Fatalf("zlauncher: init app: %v", err)
	}

	dialogSvc := &DialogService{}

	wailsApp := application.New(application.Options{
		Name:        "zlauncher",
		Description: "Launcher simples de Minecraft Java",
		Services: []application.Service{
			application.NewService(coreApp),
			application.NewService(dialogSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(frontend.Dist),
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: filepath.Join(root, "webview"),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	coreApp.Emit = func(ev app.Event) {
		wailsApp.Event.Emit(ev.Name, ev.Data)
	}

	wailsApp.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(event *application.ApplicationEvent) {
		restoreWebviewEnv()
	})

	mainWin := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "zlauncher",
		Width:            540,
		Height:           620,
		MinWidth:         460,
		MinHeight:        500,
		BackgroundColour: application.NewRGB(18, 19, 24),
		URL:              "/",
	})

	dialogSvc.app = wailsApp
	dialogSvc.win = mainWin

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
