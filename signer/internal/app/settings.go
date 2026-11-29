package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// settings are preferences kept beside the keystore, in the clear: they
// must apply before the passphrase is typed, and hold nothing secret.
type settings struct {
	TextSize string `json:"textSize,omitempty"`
	// AutoLock names one of autoLocks; "" or an unknown name is the default.
	AutoLock string `json:"autoLock,omitempty"`
}

const settingsFile = "settings.json"

// loadSettings never fails: a missing or damaged file means defaults.
func loadSettings(dir string) settings {
	var s settings
	if raw, err := os.ReadFile(filepath.Join(dir, settingsFile)); err == nil && len(raw) < 4096 {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func saveSettings(dir string, s settings) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, settingsFile+".tmp")
	if err := writeDurable(tmp, raw); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, settingsFile))
}

// autoLock is a choice of how long the session waits for a key before
// locking. After is zero when it never locks by itself.
type autoLock struct {
	Name  string
	Label string
	After time.Duration
}

// autoLocks are the choices; the first is the default.
var autoLocks = []autoLock{
	{Name: "5m", Label: "5 minutes", After: 5 * time.Minute},
	{Name: "10m", Label: "10 minutes", After: 10 * time.Minute},
	{Name: "30m", Label: "30 minutes", After: 30 * time.Minute},
	{Name: "off", Label: "Disabled"},
}

// findAutoLock returns the choice called name, or the default.
func findAutoLock(name string) autoLock {
	for _, c := range autoLocks {
		if c.Name == name {
			return c
		}
	}
	return autoLocks[0]
}
