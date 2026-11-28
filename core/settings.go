package core

import (
	"encoding/json"
	"os"
	"sync"
)

type LauncherSettings struct {
	// ID of the network interface chosen in the UI.
	NicID *string `json:"nicId"`
	// Whether to check GitHub for a newer kernel on boot.
	AutoUpdateCore bool `json:"autoUpdateCore"`
	// Last kernel version the update banner was shown for.
	LastSeenLatestVersion *string `json:"lastSeenLatestVersion"`
}

func defaultSettings() LauncherSettings {
	return LauncherSettings{
		NicID:                 nil,
		AutoUpdateCore:        true,
		LastSeenLatestVersion: nil,
	}
}

type Settings struct {
	mu   sync.RWMutex
	file string
	data LauncherSettings
}

func NewSettings(file string) *Settings {
	s := &Settings{file: file, data: defaultSettings()}
	s.load()
	return s
}

func (s *Settings) load() {
	raw, err := os.ReadFile(s.file)
	if err != nil {
		return // first run or unreadable file -> keep defaults
	}
	data := defaultSettings()
	if err := json.Unmarshal(raw, &data); err != nil {
		return // corrupted file -> keep defaults
	}
	s.data = data
}

func (s *Settings) saveLocked() error {
	data, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.file, data, 0o644)
}

func (s *Settings) Snapshot() LauncherSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data
}

func (s *Settings) SetNicID(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.NicID = &id
	return s.saveLocked()
}

func (s *Settings) SetAutoUpdateCore(value bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.AutoUpdateCore = value
	return s.saveLocked()
}

func (s *Settings) SetLastSeenLatestVersion(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.LastSeenLatestVersion = &version
	return s.saveLocked()
}
