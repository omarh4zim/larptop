package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Config is what the user picks (~/.config/larptop/config.json).
type Config struct {
	Theme       string `json:"theme,omitempty"`
	Intro       *bool  `json:"intro,omitempty"`
	Bell        *bool  `json:"bell,omitempty"`
	Calm        bool   `json:"calm,omitempty"`
	Color       string `json:"color,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
	TZLabel     string `json:"timezone_label,omitempty"`
	Screensaver int    `json:"screensaver_minutes,omitempty"`
}

func (c *Config) IntroOn() bool { return c.Intro == nil || *c.Intro }
func (c *Config) BellOn() bool  { return c.Bell == nil || *c.Bell }

// State is what larptop remembers by itself (~/.local/state/larptop/state.json).
type State struct {
	KnownPorts []string  `json:"known_ports"`
	FirstRun   time.Time `json:"first_run"`
	Runs       int       `json:"runs"`
}

func configPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "larptop", "config.json")
}

func statePath() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "larptop", "state.json")
}

func loadJSON(path string, v any) {
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, v)
	}
}

func saveJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func LoadConfig() *Config {
	c := &Config{}
	loadJSON(configPath(), c)
	return c
}

func (c *Config) Save() error { return saveJSON(configPath(), c) }

func LoadState() *State {
	s := &State{}
	loadJSON(statePath(), s)
	if s.FirstRun.IsZero() {
		s.FirstRun = time.Now()
	}
	return s
}

func (s *State) Save() error {
	sort.Strings(s.KnownPorts)
	return saveJSON(statePath(), s)
}
