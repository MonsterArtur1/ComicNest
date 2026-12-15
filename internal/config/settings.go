package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Settings are the options edited from the admin panel (/admin →
// Configuration). They live in the database (table settings), not in
// config.yaml, and every change applies at once, without a restart. A
// COMICNEST_<KEY> environment variable (the key upper-cased) still wins over
// the stored value, e.g. COMICNEST_COMICVINE_API_KEY.
type Settings struct {
	// ComicVineAPIKey enables ComicVine matching/scraping; "" disables it.
	ComicVineAPIKey string
	// OPDSEnabled serves the OPDS catalog under /opds (HTTP Basic auth with
	// the user accounts).
	OPDSEnabled bool
	// KosyncEnabled serves the KOReader progress-sync API under /kosync.
	KosyncEnabled bool
	// PageSize is the number of series tiles per library page; 0 = no
	// pagination.
	PageSize int

	// Guided View panel detector (internal/panels); changing any of these
	// recomputes cached panel layouts as pages are opened.
	//
	// PanelSensitivity is low, normal (default) or high: high splits more
	// aggressively (finds more panels, more false splits on busy art), low
	// only cuts along clean gutters.
	PanelSensitivity string
	// PanelGutterTolerance (advanced) is how far, in 0..128 gray levels, a
	// pixel may be from the gutter colour and still count as gutter;
	// 0 = automatic.
	PanelGutterTolerance int
	// PanelMinArea (advanced) is the smallest panel as a fraction of the
	// page area (0..0.5, e.g. 0.01); 0 = the sensitivity's default.
	PanelMinArea float64

	// ScanIntervalHours is how often every library is scanned automatically,
	// counted from the last scan (manual ones too); 0 = never.
	ScanIntervalHours int
	// ReleaseCheckIntervalHours is how often ComicVine is asked for new
	// issues of followed series, counted from the last successful check;
	// 0 = only when an admin clicks the button.
	ReleaseCheckIntervalHours int
}

// Setting keys, as stored in the database and as the suffix of their
// environment variable.
const (
	KeyComicVineAPIKey = "comicvine_api_key"
	KeyOPDSEnabled     = "opds_enabled"
	KeyKosyncEnabled   = "kosync_enabled"
	KeyPageSize        = "page_size"

	KeyPanelSensitivity     = "panel_sensitivity"
	KeyPanelGutterTolerance = "panel_gutter_tolerance"
	KeyPanelMinArea         = "panel_min_area"

	KeyScanIntervalHours         = "scan_interval_hours"
	KeyReleaseCheckIntervalHours = "release_check_interval_hours"
)

// SettingKeys lists every setting key.
var SettingKeys = []string{KeyComicVineAPIKey, KeyOPDSEnabled, KeyKosyncEnabled, KeyPageSize,
	KeyPanelSensitivity, KeyPanelGutterTolerance, KeyPanelMinArea,
	KeyScanIntervalHours, KeyReleaseCheckIntervalHours}

// PanelSensitivities are the accepted PanelSensitivity values.
var PanelSensitivities = []string{"low", "normal", "high"}

// DefaultPageSize is the page size when none was set.
const DefaultPageSize = 60

// Default schedule: a scan every 6 hours, a new-issues check once a day.
const (
	DefaultScanIntervalHours         = 6
	DefaultReleaseCheckIntervalHours = 24
	// MaxIntervalHours caps both intervals (a year).
	MaxIntervalHours = 8760
)

// DefaultSettings are the values of keys that were never set.
func DefaultSettings() Settings {
	return Settings{
		PageSize:                  DefaultPageSize,
		PanelSensitivity:          "normal",
		ScanIntervalHours:         DefaultScanIntervalHours,
		ReleaseCheckIntervalHours: DefaultReleaseCheckIntervalHours,
	}
}

// SettingsFromMap builds Settings from stored key/value text over the
// defaults; a value that does not parse keeps the default.
func SettingsFromMap(m map[string]string) Settings {
	s := DefaultSettings()
	for k, v := range m {
		_ = s.set(k, v) // stored values were validated when saved
	}
	return s
}

// Map encodes every setting as key/value text for storage.
func (s Settings) Map() map[string]string {
	return map[string]string{
		KeyComicVineAPIKey: s.ComicVineAPIKey,
		KeyOPDSEnabled:     strconv.FormatBool(s.OPDSEnabled),
		KeyKosyncEnabled:   strconv.FormatBool(s.KosyncEnabled),
		KeyPageSize:        strconv.Itoa(s.PageSize),

		KeyPanelSensitivity:     s.PanelSensitivity,
		KeyPanelGutterTolerance: strconv.Itoa(s.PanelGutterTolerance),
		KeyPanelMinArea:         strconv.FormatFloat(s.PanelMinArea, 'g', -1, 64),

		KeyScanIntervalHours:         strconv.Itoa(s.ScanIntervalHours),
		KeyReleaseCheckIntervalHours: strconv.Itoa(s.ReleaseCheckIntervalHours),
	}
}

// Set parses and validates one value into its field (the admin form and the
// environment use it); unknown keys are ignored. On error the field is left
// unchanged.
func (s *Settings) Set(key, value string) error { return s.set(key, value) }

// set parses one value into its field; unknown keys are ignored.
func (s *Settings) set(key, value string) error {
	switch key {
	case KeyComicVineAPIKey:
		s.ComicVineAPIKey = strings.TrimSpace(value)
	case KeyOPDSEnabled, KeyKosyncEnabled:
		b, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("%q is not a boolean", value)
		}
		if key == KeyOPDSEnabled {
			s.OPDSEnabled = b
		} else {
			s.KosyncEnabled = b
		}
	case KeyPageSize:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 {
			return fmt.Errorf("%q is not a non-negative number", value)
		}
		s.PageSize = n
	case KeyPanelSensitivity:
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "" {
			v = "normal"
		}
		if v != "low" && v != "normal" && v != "high" {
			return fmt.Errorf("%q is not a sensitivity (low, normal or high)", value)
		}
		s.PanelSensitivity = v
	case KeyPanelGutterTolerance:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 || n > 128 {
			return fmt.Errorf("%q is not a gutter tolerance (0..128, 0 = automatic)", value)
		}
		s.PanelGutterTolerance = n
	case KeyPanelMinArea:
		f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || f < 0 || f > 0.5 {
			return fmt.Errorf("%q is not a minimum panel area (0..0.5, 0 = default)", value)
		}
		s.PanelMinArea = f
	case KeyScanIntervalHours, KeyReleaseCheckIntervalHours:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 || n > MaxIntervalHours {
			return fmt.Errorf("%q is not a number of hours (0..%d, 0 = off)", value, MaxIntervalHours)
		}
		if key == KeyScanIntervalHours {
			s.ScanIntervalHours = n
		} else {
			s.ReleaseCheckIntervalHours = n
		}
	}
	return nil
}

// SettingEnvVar is the environment variable that overrides a setting.
func SettingEnvVar(key string) string {
	return EnvPrefix + strings.ToUpper(key)
}

// SettingEnvPinned reports whether a setting is overridden by its
// environment variable (set and non-empty), so editing it in the admin panel
// has no effect.
func SettingEnvPinned(key string) bool {
	v, ok := os.LookupEnv(SettingEnvVar(key))
	return ok && v != ""
}

// ApplyEnv overrides settings from their COMICNEST_* environment variables
// (empty values are ignored).
func (s *Settings) ApplyEnv() error {
	for _, k := range SettingKeys {
		v, ok := os.LookupEnv(SettingEnvVar(k))
		if !ok || v == "" {
			continue
		}
		if err := s.set(k, v); err != nil {
			return fmt.Errorf("%s: %w", SettingEnvVar(k), err)
		}
	}
	return nil
}

// LegacySettings are the setting keys older versions read from config.yaml.
// They are parsed only so the first start of a newer version can move them
// into the database (nil = absent from the file); they are never written.
type LegacySettings struct {
	ComicVineAPIKey *string `yaml:"comicvine_api_key,omitempty"`
	OPDSEnabled     *bool   `yaml:"opds_enabled,omitempty"`
	KosyncEnabled   *bool   `yaml:"kosync_enabled,omitempty"`
	PageSize        *int    `yaml:"page_size,omitempty"`
	// PanelDetection was the panel_detection section.
	PanelDetection *LegacyPanelDetection `yaml:"panel_detection,omitempty"`
	// Library and Libraries were the library roots (Libraries, when set,
	// took precedence); they now live in the database's libraries table.
	Library   *string  `yaml:"library,omitempty"`
	Libraries []string `yaml:"libraries,omitempty"`
}

// HasLibraries reports whether the file still has library or libraries.
func (l LegacySettings) HasLibraries() bool {
	return l.Library != nil || l.Libraries != nil
}

// LibraryPaths returns the library roots the file configured, the way older
// versions read them: libraries when non-empty, else library; blank entries
// and case-insensitive duplicates dropped.
func (l LegacySettings) LibraryPaths() []string {
	raw := l.Libraries
	if len(raw) == 0 && l.Library != nil {
		raw = []string{*l.Library}
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "" || seen[strings.ToLower(p)] {
			continue
		}
		seen[strings.ToLower(p)] = true
		out = append(out, p)
	}
	return out
}

// LegacyPanelDetection is the former panel_detection section of config.yaml.
type LegacyPanelDetection struct {
	Sensitivity     *string  `yaml:"sensitivity,omitempty"`
	GutterTolerance *int     `yaml:"gutter_tolerance,omitempty"`
	MinPanelArea    *float64 `yaml:"min_panel_area,omitempty"`
}

// Values returns the keys present in the file, encoded like Settings.Map;
// a value that would not be accepted is left out.
func (l LegacySettings) Values() map[string]string {
	out := map[string]string{}
	add := func(key, value string) {
		var probe Settings
		if probe.set(key, value) == nil {
			out[key] = value
		}
	}
	if p := l.PanelDetection; p != nil {
		if p.Sensitivity != nil {
			add(KeyPanelSensitivity, *p.Sensitivity)
		}
		if p.GutterTolerance != nil {
			add(KeyPanelGutterTolerance, strconv.Itoa(*p.GutterTolerance))
		}
		if p.MinPanelArea != nil {
			add(KeyPanelMinArea, strconv.FormatFloat(*p.MinPanelArea, 'g', -1, 64))
		}
	}
	if l.ComicVineAPIKey != nil {
		out[KeyComicVineAPIKey] = strings.TrimSpace(*l.ComicVineAPIKey)
	}
	if l.OPDSEnabled != nil {
		out[KeyOPDSEnabled] = strconv.FormatBool(*l.OPDSEnabled)
	}
	if l.KosyncEnabled != nil {
		out[KeyKosyncEnabled] = strconv.FormatBool(*l.KosyncEnabled)
	}
	if l.PageSize != nil && *l.PageSize >= 0 {
		out[KeyPageSize] = strconv.Itoa(*l.PageSize)
	}
	return out
}
