package manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Settings bounds the number of active jobs globally and per source host.
// Decreasing a limit lets already running jobs finish or be paused; it only
// prevents new starts until occupancy falls below the new limit.
type Settings struct {
	MaxConcurrent        int   `json:"max_concurrent"`
	PerHost              int   `json:"per_host"`
	GlobalBandwidthLimit int64 `json:"global_bandwidth_limit"` // bytes per second; zero is unlimited
}

func DefaultSettings() Settings { return Settings{MaxConcurrent: 4, PerHost: 2} }

func (s Settings) validate() error {
	if s.MaxConcurrent < 1 || s.MaxConcurrent > 16 {
		return errors.New("max_concurrent must be between 1 and 16")
	}
	if s.PerHost < 1 || s.PerHost > s.MaxConcurrent {
		return errors.New("per_host must be between 1 and max_concurrent")
	}
	if s.GlobalBandwidthLimit < 0 {
		return errors.New("global_bandwidth_limit must be non-negative bytes per second")
	}
	return nil
}

func (m *Manager) GetSettings() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings
}

func (m *Manager) SetSettings(settings Settings) error {
	if err := settings.validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.settings
	m.settings = settings
	if err := m.saveSettingsLocked(); err != nil {
		m.settings = old
		return err
	}
	_ = m.globalLimiter.SetRate(settings.GlobalBandwidthLimit)
	m.signal()
	return nil
}

func (m *Manager) loadSettings() error {
	data, err := os.ReadFile(m.settingsPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	if err := settings.validate(); err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	m.settings = settings
	_ = m.globalLimiter.SetRate(settings.GlobalBandwidthLimit)
	return nil
}

func (m *Manager) saveSettingsLocked() error {
	data, err := json.MarshalIndent(m.settings, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.settingsPath), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), m.settingsPath)
}
