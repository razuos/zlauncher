package launch

import (
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"strings"

	"zlauncher/internal/paths"
	"zlauncher/internal/profile"
)

var placeholderRE = regexp.MustCompile(`\$\{([^}]+)\}`)

type Opts struct {
	Root            string // raiz de dados
	InstanceID      string
	GameDir         string
	PlayerName      string
	MemoryMB        int
	ExtraJVMArgs    []string
	LauncherVersion string
}

// BuildCommand constructs the full argv:
// [javaExe, -Xms512m, -Xmx<M>m, extra..., jvm..., mainClass, game...].
func BuildCommand(r *profile.Resolved, javaExe string, o Opts) []string {
	cpParts := make([]string, 0, len(r.Libraries)+1)
	for _, lib := range r.Libraries {
		cpParts = append(cpParts, filepath.Join(o.Root, "libraries", filepath.FromSlash(lib.Path)))
	}
	cpParts = append(cpParts, filepath.Join(o.Root, "versions", r.MCVersion, r.MCVersion+".jar"))

	vars := map[string]string{
		"auth_player_name":  o.PlayerName,
		"version_name":      r.ID,
		"game_directory":    o.GameDir,
		"assets_root":       filepath.Join(o.Root, "assets"),
		"assets_index_name": r.AssetIndex.ID,
		"auth_uuid":         OfflineUUID(o.PlayerName),
		"auth_access_token": "0",
		"clientid":          "",
		"auth_xuid":         "",
		"version_type":      "release",
		"natives_directory": filepath.Join(o.Root, "natives", o.InstanceID),
		"launcher_name":     "zlauncher",
		"launcher_version":  o.LauncherVersion,
		"classpath":         strings.Join(cpParts, paths.ClasspathSep()),
	}

	expand := func(arg string) string {
		return placeholderRE.ReplaceAllStringFunc(arg, func(match string) string {
			key := match[2 : len(match)-1]
			if v, ok := vars[key]; ok {
				return v
			}
			log.Printf("zlauncher: unknown launch placeholder %s", match)
			return ""
		})
	}

	argv := make([]string, 0, 3+len(o.ExtraJVMArgs)+len(r.JVMArgs)+1+len(r.GameArgs))
	argv = append(argv, javaExe, "-Xms512m", fmt.Sprintf("-Xmx%dm", o.MemoryMB))
	argv = append(argv, o.ExtraJVMArgs...)
	for _, a := range r.JVMArgs {
		argv = append(argv, expand(a))
	}
	argv = append(argv, r.MainClass)
	for _, a := range r.GameArgs {
		argv = append(argv, expand(a))
	}
	return argv
}
