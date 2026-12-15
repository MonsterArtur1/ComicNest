package server

import (
	"net/http"
	"strings"
	"testing"

	"comicnest/internal/config"
)

// setSettings changes the server's stored settings in place (not persisted).
func setSettings(srv *Server, change func(*config.Settings)) {
	s := srv.storedSettings()
	change(&s)
	srv.applySettings(s)
}

// OPDS and KOReader sync routes follow their toggles without a restart.
func TestFeatureTogglesApplyLive(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	if rec := get(t, h, "/opds", nil); rec.Code != http.StatusNotFound {
		t.Errorf("/opds while off: %d, want 404", rec.Code)
	}
	if rec := get(t, h, "/kosync/healthcheck", nil); rec.Code != http.StatusNotFound {
		t.Errorf("/kosync while off: %d, want 404", rec.Code)
	}

	setSettings(srv, func(s *config.Settings) { s.OPDSEnabled, s.KosyncEnabled = true, true })
	if rec := get(t, h, "/opds", nil); rec.Code != http.StatusOK {
		t.Errorf("/opds after enabling: %d, want 200", rec.Code)
	}
	if rec := get(t, h, "/kosync/healthcheck", nil); rec.Code != http.StatusOK {
		t.Errorf("/kosync after enabling: %d, want 200", rec.Code)
	}

	setSettings(srv, func(s *config.Settings) { s.OPDSEnabled = false })
	if rec := get(t, h, "/opds", nil); rec.Code != http.StatusNotFound {
		t.Errorf("/opds after disabling: %d, want 404", rec.Code)
	}
}

// Keys an older config.yaml still has move into the database once; after
// that the database wins and the file's values are ignored.
func TestLegacySettingsMoveToDatabase(t *testing.T) {
	srv, _ := newTestServer(t, false)
	key, opds, size, sens := "from-yaml", true, 7, "low"
	cfg := srv.cfg
	cfg.Legacy = config.LegacySettings{ComicVineAPIKey: &key, OPDSEnabled: &opds, PageSize: &size,
		PanelDetection: &config.LegacyPanelDetection{Sensitivity: &sens}}

	moved, err := New(cfg, srv.store, srv.covers)
	if err != nil {
		t.Fatal(err)
	}
	want := config.DefaultSettings()
	want.ComicVineAPIKey, want.OPDSEnabled, want.PageSize, want.PanelSensitivity = "from-yaml", true, 7, "low"
	if got := moved.settings(); got != want {
		t.Fatalf("moved settings = %+v, want %+v", got, want)
	}
	stored, err := srv.store.GetSettings()
	if err != nil || stored[config.KeyComicVineAPIKey] != "from-yaml" || stored[config.KeyPageSize] != "7" {
		t.Fatalf("not stored: %v, %v", stored, err)
	}

	// Changed in the panel; the stale file value no longer applies.
	if err := moved.saveSettings(config.Settings{ComicVineAPIKey: "from-panel", PageSize: 30}); err != nil {
		t.Fatal(err)
	}
	again, err := New(cfg, srv.store, srv.covers)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.settings(); got.ComicVineAPIKey != "from-panel" || got.PageSize != 30 || got.OPDSEnabled {
		t.Errorf("database should win over config.yaml: %+v", got)
	}
}

// An environment override applies, is never written to the database, and
// its field keeps the stored value when the form is saved.
func TestSettingsEnvPinned(t *testing.T) {
	t.Setenv("COMICNEST_COMICVINE_API_KEY", "env-secret")
	t.Setenv("COMICNEST_PAGE_SIZE", "9")
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	if got := srv.settings(); got.ComicVineAPIKey != "env-secret" || got.PageSize != 9 || !srv.cv.Enabled() {
		t.Fatalf("env not applied: %+v", got)
	}
	body := get(t, h, "/admin?tab=config", asUser(c)).Body.String()
	if strings.Contains(body, "env-secret") {
		t.Error("the env API key must not be echoed in the form")
	}
	if !strings.Contains(body, "COMICNEST_COMICVINE_API_KEY") {
		t.Error("the panel should say the key is set by the environment")
	}

	postAs(t, h, c, "/admin/config", "comicvine_api_key=typed&opds_enabled=1&page_size=50")
	stored, err := srv.store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if stored[config.KeyComicVineAPIKey] != "" || stored[config.KeyPageSize] != "60" || stored[config.KeyOPDSEnabled] != "true" {
		t.Errorf("pinned fields must keep their stored values: %v", stored)
	}
	if got := srv.settings(); got.ComicVineAPIKey != "env-secret" || got.PageSize != 9 || !got.OPDSEnabled {
		t.Errorf("effective settings = %+v", got)
	}
}
