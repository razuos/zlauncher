package meta

import (
	"encoding/json"
	"fmt"
)

type OSRule struct {
	Name    string `json:"name,omitempty"`
	Arch    string `json:"arch,omitempty"`
	Version string `json:"version,omitempty"`
}

type Rule struct {
	Action   string          `json:"action"`
	OS       *OSRule         `json:"os,omitempty"`
	Features map[string]bool `json:"features,omitempty"`
}

type Artifact struct {
	Path string `json:"path,omitempty"`
	SHA1 string `json:"sha1,omitempty"`
	URL  string `json:"url,omitempty"`
	Size int64  `json:"size,omitempty"`
}

type LibraryDownloads struct {
	Artifact *Artifact `json:"artifact,omitempty"`
}

type Library struct {
	Name      string            `json:"name"`
	URL       string            `json:"url,omitempty"`
	SHA1      string            `json:"sha1,omitempty"`
	Size      int64             `json:"size,omitempty"`
	Downloads *LibraryDownloads `json:"downloads,omitempty"`
	Rules     []Rule            `json:"rules,omitempty"`
}

// Argument represents an entry in arguments.game or arguments.jvm,
// which in JSON is either a plain string or an object {rules, value}
// where value is a string or []string.
type Argument struct {
	Rules  []Rule   `json:"rules,omitempty"`
	Values []string `json:"value"`
}

func (a *Argument) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		a.Rules = nil
		a.Values = []string{s}
		return nil
	}

	var obj struct {
		Rules []Rule          `json:"rules"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	a.Rules = obj.Rules

	var single string
	if err := json.Unmarshal(obj.Value, &single); err == nil {
		a.Values = []string{single}
		return nil
	}
	var multi []string
	if err := json.Unmarshal(obj.Value, &multi); err != nil {
		return fmt.Errorf("argument value must be string or []string: %w", err)
	}
	a.Values = multi
	return nil
}

type Arguments struct {
	Game []Argument `json:"game,omitempty"`
	JVM  []Argument `json:"jvm,omitempty"`
}

type JavaVersion struct {
	Component    string `json:"component"`
	MajorVersion int    `json:"majorVersion"`
}

type AssetIndex struct {
	ID        string `json:"id"`
	SHA1      string `json:"sha1"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	TotalSize int64  `json:"totalSize"`
}

type VersionDownloads struct {
	Client Artifact `json:"client"`
}

type VersionJSON struct {
	ID           string           `json:"id"`
	MainClass    string           `json:"mainClass"`
	Type         string           `json:"type"`
	InheritsFrom string           `json:"inheritsFrom,omitempty"`
	JavaVersion  JavaVersion      `json:"javaVersion"`
	AssetIndex   AssetIndex       `json:"assetIndex"`
	Downloads    VersionDownloads `json:"downloads"`
	Libraries    []Library        `json:"libraries"`
	Arguments    Arguments        `json:"arguments"`
}

// ParseVersion parses a Mojang version JSON or a loader profile JSON.
func ParseVersion(b []byte) (*VersionJSON, error) {
	var v VersionJSON
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return &v, nil
}
