package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

const appVersion = "1.1.0"

// Settings are remembered between runs in settings.json next to the exe.
type Settings struct {
	Roots      []string `json:"roots"`
	Recursive  bool     `json:"recursive"`
	Overwrite  bool     `json:"overwrite"`
	Backup     bool     `json:"backup"`
	SkipSeen   bool     `json:"skip_unchanged"`
	Servers    []string `json:"servers"`
	LastServer string   `json:"last_server"`
	W          int      `json:"width"`
	H          int      `json:"height"`
	Maximized  bool     `json:"maximized"`
}

func defaultSettings() *Settings {
	return &Settings{Recursive: true, Overwrite: true, Backup: false, SkipSeen: true}
}

var (
	dataDirOnce sync.Once
	dataDirPath string
)

// legacyDir is where v0.2 kept its settings (%APPDATA%\SRT Cleaner).
func legacyDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "SRT Cleaner")
}

// dataDir is where settings and logs live. The app is portable: everything
// stays next to the exe. Only when that folder is read-only (Program Files,
// a write-protected share) does it fall back to %APPDATA%\SRT Cleaner.
func dataDir() string {
	dataDirOnce.Do(func() {
		if exe, err := os.Executable(); err == nil {
			dir := filepath.Dir(exe)
			if f, err := os.CreateTemp(dir, ".srtclean-write-test-*"); err == nil {
				f.Close()
				os.Remove(f.Name())
				dataDirPath = dir
				return
			}
		}
		dataDirPath = legacyDir()
		if dataDirPath == "" {
			dataDirPath = "."
		}
	})
	return dataDirPath
}

func settingsPath() string { return filepath.Join(dataDir(), "settings.json") }

// loadSettings reads settings.json. A missing or damaged file gives the
// defaults. A new copy with no settings of its own takes the servers, options
// and window size from a v0.2 install in %APPDATA%, but not the folder list:
// a fresh copy must never open with someone's library already lined up.
func loadSettings() *Settings {
	candidates := []string{settingsPath()}
	if l := legacyDir(); l != "" && l != dataDir() {
		candidates = append(candidates, filepath.Join(l, "settings.json"))
	}
	for i, p := range candidates {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		s := defaultSettings()
		if json.Unmarshal(b, s) != nil {
			return defaultSettings()
		}
		if i > 0 {
			s.Roots = nil
		}
		return s
	}
	return defaultSettings()
}

// save writes settings.json through a temp file, so a crash or a second
// writer never leaves a half-written file behind.
func (s *Settings) save() error {
	p := settingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Settings) rememberServer(name string) {
	s.LastServer = name
	out := []string{name}
	for _, v := range s.Servers {
		if !equalFold(v, name) && len(out) < 10 {
			out = append(out, v)
		}
	}
	s.Servers = out
}
