package config

import (
	"fmt"
	"os"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Config holds the startup settings loaded from config.yaml: what the app
// needs before it can open its database and listen. Everything else is edited
// from the admin panel (/admin) and kept in the database: user accounts
// (internal/store/users.go), the library folders and their display names,
// and the options in Settings (settings.go).
type Config struct {
	Port int `yaml:"port"`
	// Listen is the interface to bind to. "localhost" keeps the app private to
	// this machine; "0.0.0.0" exposes it on the LAN (needed for OPDS readers on
	// phones/tablets — create an admin account then, so the UI is behind a login).
	Listen  string `yaml:"listen"`
	DataDir string `yaml:"data_dir"`
	// Legacy holds the keys that moved to the admin panel (Settings), when an
	// older config.yaml still has them; main moves them into the database on
	// the first start and ignores them afterwards.
	Legacy LegacySettings `yaml:",inline"`
}

func defaults() Config {
	return Config{
		Port:    8080,
		Listen:  "localhost",
		DataDir: "./data",
	}
}

// EnvPrefix is the prefix of environment variables that override config.yaml
// (COMICNEST_LISTEN, COMICNEST_PORT, COMICNEST_DATA_DIR) and the admin
// panel's Settings (COMICNEST_COMICVINE_API_KEY, COMICNEST_OPDS_ENABLED,
// COMICNEST_KOSYNC_ENABLED, COMICNEST_PAGE_SIZE, COMICNEST_PANEL_SENSITIVITY,
// … — see Settings.ApplyEnv). COMICNEST_LIBRARY only seeds the first library
// of a fresh install (EnvInitialLibrary). The Docker image uses them to point
// at its volumes.
// EnvInitialLibrary names the variable whose folder becomes the first
// library when the database has none yet and config.yaml names none either
// (the Docker image sets it to /comics). Afterwards libraries are managed
// only in the admin panel and the variable is ignored.
const EnvInitialLibrary = EnvPrefix + "LIBRARY"
const EnvPrefix = "COMICNEST_"

// Load reads the config file at path and applies environment overrides. If
// the file does not exist, a default config (with the overrides baked in) is
// written there and returned, so the user has a file to fill in.
func Load(path string) (Config, error) {
	cfg := defaults()

	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err := cfg.applyEnv(); err != nil {
			return cfg, err
		}
		if werr := Save(path, cfg); werr != nil {
			return cfg, fmt.Errorf("writing default config: %w", werr)
		}
		fmt.Printf("created default config at %s — add your comics folder in the admin panel (/admin → Configuration)\n", path)
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("reading config: %w", err)
	}

	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parsing %s: %w", path, err)
	}
	if err := cfg.applyEnv(); err != nil {
		return cfg, err
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return cfg, fmt.Errorf("invalid port %d in %s", cfg.Port, path)
	}
	if cfg.Listen == "" {
		cfg.Listen = defaults().Listen
	}
	if cfg.DataDir == "" {
		cfg.DataDir = defaults().DataDir
	}
	return cfg, nil
}

// applyEnv overrides fields from COMICNEST_* environment variables (empty
// values are ignored).
func (c *Config) applyEnv() error {
	str := func(key string, dst *string) {
		if v, ok := os.LookupEnv(EnvPrefix + key); ok && v != "" {
			*dst = v
		}
	}
	str("LISTEN", &c.Listen)
	str("DATA_DIR", &c.DataDir)

	if v, ok := os.LookupEnv(EnvPrefix + "PORT"); ok && v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("%sPORT: %q is not a number", EnvPrefix, v)
		}
		c.Port = n
	}
	return nil
}

// Save writes cfg to path as YAML, overwriting whatever is there. Used only
// to create the initial file; the admin panel never writes config.yaml (its
// settings live in the database).
func Save(path string, cfg Config) error {
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
