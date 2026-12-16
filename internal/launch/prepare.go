package launch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"zlauncher/internal/download"
	"zlauncher/internal/javart"
	"zlauncher/internal/meta"
	"zlauncher/internal/profile"
)

const defaultAssetsBase = "https://resources.download.minecraft.net"

type Phase string

const (
	PhaseMetadata  Phase = "metadata"
	PhaseJava      Phase = "java"
	PhaseLibraries Phase = "libraries"
	PhaseClient    Phase = "client"
	PhaseAssets    Phase = "assets"
)

type PrepareProgress struct {
	Phase Phase
	download.Progress
}

type Spec struct {
	MCVersion, LoaderType, LoaderVersion string // LoaderType: vanilla|fabric
}

type Launcher struct {
	Root       string
	Meta       *meta.Client
	DL         *download.Downloader
	Java       *javart.Installer
	AssetsBase string
}

func NewLauncher(root string) *Launcher {
	metaDir := filepath.Join(root, "meta")
	dl := &download.Downloader{}
	metaClient := meta.NewClient(metaDir)
	return &Launcher{
		Root: root,
		Meta: metaClient,
		DL:   dl,
		Java: &javart.Installer{
			DL:          dl,
			Meta:        metaClient,
			RuntimesDir: filepath.Join(root, "runtimes"),
			CacheDir:    metaDir,
		},
		AssetsBase: defaultAssetsBase,
	}
}

func (l *Launcher) assetsBase() string {
	base := l.AssetsBase
	if base == "" {
		base = defaultAssetsBase
	}
	return strings.TrimRight(base, "/")
}

func (l *Launcher) Prepare(ctx context.Context, s Spec, onProgress func(PrepareProgress)) (*profile.Resolved, string, error) {
	emit := func(phase Phase, p download.Progress) {
		if onProgress != nil {
			onProgress(PrepareProgress{Phase: phase, Progress: p})
		}
	}

	// 1. Metadata & profile resolution
	emit(PhaseMetadata, download.Progress{Done: 0, Total: 1})
	vanilla, err := l.Meta.Version(ctx, s.MCVersion)
	if err != nil {
		return nil, "", fmt.Errorf("fetch version %s: %w", s.MCVersion, err)
	}

	var loader *meta.VersionJSON
	switch s.LoaderType {
	case "", "vanilla":
		// no loader profile
	case "fabric":
		loader, err = l.Meta.LoaderProfile(ctx, s.MCVersion, s.LoaderVersion)
		if err != nil {
			return nil, "", fmt.Errorf("fetch fabric profile %s/%s: %w", s.MCVersion, s.LoaderVersion, err)
		}
	default:
		return nil, "", fmt.Errorf("unsupported loader type %q", s.LoaderType)
	}

	resolved, err := profile.Resolve(vanilla, loader, profile.Env{OS: runtime.GOOS})
	if err != nil {
		return nil, "", fmt.Errorf("resolve profile: %w", err)
	}
	emit(PhaseMetadata, download.Progress{Done: 1, Total: 1})

	// 2. Java runtime
	javaEmitted := false
	javaExe, err := l.Java.Ensure(ctx, resolved.JavaComponent, func(p download.Progress) {
		javaEmitted = true
		emit(PhaseJava, p)
	})
	if err != nil {
		return nil, "", fmt.Errorf("ensure java runtime %s: %w", resolved.JavaComponent, err)
	}
	if !javaEmitted {
		emit(PhaseJava, download.Progress{Done: 1, Total: 1})
	}

	// 3. Libraries
	libItems := make([]download.Item, len(resolved.Libraries))
	for i, lib := range resolved.Libraries {
		libItems[i] = download.Item{
			URL:  lib.URL,
			Dest: filepath.Join(l.Root, "libraries", filepath.FromSlash(lib.Path)),
			SHA1: lib.SHA1,
			Size: lib.Size,
		}
	}
	if err := l.DL.Run(ctx, libItems, func(p download.Progress) {
		emit(PhaseLibraries, p)
	}); err != nil {
		return nil, "", fmt.Errorf("download libraries: %w", err)
	}

	// 4. Client jar
	clientItem := download.Item{
		URL:  resolved.Client.URL,
		Dest: filepath.Join(l.Root, "versions", resolved.MCVersion, resolved.MCVersion+".jar"),
		SHA1: resolved.Client.SHA1,
		Size: resolved.Client.Size,
	}
	if err := l.DL.Run(ctx, []download.Item{clientItem}, func(p download.Progress) {
		emit(PhaseClient, p)
	}); err != nil {
		return nil, "", fmt.Errorf("download client jar: %w", err)
	}

	// 5. Assets index and objects
	indexDest := filepath.Join(l.Root, "assets", "indexes", resolved.AssetIndex.ID+".json")
	indexItem := download.Item{
		URL:  resolved.AssetIndex.URL,
		Dest: indexDest,
		SHA1: resolved.AssetIndex.SHA1,
	}
	if err := l.DL.Run(ctx, []download.Item{indexItem}, nil); err != nil {
		return nil, "", fmt.Errorf("download asset index: %w", err)
	}

	indexBytes, err := os.ReadFile(indexDest)
	if err != nil {
		return nil, "", fmt.Errorf("read asset index: %w", err)
	}
	var assetIndex struct {
		Objects map[string]struct {
			Hash string `json:"hash"`
			Size int64  `json:"size"`
		} `json:"objects"`
	}
	if err := json.Unmarshal(indexBytes, &assetIndex); err != nil {
		return nil, "", fmt.Errorf("parse asset index: %w", err)
	}

	assetsBase := l.assetsBase()
	seenHash := make(map[string]bool, len(assetIndex.Objects))
	assetItems := make([]download.Item, 0, len(assetIndex.Objects))
	for _, obj := range assetIndex.Objects {
		if len(obj.Hash) < 2 || seenHash[obj.Hash] {
			continue
		}
		seenHash[obj.Hash] = true
		prefix := obj.Hash[:2]
		assetItems = append(assetItems, download.Item{
			URL:  assetsBase + "/" + prefix + "/" + obj.Hash,
			Dest: filepath.Join(l.Root, "assets", "objects", prefix, obj.Hash),
			SHA1: obj.Hash,
			Size: obj.Size,
		})
	}
	if err := l.DL.Run(ctx, assetItems, func(p download.Progress) {
		emit(PhaseAssets, p)
	}); err != nil {
		return nil, "", fmt.Errorf("download assets: %w", err)
	}

	return resolved, javaExe, nil
}
