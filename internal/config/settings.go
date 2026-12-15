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
}

// Setting keys, as stored in the database and as the suffix of their
// environment variable.
const (
	KeyComicVineAPIKey = "comicvine_api_key"
	KeyOPDSEnabled     = "opds_enabled"
	KeyKosyncEnabled   = "kosync_enabled"
	KeyPageSize        = "page_size"
)

// SettingKeys lists every setting key.
var SettingKeys = []string{KeyComicVineAPIKey, KeyOPDSEnabled, KeyKosyncEnabled, KeyPageSize}

// DefaultPageSize is the page size when none was set.
const DefaultPageSize = 60

// DefaultSettings are the values of keys that were never set.
func DefaultSettings() Settings {
	return Settings{PageSize: DefaultPageSize}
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
	}
}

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
}

// Values returns the keys present in the file, encoded like Settings.Map.
func (l LegacySettings) Values() map[string]string {
	out := map[string]string{}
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
