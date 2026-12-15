package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, yaml string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

// Keys that moved to the admin panel are only read as Legacy (so the first
// start can move them into the database) and never written back.
func TestLegacySettings(t *testing.T) {
	cfg, err := load(t, "port: 8080\n")
	if err != nil {
		t.Fatal(err)
	}
	if v := cfg.Legacy.Values(); len(v) != 0 {
		t.Errorf("no legacy keys in the file, got %v", v)
	}
	cfg, err = load(t, "comicvine_api_key: k\nopds_enabled: true\nkosync_enabled: false\npage_size: 24\n")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{KeyComicVineAPIKey: "k", KeyOPDSEnabled: "true", KeyKosyncEnabled: "false", KeyPageSize: "24"}
	got := cfg.Legacy.Values()
	if len(got) != len(want) {
		t.Fatalf("legacy values = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("legacy %s = %q, want %q", k, got[k], v)
		}
	}

	// A created default file has none of them.
	path := filepath.Join(t.TempDir(), "config.yaml")
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	for _, k := range SettingKeys {
		if strings.Contains(string(raw), k) {
			t.Errorf("created config has %q:\n%s", k, raw)
		}
	}
}

func TestSettings(t *testing.T) {
	if d := SettingsFromMap(nil); d != DefaultSettings() || d.PageSize != DefaultPageSize || d.OPDSEnabled {
		t.Errorf("defaults = %+v", d)
	}
	in := Settings{ComicVineAPIKey: "k", OPDSEnabled: true, KosyncEnabled: true, PageSize: 0, PanelSensitivity: "high"}
	if out := SettingsFromMap(in.Map()); out != in {
		t.Errorf("round trip = %+v, want %+v", out, in)
	}
	if s := SettingsFromMap(map[string]string{KeyPageSize: "-3", KeyOPDSEnabled: "maybe"}); s != DefaultSettings() {
		t.Errorf("bad stored values should keep the defaults: %+v", s)
	}

	t.Setenv("COMICNEST_PAGE_SIZE", "12")
	t.Setenv("COMICNEST_OPDS_ENABLED", "true")
	t.Setenv("COMICNEST_COMICVINE_API_KEY", "k-from-env")
	s := DefaultSettings()
	if err := s.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if s.PageSize != 12 || !s.OPDSEnabled || s.ComicVineAPIKey != "k-from-env" || s.KosyncEnabled {
		t.Errorf("env overrides not applied: %+v", s)
	}
	if !SettingEnvPinned(KeyPageSize) || SettingEnvPinned(KeyKosyncEnabled) {
		t.Error("SettingEnvPinned wrong")
	}
	t.Setenv("COMICNEST_OPDS_ENABLED", "maybe")
	if err := s.ApplyEnv(); err == nil {
		t.Error("non-boolean COMICNEST_OPDS_ENABLED should be an error")
	}
	t.Setenv("COMICNEST_OPDS_ENABLED", "")
	t.Setenv("COMICNEST_PAGE_SIZE", "-1")
	if err := s.ApplyEnv(); err == nil {
		t.Error("negative COMICNEST_PAGE_SIZE should be an error")
	}
}

func TestDefaultListen(t *testing.T) {
	cfg, err := load(t, "port: 8080\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(cfg.Listen, "localhost") {
		t.Errorf("default listen = %q", cfg.Listen)
	}
}

// The former panel_detection section is read only as Legacy; values are
// validated like the admin panel's (an invalid one is left out).
func TestPanelDetectionSettings(t *testing.T) {
	if d := DefaultSettings(); d.PanelSensitivity != "normal" || d.PanelGutterTolerance != 0 || d.PanelMinArea != 0 {
		t.Errorf("panel defaults = %+v", d)
	}
	cfg, err := load(t, "panel_detection:\n  sensitivity: high\n  gutter_tolerance: 30\n  min_panel_area: 0.02\n")
	if err != nil {
		t.Fatal(err)
	}
	got := SettingsFromMap(cfg.Legacy.Values())
	if got.PanelSensitivity != "high" || got.PanelGutterTolerance != 30 || got.PanelMinArea != 0.02 {
		t.Errorf("legacy panel_detection not read: %+v", got)
	}
	cfg, err = load(t, "panel_detection:\n  sensitivity: extreme\n  gutter_tolerance: -1\n  min_panel_area: 0.9\n")
	if err != nil {
		t.Fatalf("an invalid legacy section must not stop the startup: %v", err)
	}
	if v := cfg.Legacy.Values(); len(v) != 0 {
		t.Errorf("invalid legacy values should be left out: %v", v)
	}

	var s Settings
	for _, bad := range [][2]string{
		{KeyPanelSensitivity, "extreme"}, {KeyPanelGutterTolerance, "129"}, {KeyPanelGutterTolerance, "-1"},
		{KeyPanelMinArea, "0.9"}, {KeyPanelMinArea, "x"},
	} {
		if err := s.Set(bad[0], bad[1]); err == nil {
			t.Errorf("Set(%s, %q): want an error", bad[0], bad[1])
		}
	}
	if err := s.Set(KeyPanelSensitivity, " High "); err != nil || s.PanelSensitivity != "high" {
		t.Errorf("sensitivity should be case-insensitive: %q, %v", s.PanelSensitivity, err)
	}
	if err := s.Set(KeyPanelSensitivity, ""); err != nil || s.PanelSensitivity != "normal" {
		t.Errorf("empty sensitivity = normal: %q, %v", s.PanelSensitivity, err)
	}
	in := Settings{PageSize: 1, PanelSensitivity: "low", PanelGutterTolerance: 12, PanelMinArea: 0.015}
	if out := SettingsFromMap(in.Map()); out != in {
		t.Errorf("round trip = %+v, want %+v", out, in)
	}

	t.Setenv("COMICNEST_PANEL_SENSITIVITY", "low")
	t.Setenv("COMICNEST_PANEL_MIN_AREA", "0.03")
	e := DefaultSettings()
	if err := e.ApplyEnv(); err != nil || e.PanelSensitivity != "low" || e.PanelMinArea != 0.03 {
		t.Errorf("panel env overrides: %+v, %v", e, err)
	}
}

func TestLibraryPaths(t *testing.T) {
	cfg, err := load(t, "library: /comics\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.LibraryPaths(); len(got) != 1 || got[0] != "/comics" {
		t.Errorf("LibraryPaths() with only `library` set = %v", got)
	}

	cfg, err = load(t, "library: /ignored\nlibraries:\n  - /a\n  - /b\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.LibraryPaths(); len(got) != 2 || got[0] != "/a" || got[1] != "/b" {
		t.Errorf("LibraryPaths() with `libraries` set = %v, want [/a /b]", got)
	}

	cfg, err = load(t, "port: 8080\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.LibraryPaths(); got != nil {
		t.Errorf("LibraryPaths() with nothing set = %v, want nil", got)
	}

	if _, err := load(t, "libraries:\n  - /a\n  - /A\n"); err == nil {
		t.Error("duplicate library paths (case-insensitive) should be a config error")
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("COMICNEST_LISTEN", "0.0.0.0")
	t.Setenv("COMICNEST_LIBRARY", "/comics")
	t.Setenv("COMICNEST_DATA_DIR", "/data")
	t.Setenv("COMICNEST_PORT", "9090")
	t.Setenv("COMICNEST_COMICVINE_API_KEY", "k-from-env")

	// Existing file: env wins over file values.
	cfg, err := load(t, "port: 8080\nlisten: localhost\nlibrary: D:/x\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "0.0.0.0" || cfg.Library != "/comics" || cfg.DataDir != "/data" || cfg.Port != 9090 {
		t.Errorf("env overrides not applied: %+v", cfg)
	}

	// Missing file: defaults + env are written to disk, so the created file
	// already points at the right places.
	path := filepath.Join(t.TempDir(), "config.yaml")
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	for _, want := range []string{"listen: 0.0.0.0", "library: /comics", "data_dir: /data", "port: 9090"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("created config missing %q:\n%s", want, raw)
		}
	}
	// A setting's env value (here the API key) is never written to the file.
	if strings.Contains(string(raw), "k-from-env") {
		t.Errorf("created config holds the env API key:\n%s", raw)
	}

	// Empty value = not set; garbage is an error.
	t.Setenv("COMICNEST_PORT", "")
	if cfg, err := load(t, "port: 8081\n"); err != nil || cfg.Port != 8081 {
		t.Errorf("empty env should be ignored: %d, %v", cfg.Port, err)
	}
	t.Setenv("COMICNEST_PORT", "abc")
	if _, err := load(t, "port: 8081\n"); err == nil {
		t.Error("non-numeric COMICNEST_PORT should be an error")
	}
}
