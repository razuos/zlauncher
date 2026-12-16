package instance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Settings struct {
	PlayerName      string `json:"playerName"`
	DefaultMemoryMB int    `json:"defaultMemoryMB"`
}

func LoadSettings(root string) (*Settings, error) {
	data, err := os.ReadFile(filepath.Join(root, "settings.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Settings{
				DefaultMemoryMB: DefaultMemoryMB(TotalRAMMB()),
			}, nil
		}
		return nil, err
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.DefaultMemoryMB <= 0 {
		s.DefaultMemoryMB = DefaultMemoryMB(TotalRAMMB())
	}
	return &s, nil
}

func SaveSettings(root string, s *Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(filepath.Join(root, "settings.json"), data)
}

func ValidPlayerName(n string) bool {
	if len(n) < 3 || len(n) > 16 {
		return false
	}
	for i := range len(n) {
		c := n[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

func DefaultMemoryMB(totalMB int) int {
	m := totalMB / 4
	if m < 2048 {
		m = 2048
	} else if m > 6144 {
		m = 6144
	}
	return (m / 512) * 512
}

func MaxMemoryMB(totalMB int) int {
	m := totalMB - 2048
	if m < 2048 {
		return 2048
	}
	return m
}
