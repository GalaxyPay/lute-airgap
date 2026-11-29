package app

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// settings are preferences kept beside the keystore, in the clear: they
// must apply before the passphrase is typed, and hold nothing secret.
type settings struct {
	TextSize string `json:"textSize,omitempty"`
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
