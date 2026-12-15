package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config holds the startup settings loaded from config.yaml: what the app
// needs before it can open its database and listen. Everything else is edited
// from the admin panel (/admin) and kept in the database: user accounts
// (internal/store/users.go), library display names and the options in
// Settings (settings.go).
type Config struct {
	Port int `yaml:"port"`
	// Listen is the interface to bind to. "localhost" keeps the app private to
	// this machine; "0.0.0.0" exposes it on the LAN (needed for OPDS readers on
	// phones/tablets — create an admin account then, so the UI is behind a login).
	Listen  string `yaml:"listen"`
	Library string `yaml:"library"`
	// Libraries, when non-empty, splits the catalog into multiple independent
	// libraries — one per path — each with its own scan button and stats in
	// the admin panel, and a switcher in the main menu ("all" aggregates
	// every library there). It takes precedence over Library; when empty,
	// Library (if set) is used as the sole library, so existing single-folder
	// configs keep working unchanged. OPDS is unaffected either way: it
	// always serves one combined catalog across every configured library.
	Libraries []string `yaml:"libraries,omitempty"`
	DataDir   string   `yaml:"data_dir"`
	// PanelDetection tunes the reader's Guided View panel detector.
	PanelDetection PanelDetection `yaml:"panel_detection"`
	// Legacy holds the keys that moved to the admin panel (Settings), when an
	// older config.yaml still has them; main moves them into the database on
	// the first start and ignores them afterwards.
	Legacy LegacySettings `yaml:",inline"`
}

// PanelDetection tunes the Guided View panel detector (internal/panels).
// Zero values mean the defaults; changing any of it recomputes cached panel
// layouts as pages are opened.
type PanelDetection struct {
	// Sensitivity is low, normal (default) or high: high splits more
	// aggressively (finds more panels, more false splits on busy art), low
	// only cuts along clean gutters.
	Sensitivity string `yaml:"sensitivity"`
	// GutterTolerance (advanced) is how far, in 0..255 gray levels, a pixel
	// may be from the gutter colour and still count as gutter; 0 = automatic.
	GutterTolerance int `yaml:"gutter_tolerance,omitempty"`
	// MinPanelArea (advanced) is the smallest panel as a fraction of the page
	// area (e.g. 0.01); 0 = the sensitivity's default.
	MinPanelArea float64 `yaml:"min_panel_area,omitempty"`
}

// validate reports out-of-range panel detection settings.
func (p PanelDetection) validate() error {
	switch strings.ToLower(strings.TrimSpace(p.Sensitivity)) {
	case "", "low", "normal", "high":
	default:
		return fmt.Errorf("invalid panel_detection.sensitivity %q (want low, normal or high)", p.Sensitivity)
	}
	if p.GutterTolerance < 0 || p.GutterTolerance > 128 {
		return fmt.Errorf("invalid panel_detection.gutter_tolerance %d (0..128, 0 = automatic)", p.GutterTolerance)
	}
	if p.MinPanelArea < 0 || p.MinPanelArea > 0.5 {
		return fmt.Errorf("invalid panel_detection.min_panel_area %g (0..0.5, 0 = default)", p.MinPanelArea)
	}
	return nil
}

func defaults() Config {
	return Config{
		Port:           8080,
		Listen:         "localhost",
		Library:        "",
		DataDir:        "./data",
		PanelDetection: PanelDetection{Sensitivity: "normal"},
	}
}

// EnvPrefix is the prefix of environment variables that override config.yaml
// (COMICNEST_LISTEN, COMICNEST_PORT, COMICNEST_LIBRARY, COMICNEST_DATA_DIR,
// COMICNEST_PANEL_SENSITIVITY for panel_detection.sensitivity) and the admin
// panel's Settings (COMICNEST_COMICVINE_API_KEY, COMICNEST_OPDS_ENABLED,
// COMICNEST_KOSYNC_ENABLED, COMICNEST_PAGE_SIZE — see Settings.ApplyEnv).
// The Docker image uses them to point at its volumes.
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
		fmt.Printf("created default config at %s — set 'library' to your comics folder\n", path)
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
	if err := cfg.PanelDetection.validate(); err != nil {
		return cfg, fmt.Errorf("%w in %s", err, path)
	}
	cfg.Libraries = cleanLibraries(cfg.Libraries)
	seen := make(map[string]bool, len(cfg.Libraries))
	for _, p := range cfg.Libraries {
		key := strings.ToLower(p)
		if seen[key] {
			return cfg, fmt.Errorf("duplicate path %q in libraries (%s)", p, path)
		}
		seen[key] = true
	}
	return cfg, nil
}

// cleanLibraries trims whitespace and drops blank entries.
func cleanLibraries(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// LibraryPaths returns the configured library roots: Libraries when set,
// otherwise a single-element slice built from Library (or nil when neither
// is configured). Every caller that needs to iterate the app's libraries
// goes through this, so the two config styles are indistinguishable past
// this point.
func (c Config) LibraryPaths() []string {
	if len(c.Libraries) > 0 {
		return c.Libraries
	}
	if c.Library != "" {
		return []string{c.Library}
	}
	return nil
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
	str("LIBRARY", &c.Library)
	str("DATA_DIR", &c.DataDir)
	str("PANEL_SENSITIVITY", &c.PanelDetection.Sensitivity)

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
