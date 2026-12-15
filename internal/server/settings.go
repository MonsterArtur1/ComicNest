package server

import (
	"log"
	"net/http"
	"sort"

	"comicnest/internal/config"
)

// Settings edited from the admin panel (config.Settings): stored in the
// database, overridden by COMICNEST_* environment variables, and applied at
// once — the ComicVine client takes the new key, the OPDS and KOReader sync
// routes are always mounted and answer 404 while switched off, and the page
// size is read per request. Nothing here needs a restart.

// settings returns the settings in effect (stored values with environment
// overrides). Safe for concurrent use.
func (s *Server) settings() config.Settings {
	s.settingsMu.RLock()
	defer s.settingsMu.RUnlock()
	return s.effective
}

// Settings is settings() for main's startup log.
func (s *Server) Settings() config.Settings { return s.settings() }

// storedSettings returns the values saved in the database, which the admin
// form edits (an environment override is never written back).
func (s *Server) storedSettings() config.Settings {
	s.settingsMu.RLock()
	defer s.settingsMu.RUnlock()
	return s.stored
}

// applySettings makes stored the current settings, without persisting them.
// The environment overrides were validated at startup (loadSettings), so an
// error here cannot happen and is only logged.
func (s *Server) applySettings(stored config.Settings) {
	eff := stored
	if err := eff.ApplyEnv(); err != nil {
		log.Printf("settings: %v", err)
	}
	s.settingsMu.Lock()
	s.stored, s.effective = stored, eff
	s.settingsMu.Unlock()
	s.cv.SetAPIKey(eff.ComicVineAPIKey)
}

// saveSettings persists stored and applies it.
func (s *Server) saveSettings(stored config.Settings) error {
	if err := s.store.SetSettings(stored.Map()); err != nil {
		return err
	}
	s.applySettings(stored)
	return nil
}

// loadSettings reads the stored settings, first moving keys an older
// config.yaml still carries (legacy) into the database when the database has
// no value for them yet; a key the database already has is ignored in the
// file. It fails on an invalid COMICNEST_* override.
func (s *Server) loadSettings(legacy config.LegacySettings) error {
	stored, err := s.store.GetSettings()
	if err != nil {
		return err
	}
	moved := map[string]string{}
	var ignored []string
	for k, v := range legacy.Values() {
		if _, ok := stored[k]; ok {
			ignored = append(ignored, k)
			continue
		}
		moved[k] = v
		stored[k] = v
	}
	if len(moved) > 0 {
		if err := s.store.SetSettings(moved); err != nil {
			return err
		}
		keys := make([]string, 0, len(moved))
		for k := range moved {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		log.Printf("settings: moved %v from config.yaml into the database — they are edited in the admin panel now; delete them from config.yaml", keys)
	}
	if len(ignored) > 0 {
		sort.Strings(ignored)
		log.Printf("settings: config.yaml still has %v; ignored (the admin panel's values apply) — delete them from config.yaml", ignored)
	}

	st := config.SettingsFromMap(stored)
	eff := st
	if err := eff.ApplyEnv(); err != nil {
		return err
	}
	s.applySettings(st)
	return nil
}

// whenEnabled serves next while enabled() holds, else the 404 page, so a
// feature switched off in the admin panel disappears without a restart.
func (s *Server) whenEnabled(enabled func() bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !enabled() {
			s.handleNotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (s *Server) opdsOn() bool   { return s.settings().OPDSEnabled }
func (s *Server) kosyncOn() bool { return s.settings().KosyncEnabled }
