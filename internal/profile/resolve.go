package profile

import (
	"errors"
	"fmt"
	"strings"

	"zlauncher/internal/meta"
	"zlauncher/internal/paths"
)

type Lib struct {
	Key  string
	Path string // relative to <root>/libraries
	URL  string
	SHA1 string
	Size int64
}

type Resolved struct {
	ID, MainClass string
	MCVersion     string
	Libraries     []Lib
	JVMArgs       []string // expanded by rules, still containing placeholders
	GameArgs      []string // expanded by rules, still containing placeholders
	JavaComponent string
	JavaMajor     int
	AssetIndex    meta.AssetIndex
	Client        meta.Artifact
}

// Resolve merges a vanilla version JSON and an optional loader profile JSON for env.
func Resolve(vanilla *meta.VersionJSON, loader *meta.VersionJSON, env Env) (*Resolved, error) {
	if vanilla == nil {
		return nil, errors.New("vanilla version is nil")
	}
	if loader != nil && loader.InheritsFrom != vanilla.ID {
		return nil, fmt.Errorf("loader profile inheritsFrom %q does not match vanilla version %q", loader.InheritsFrom, vanilla.ID)
	}

	res := &Resolved{
		ID:            vanilla.ID,
		MainClass:     vanilla.MainClass,
		MCVersion:     vanilla.ID,
		JavaComponent: vanilla.JavaVersion.Component,
		JavaMajor:     vanilla.JavaVersion.MajorVersion,
		AssetIndex:    vanilla.AssetIndex,
		Client:        vanilla.Downloads.Client,
	}

	if loader != nil {
		if loader.ID != "" {
			res.ID = loader.ID
		}
		if loader.MainClass != "" {
			res.MainClass = loader.MainClass
		}
	}

	seen := make(map[string]bool)
	addLibs := func(libs []meta.Library) error {
		for _, ml := range libs {
			if !Allowed(ml.Rules, env) {
				continue
			}
			key, classifier, err := libKeyAndClassifier(ml.Name)
			if err != nil {
				return err
			}
			if isExcludedArchClassifier(classifier) {
				continue
			}
			if seen[key] {
				continue
			}
			lib, err := resolveLib(key, ml)
			if err != nil {
				return err
			}
			seen[key] = true
			res.Libraries = append(res.Libraries, lib)
		}
		return nil
	}

	if loader != nil {
		if err := addLibs(loader.Libraries); err != nil {
			return nil, err
		}
	}
	if err := addLibs(vanilla.Libraries); err != nil {
		return nil, err
	}

	res.JVMArgs = expandArgs(vanilla.Arguments.JVM, env)
	res.GameArgs = expandArgs(vanilla.Arguments.Game, env)
	if loader != nil {
		res.JVMArgs = append(res.JVMArgs, expandArgs(loader.Arguments.JVM, env)...)
		res.GameArgs = append(res.GameArgs, expandArgs(loader.Arguments.Game, env)...)
	}

	return res, nil
}

func libKeyAndClassifier(name string) (key, classifier string, err error) {
	parts := strings.Split(name, ":")
	if len(parts) < 3 || len(parts) > 4 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", fmt.Errorf("invalid library coordinate %q", name)
	}
	key = parts[0] + ":" + parts[1]
	if len(parts) == 4 && parts[3] != "" {
		classifier = parts[3]
		key += ":" + classifier
	}
	return key, classifier, nil
}

func isExcludedArchClassifier(classifier string) bool {
	return strings.HasSuffix(classifier, "-arm64") ||
		strings.HasSuffix(classifier, "-arm32") ||
		strings.HasSuffix(classifier, "-x86")
}

func resolveLib(key string, ml meta.Library) (Lib, error) {
	if ml.Downloads != nil && ml.Downloads.Artifact != nil {
		art := ml.Downloads.Artifact
		return Lib{
			Key:  key,
			Path: art.Path,
			URL:  art.URL,
			SHA1: art.SHA1,
			Size: art.Size,
		}, nil
	}

	p, err := paths.MavenPath(ml.Name)
	if err != nil {
		return Lib{}, err
	}
	u, err := paths.MavenURL(ml.URL, ml.Name)
	if err != nil {
		return Lib{}, err
	}
	return Lib{
		Key:  key,
		Path: p,
		URL:  u,
		SHA1: ml.SHA1,
		Size: ml.Size,
	}, nil
}

func expandArgs(args []meta.Argument, env Env) []string {
	var out []string
	for _, a := range args {
		if Allowed(a.Rules, env) {
			out = append(out, a.Values...)
		}
	}
	return out
}
