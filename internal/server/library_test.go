package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"comicnest/internal/config"
	"comicnest/internal/covers"
	"comicnest/internal/store"
)

// newMultiLibraryTestServer builds a Server configured with two libraries
// ("LibA" holding series "Alpha", "LibB" holding series "Beta"), for testing
// the admin panel's per-library layout and the main menu's library switcher.
func newMultiLibraryTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	rootA := filepath.Join(dir, "LibA")
	rootB := filepath.Join(dir, "LibB")

	st, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	seed := func(root, seriesName, fileName string) {
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		id, err := st.FindOrCreateSeriesByFolder(seriesName, seriesName, root)
		if err != nil {
			t.Fatal(err)
		}
		cbz := filepath.Join(root, fileName)
		writeTestCBZ(t, cbz, 1)
		if err := st.InsertIssue(&store.Issue{SeriesID: id, Path: cbz, IssueNumber: "1",
			MetadataSource: store.SourceFilename, FilePages: 1}); err != nil {
			t.Fatal(err)
		}
	}
	seed(rootA, "Alpha", "Alpha 001.cbz")
	seed(rootB, "Beta", "Beta 001.cbz")

	coversDir := filepath.Join(dir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := covers.New(coversDir)
	cfg := config.Config{Port: 8080, Listen: "localhost", DataDir: dir}
	for _, root := range []string{rootA, rootB} {
		if _, err := st.AddLibrary(root); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := New(cfg, st, cache)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// TestAdminMultiLibraryLayout checks that the admin panel switches to a
// per-library layout (one panel per configured library, plus a "Scan All"
// area) when more than one library is configured, and keeps the original
// single combined layout otherwise.
func TestAdminMultiLibraryLayout(t *testing.T) {
	srv := newMultiLibraryTestServer(t)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	body := get(t, h, "/admin", asUser(c)).Body.String()
	wants := []string{"LibA", "LibB", "scan-area-all", "All libraries"}
	for _, l := range srv.libraries {
		wants = append(wants, "scan-area-"+strconv.FormatInt(l.ID, 10))
	}
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("multi-library admin panel missing %q:\n%s", want, body)
		}
	}

	// Single/no-library mode keeps the original layout: no per-library
	// panels, no "Scan All" button.
	single, _ := newTestServer(t, false)
	hs := single.Handler()
	mustCreateUser(t, single.store, "admin", "adminpass", true)
	cs := login(t, hs, "admin", "adminpass")
	singleBody := get(t, hs, "/admin", asUser(cs)).Body.String()
	if strings.Contains(singleBody, "scan-area-all") || strings.Contains(singleBody, "All libraries") {
		t.Errorf("single-library admin panel should not show the multi-library layout:\n%s", singleBody)
	}
	if !strings.Contains(singleBody, `id="scan-area"`) {
		t.Errorf("single-library admin panel should keep the original scan-area:\n%s", singleBody)
	}
}

// TestLibrarySwitcher checks that POST /library remembers a valid selection
// via cookie, scoping the home grid to it, and that clearing/invalid values
// fall back to "all libraries".
func TestLibrarySwitcher(t *testing.T) {
	srv := newMultiLibraryTestServer(t)
	h := srv.Handler()

	rootA := srv.libraries[0].Path
	idA := strconv.FormatInt(srv.libraries[0].ID, 10)
	rec := postForm(t, h, "/library", "lib="+idA)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /library: got %d\n%s", rec.Code, rec.Body)
	}
	var libCookie *http.Cookie
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == libraryCookie {
			libCookie = ck
		}
	}
	if libCookie == nil || libCookie.Value != idA {
		t.Fatalf("expected %s cookie set to library %s, got %+v", libraryCookie, idA, libCookie)
	}
	if got := srv.libraries[0].Path; got != rootA {
		t.Fatalf("sanity: libraries[0].Path = %q, want %q", got, rootA)
	}

	body := get(t, h, "/", asUser(libCookie)).Body.String()
	if !strings.Contains(body, "Alpha") || strings.Contains(body, "Beta") {
		t.Errorf("home should show only library A's series once selected:\n%s", body)
	}

	// Clearing the selection (empty value) resets to "all libraries".
	rec = postForm(t, h, "/library", "lib=")
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == libraryCookie && ck.Value != "" {
			t.Errorf("empty lib should clear the cookie, got %q", ck.Value)
		}
	}

	// An unknown library ID is rejected the same way.
	rec = postForm(t, h, "/library", "lib=99")
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == libraryCookie && ck.Value != "" {
			t.Errorf("unknown lib should clear the cookie, got %q", ck.Value)
		}
	}
}

// TestAdminRenameLibrary checks that renaming a library persists an override
// to the database and applies immediately (admin heading, main-menu switcher)
// without a restart, and that resubmitting the folder's own default name
// clears the override again instead of storing a redundant one.
func TestAdminRenameLibrary(t *testing.T) {
	srv := newMultiLibraryTestServer(t)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")
	rootA := srv.libraries[0].Path
	idA := strconv.FormatInt(srv.libraries[0].ID, 10)

	rec := postAs(t, h, c, "/admin/libraries/"+idA+"/name", "name=Marvel Comics")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("rename: got %d\n%s", rec.Code, rec.Body)
	}
	if got := srv.libraryName(rootA); got != "Marvel Comics" {
		t.Errorf("libraryName(rootA) after rename = %q, want %q", got, "Marvel Comics")
	}
	if body := get(t, h, "/admin", asUser(c)).Body.String(); !strings.Contains(body, "Marvel Comics") {
		t.Errorf("admin panel should show the renamed library:\n%s", body)
	}
	if body := get(t, h, "/", asUser(c)).Body.String(); !strings.Contains(body, "Marvel Comics") {
		t.Errorf("main-menu switcher should show the renamed library:\n%s", body)
	}

	// Submitting the folder's own default name clears the override again.
	def := libraryFolderName(rootA)
	if rec := postAs(t, h, c, "/admin/libraries/"+idA+"/name", "name="+def); rec.Code != http.StatusSeeOther {
		t.Fatalf("clear rename: got %d\n%s", rec.Code, rec.Body)
	}
	if got := srv.libraryName(rootA); got != def {
		t.Errorf("libraryName(rootA) after clearing = %q, want %q", got, def)
	}

	// An unknown library ID is a 404, not a panic.
	if rec := postAs(t, h, c, "/admin/libraries/99/name", "name=x"); rec.Code != http.StatusNotFound {
		t.Errorf("rename with bad library ID: got %d, want 404", rec.Code)
	}
}

// TestAdminLibrariesManage checks adding and removing libraries from the
// Configuration tab: validation, applying without a restart (switcher,
// scanners), and that removing one flags its issues missing.
func TestAdminLibrariesManage(t *testing.T) {
	srv := newMultiLibraryTestServer(t)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")
	rootA, rootB := srv.libraries[0].Path, srv.libraries[1].Path

	body := get(t, h, "/admin?tab=config", asUser(c)).Body.String()
	for _, want := range []string{"Libraries", rootA, rootB, `action="/admin/libraries"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Configuration tab missing %q", want)
		}
	}

	newRoot := filepath.Join(filepath.Dir(rootA), "LibC")
	for _, d := range []string{newRoot, filepath.Join(rootA, "Alpha")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []struct{ path, want string }{
		{"", "enter the path"},
		{filepath.Join(newRoot, "nope"), "not found"},
		{rootA, "already a library"},
		{rootA + "/", "already a library"},
		{filepath.Join(rootA, "Alpha"), "inside the library"},
		{filepath.Dir(rootA), "is inside"},
	} {
		rec := postAs(t, h, c, "/admin/libraries", "path="+url.QueryEscape(bad.path))
		if !strings.Contains(rec.Body.String(), bad.want) {
			t.Errorf("add %q: want an error containing %q, got %d", bad.path, bad.want, rec.Code)
		}
	}
	if n := len(srv.libraryList()); n != 2 {
		t.Fatalf("rejected adds changed the list: %d libraries", n)
	}

	rec := postAs(t, h, c, "/admin/libraries", "path="+url.QueryEscape(newRoot))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("add library: %d\n%s", rec.Code, rec.Body)
	}
	libs := srv.libraryList()
	if len(libs) != 3 || libs[2].Path != newRoot {
		t.Fatalf("libraries after add = %+v", libs)
	}
	if _, ok := srv.scannerFor(newRoot); !ok {
		t.Error("the new library should have a scanner at once")
	}
	if home := get(t, h, "/", asUser(c)).Body.String(); !strings.Contains(home, "LibC") {
		t.Error("the main-menu switcher should list the new library at once")
	}

	// Removing library A flags its issue missing and drops its scanner.
	idA := strconv.FormatInt(libs[0].ID, 10)
	if rec := postAs(t, h, c, "/admin/libraries/"+idA+"/delete", ""); rec.Code != http.StatusSeeOther {
		t.Fatalf("remove library: %d\n%s", rec.Code, rec.Body)
	}
	if _, ok := srv.scannerFor(rootA); ok {
		t.Error("the removed library's scanner should be gone")
	}
	if n, err := srv.store.CountMissingIssues(); err != nil || n != 1 {
		t.Errorf("missing issues after removing library A = %d, %v; want 1", n, err)
	}
	if rec := postAs(t, h, c, "/admin/libraries/999/delete", ""); !strings.Contains(rec.Body.String(), "unknown library") {
		t.Errorf("removing an unknown library: %d", rec.Code)
	}

	// The list is in the database: a new server has it.
	again, err := New(srv.cfg, srv.store, srv.covers)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.libraryPaths(); len(got) != 2 || got[0] != rootB || got[1] != newRoot {
		t.Errorf("libraries after restart = %v", got)
	}
}

// TestLibrariesSeed checks the one-time seeding of an empty libraries table:
// from an older config.yaml first, else from COMICNEST_LIBRARY, and never
// again once done (so removing every library sticks).
func TestLibrariesSeed(t *testing.T) {
	newStore := func(t *testing.T) (*store.Store, *covers.Cache, string) {
		dir := t.TempDir()
		st, err := store.Open(filepath.Join(dir, "db.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		return st, covers.New(filepath.Join(dir, "covers")), dir
	}

	t.Run("config.yaml", func(t *testing.T) {
		t.Setenv(config.EnvInitialLibrary, "/from-env")
		st, cache, dir := newStore(t)
		cfg := config.Config{DataDir: dir}
		one := "/ignored"
		cfg.Legacy.Library = &one
		cfg.Legacy.Libraries = []string{"/a", "/b"}
		srv, err := New(cfg, st, cache)
		if err != nil {
			t.Fatal(err)
		}
		if got := srv.libraryPaths(); len(got) != 2 || got[0] != "/a" || got[1] != "/b" {
			t.Fatalf("seeded from config.yaml = %v, want [/a /b]", got)
		}
		// Removing everything sticks across a restart, config.yaml notwithstanding.
		for _, l := range srv.libraryList() {
			if _, err := srv.removeLibrary(l.ID); err != nil {
				t.Fatal(err)
			}
		}
		again, err := New(cfg, st, cache)
		if err != nil {
			t.Fatal(err)
		}
		if got := again.libraryPaths(); len(got) != 0 {
			t.Errorf("libraries came back after removal: %v", got)
		}
		if _, ok := again.scannerFor(""); !ok {
			t.Error("with no library, the placeholder scanner should exist")
		}
	})

	t.Run("env", func(t *testing.T) {
		t.Setenv(config.EnvInitialLibrary, "/comics")
		st, cache, dir := newStore(t)
		srv, err := New(config.Config{DataDir: dir}, st, cache)
		if err != nil {
			t.Fatal(err)
		}
		if got := srv.libraryPaths(); len(got) != 1 || got[0] != "/comics" {
			t.Errorf("seeded from %s = %v", config.EnvInitialLibrary, got)
		}
	})

	t.Run("nothing", func(t *testing.T) {
		t.Setenv(config.EnvInitialLibrary, "")
		st, cache, dir := newStore(t)
		srv, err := New(config.Config{DataDir: dir}, st, cache)
		if err != nil {
			t.Fatal(err)
		}
		if got := srv.libraryPaths(); len(got) != 0 {
			t.Errorf("no source, yet libraries = %v", got)
		}
	})
}

// TestLibraryKeyCase checks that duplicate/nesting checks ignore case only
// where the file system does (Windows, macOS), not on Linux.
func TestLibraryKeyCase(t *testing.T) {
	defer func(v bool) { caseInsensitivePaths = v }(caseInsensitivePaths)

	caseInsensitivePaths = true
	if libraryKey("D:/Comics/") != libraryKey("d:/comics") {
		t.Error("case-insensitive: D:/Comics/ and d:/comics should be the same library")
	}
	if !pathWithin(libraryKey("/Comics/Marvel"), libraryKey("/comics")) {
		t.Error("case-insensitive: /Comics/Marvel should be inside /comics")
	}

	caseInsensitivePaths = false
	if libraryKey("/comics") == libraryKey("/Comics") {
		t.Error("case-sensitive: /comics and /Comics are different folders")
	}
	if pathWithin(libraryKey("/Comics/Marvel"), libraryKey("/comics")) {
		t.Error("case-sensitive: /Comics/Marvel is not inside /comics")
	}
	if libraryKey("/comics/") != libraryKey("/comics") {
		t.Error("a trailing slash should not make a different library")
	}
}
