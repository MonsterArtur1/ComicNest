package server

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"comicnest/internal/config"
	"comicnest/internal/library"
	"comicnest/internal/store"
)

// Libraries are managed from the admin panel (Configuration tab) and stored
// in the database (store.Library); adding or removing one applies at once.
// The server keeps the list and one library.Scanner per library under
// libMu, rebuilt by setLibraries after every change.

// libraryCookie remembers the main menu's library selection across requests
// (a library ID; "" or absent = "all libraries").
const libraryCookie = "comicnest_library"

// keyLibrariesInitialized marks, in the settings table, that the libraries
// table has been seeded once (from an older config.yaml or
// COMICNEST_LIBRARY), so removing every library in the admin panel is not
// undone by the next start.
const keyLibrariesInitialized = "libraries_initialized"

// libraryInfo identifies one library for the admin panel and the main-menu
// switcher. ID is the stable, URL-safe identifier used in query strings
// (?lib=3) and the switcher cookie, since Path (an arbitrary filesystem
// path) is not; Path is the scanners map key and the value stamped on
// series.library. The display name is looked up per request (libraryName),
// since a rename must take effect immediately.
type libraryInfo struct {
	ID   int64
	Path string
}

// libraryList returns a snapshot of the libraries, in the order they were
// added (empty when none is configured yet).
func (s *Server) libraryList() []libraryInfo {
	s.libMu.RLock()
	defer s.libMu.RUnlock()
	return s.libraries
}

// libraryPaths returns every library's root path.
func (s *Server) libraryPaths() []string {
	libs := s.libraryList()
	paths := make([]string, len(libs))
	for i, l := range libs {
		paths[i] = l.Path
	}
	return paths
}

// scannerFor returns the scanner of a library path ("" = the placeholder
// scanner that exists while no library is configured).
func (s *Server) scannerFor(path string) (*library.Scanner, bool) {
	s.libMu.RLock()
	defer s.libMu.RUnlock()
	sc, ok := s.scanners[path]
	return sc, ok
}

// newScanner builds a library's scanner, hooked to the post-scan ComicVine
// phase.
func (s *Server) newScanner(path string) *library.Scanner {
	sc := library.NewScanner(s.store, s.covers, path)
	sc.SetCVUpdater(s.autoScrapeCV)
	return sc
}

// setLibraries makes libs the current library list, keeping the scanner (and
// so the scan status) of every library that stays, creating scanners for new
// ones, and a placeholder scanner (root "") when there is none, so a scan
// request still reports "no library" in the UI.
func (s *Server) setLibraries(libs []store.Library) {
	s.libMu.Lock()
	defer s.libMu.Unlock()
	infos := make([]libraryInfo, len(libs))
	scanners := make(map[string]*library.Scanner, len(libs))
	for i, l := range libs {
		infos[i] = libraryInfo{ID: l.ID, Path: l.Path}
		if sc, ok := s.scanners[l.Path]; ok {
			scanners[l.Path] = sc
		} else {
			scanners[l.Path] = s.newScanner(l.Path)
		}
	}
	if len(libs) == 0 {
		if sc, ok := s.scanners[""]; ok {
			scanners[""] = sc
		} else {
			scanners[""] = s.newScanner("")
		}
	}
	s.libraries, s.scanners = infos, scanners
}

// reloadLibraries rereads the list from the database.
func (s *Server) reloadLibraries() error {
	libs, err := s.store.ListLibraries()
	if err != nil {
		return err
	}
	s.setLibraries(libs)
	return nil
}

// loadLibraries reads the libraries at startup. The first time (no
// keyLibrariesInitialized yet) an empty table is seeded from an older
// config.yaml's library/libraries, else from COMICNEST_LIBRARY. Issues of
// libraries that are no longer configured are flagged missing, as a scan
// would.
func (s *Server) loadLibraries(legacy config.LegacySettings) error {
	libs, err := s.store.ListLibraries()
	if err != nil {
		return err
	}
	set, err := s.store.GetSettings()
	if err != nil {
		return err
	}
	if set[keyLibrariesInitialized] == "" {
		if len(libs) == 0 {
			paths, source := legacy.LibraryPaths(), "config.yaml"
			if len(paths) == 0 {
				if v := strings.TrimSpace(os.Getenv(config.EnvInitialLibrary)); v != "" {
					paths, source = []string{v}, config.EnvInitialLibrary
				}
			}
			for _, p := range paths {
				if _, err := s.store.AddLibrary(p); err != nil {
					return fmt.Errorf("adding library %q: %w", p, err)
				}
			}
			if len(paths) > 0 {
				log.Printf("libraries: added %q from %s — libraries are managed in the admin panel now (Configuration)", paths, source)
			}
			if libs, err = s.store.ListLibraries(); err != nil {
				return err
			}
		}
		if err := s.store.SetSettings(map[string]string{keyLibrariesInitialized: "true"}); err != nil {
			return err
		}
	}
	if legacy.HasLibraries() {
		log.Printf("libraries: config.yaml still has library/libraries; ignored (the admin panel's list applies) — delete them from config.yaml")
	}
	s.setLibraries(libs)

	if paths := s.libraryPaths(); len(paths) > 0 {
		if n, err := s.store.MarkOrphanedLibrariesMissing(paths); err != nil {
			log.Printf("startup: marking orphaned library issues missing: %v", err)
		} else if n > 0 {
			log.Printf("startup: %d issue(s) from a library no longer configured marked missing (see the admin panel's Missing files section)", n)
		}
	}
	for _, l := range s.libraryList() {
		log.Printf("library: %s", l.Path)
	}
	if len(s.libraryList()) == 0 {
		log.Printf("library: none yet — add one in the admin panel (/admin → Configuration)")
	}
	return nil
}

// caseInsensitivePaths is true where the usual file systems ignore case
// (Windows, macOS), so "D:/Comics" and "d:/comics" are the same folder there;
// on Linux they are two folders. A variable so tests can exercise both.
var caseInsensitivePaths = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// libraryKey normalizes a path for duplicate/nesting checks only (stored
// paths are kept exactly as entered).
func libraryKey(p string) string {
	k := filepath.ToSlash(filepath.Clean(p))
	if caseInsensitivePaths {
		k = strings.ToLower(k)
	}
	return k
}

// pathWithin reports whether path a is b or inside it (both libraryKey'd).
func pathWithin(a, b string) bool {
	return a == b || strings.HasPrefix(a, strings.TrimSuffix(b, "/")+"/")
}

// addLibrary validates and stores a new library folder: it must be an
// existing directory, and neither the same as, inside, nor around another
// library (their scans would fight over the same files). The error is
// meant for the user.
func (s *Server) addLibrary(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("enter the path of a folder with your comics")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("folder %q not found on the server", path)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%q is not a folder", path)
	}
	key := libraryKey(path)
	for _, l := range s.libraryList() {
		other := libraryKey(l.Path)
		switch {
		case key == other:
			return fmt.Errorf("%q is already a library", path)
		case pathWithin(key, other):
			return fmt.Errorf("%q is inside the library %q", path, l.Path)
		case pathWithin(other, key):
			return fmt.Errorf("the library %q is inside %q", l.Path, path)
		}
	}
	if _, err := s.store.AddLibrary(path); err != nil {
		return err
	}
	return s.reloadLibraries()
}

// removeLibrary drops a library and flags its issues missing. It refuses
// while that library is being scanned. The error is meant for the user.
func (s *Server) removeLibrary(id int64) (int, error) {
	var path string
	for _, l := range s.libraryList() {
		if l.ID == id {
			path = l.Path
		}
	}
	if path == "" {
		return 0, errors.New("unknown library")
	}
	if sc, ok := s.scannerFor(path); ok && sc.Status().Running {
		return 0, fmt.Errorf("%q is being scanned — wait for the scan to finish", path)
	}
	n, err := s.store.RemoveLibrary(id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("unknown library")
	}
	if err != nil {
		return 0, err
	}
	return n, s.reloadLibraries()
}

// libraryByID resolves a library ID from a query value or cookie.
func (s *Server) libraryByID(v string) (libraryInfo, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return libraryInfo{}, false
	}
	for _, l := range s.libraryList() {
		if l.ID == id {
			return l, true
		}
	}
	return libraryInfo{}, false
}

// selectedLibrary returns the library path chosen from the main menu ("" =
// "all libraries"), from the cookie set by handleSetLibrary. The cookie holds
// the library ID rather than the path itself — an arbitrary filesystem path
// (backslashes on Windows, say) is not a valid cookie value. A cookie naming
// a library that no longer exists falls back to "all" rather than silently
// showing an empty grid.
func (s *Server) selectedLibrary(r *http.Request) string {
	if r == nil {
		return ""
	}
	c, err := r.Cookie(libraryCookie)
	if err != nil || c.Value == "" {
		return ""
	}
	l, ok := s.libraryByID(c.Value)
	if !ok {
		return ""
	}
	return l.Path
}

// handleSetLibrary sets (or clears, for "all libraries") the main menu's
// library selection and returns to the library grid. lib is a library ID
// (see selectedLibrary), matching the admin panel's own ?lib= scheme.
func (s *Server) handleSetLibrary(w http.ResponseWriter, r *http.Request) {
	val := r.FormValue("lib")
	if _, ok := s.libraryByID(val); !ok {
		val = ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     libraryCookie,
		Value:    val,
		Path:     "/",
		MaxAge:   60 * 60 * 24 * 365,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleAdminAddLibrary adds a library folder (Configuration tab).
func (s *Server) handleAdminAddLibrary(w http.ResponseWriter, r *http.Request) {
	if err := s.addLibrary(r.FormValue("path")); err != nil {
		s.renderAdminError(w, r, "Library: "+err.Error()+".")
		return
	}
	http.Redirect(w, r, adminURL(tabConfig), http.StatusSeeOther)
}

// handleAdminRemoveLibrary removes a library (Configuration tab); its
// issues are flagged missing, for the Library tab's Missing files section.
func (s *Server) handleAdminRemoveLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return
	}
	n, err := s.removeLibrary(id)
	if err != nil {
		s.renderAdminError(w, r, "Library: "+err.Error()+".")
		return
	}
	if n > 0 {
		log.Printf("libraries: removed library %d, %d issue(s) marked missing", id, n)
	}
	http.Redirect(w, r, adminURL(tabConfig), http.StatusSeeOther)
}
