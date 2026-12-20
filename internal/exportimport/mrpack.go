package exportimport

import (
	"zlauncher/internal/i18n"
)

// MrpackIndex is the modrinth.index.json at the root of a .mrpack (spec 9.2).
type MrpackIndex struct {
	FormatVersion int               `json:"formatVersion"`
	Game          string            `json:"game"`
	VersionID     string            `json:"versionId"`
	Name          string            `json:"name"`
	Summary       string            `json:"summary,omitempty"`
	Files         []MrpackFile      `json:"files"`
	Dependencies  map[string]string `json:"dependencies"`
}

type MrpackFile struct {
	Path      string            `json:"path"`
	Hashes    map[string]string `json:"hashes"`
	Env       *MrpackEnv        `json:"env,omitempty"`
	Downloads []string          `json:"downloads"`
	FileSize  int64             `json:"fileSize"`
}

type MrpackEnv struct {
	Client string `json:"client"`
	Server string `json:"server"`
}

// ErrOffline means the export needs Modrinth to identify mods and the request could not reach it.
var ErrOffline = i18n.Error("Exportar como modpack precisa de internet. Use o export completo.")
