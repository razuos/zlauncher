package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"zlauncher/internal/launch"
	"zlauncher/internal/paths"
)

func main() {
	var (
		mcVer     = flag.String("mc", "", "Minecraft version (default: latest release)")
		loader    = flag.String("loader", "vanilla", "Loader type: vanilla|fabric")
		loaderVer = flag.String("loader-version", "", "Loader version (default: first stable)")
		name      = flag.String("name", "Steve", "Player name")
		instance  = flag.String("instance", "dev", "Instance ID")
		mem       = flag.Int("mem", 4096, "Memory in MB")
		dryRun    = flag.Bool("dry-run", false, "Print argv one per line without launching")
	)
	flag.Parse()

	if err := run(*mcVer, *loader, *loaderVer, *name, *instance, *mem, *dryRun); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "erro: %v\n", err)
		os.Exit(1)
	}
}

func run(mcVer, loader, loaderVer, name, instance string, mem int, dryRun bool) error {
	ctx := context.Background()

	root, err := paths.Root()
	if err != nil {
		return err
	}
	l := launch.NewLauncher(root)

	if mcVer == "" {
		m, err := l.Meta.Manifest(ctx)
		if err != nil {
			return fmt.Errorf("manifest: %w", err)
		}
		mcVer = m.Latest.Release
	}

	if loader == "fabric" && loaderVer == "" {
		loaders, err := l.Meta.Loaders(ctx, mcVer)
		if err != nil {
			return fmt.Errorf("fabric loaders for %s: %w", mcVer, err)
		}
		for _, lv := range loaders {
			if lv.Stable {
				loaderVer = lv.Version
				break
			}
		}
		if loaderVer == "" {
			return fmt.Errorf("no stable fabric loader found for %s", mcVer)
		}
	}

	resolved, javaExe, err := l.Prepare(ctx, launch.Spec{
		MCVersion:     mcVer,
		LoaderType:    loader,
		LoaderVersion: loaderVer,
	}, func(p launch.PrepareProgress) {
		fmt.Fprintf(os.Stderr, "\r%-10s %d/%d   ", p.Phase, p.Done, p.Total)
	})
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}

	gameDir := filepath.Join(root, "instances", instance, "minecraft")
	logPath := filepath.Join(root, "instances", instance, "logs", "launcher-latest.log")

	argv := launch.BuildCommand(resolved, javaExe, launch.Opts{
		Root:            root,
		InstanceID:      instance,
		GameDir:         gameDir,
		PlayerName:      name,
		MemoryMB:        mem,
		LauncherVersion: "dev",
	})

	if dryRun {
		for _, a := range argv {
			fmt.Println(a)
		}
		return nil
	}

	nativesDir := filepath.Join(root, "natives", instance)
	if err := os.RemoveAll(nativesDir); err != nil {
		return err
	}
	if err := os.MkdirAll(nativesDir, 0o755); err != nil {
		return err
	}

	proc, err := launch.Start(argv, gameDir, logPath)
	if err != nil {
		return err
	}
	return <-proc.Done
}
