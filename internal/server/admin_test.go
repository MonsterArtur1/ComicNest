package server

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"comicnest/internal/config"
	"comicnest/internal/store"
)

func TestAdminCreateUserFirstAccountIsAdmin(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()

	// Anonymous (no accounts yet) can create the first account, even without
	// checking "is_admin" — it becomes an admin regardless.
	rec := postForm(t, h, "/admin/users", "name=ania&password=secret&password_confirm=secret")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin?tab=users" {
		t.Fatalf("create first user: %d -> %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}
	u, err := srv.store.GetUserByName("ania")
	if err != nil || u == nil {
		t.Fatalf("ania not created: %v", err)
	}
	if !u.IsAdmin {
		t.Error("the first account must be admin regardless of the checkbox")
	}

	// Auth is now enforced: the admin panel needs a login.
	if rec := get(t, h, "/admin", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("admin panel should require login now: %d", rec.Code)
	}
	c := login(t, h, "ania", "secret")
	body := get(t, h, "/admin?tab=users", asUser(c)).Body.String()
	if !strings.Contains(body, "<td>ania</td>") {
		t.Errorf("admin panel should list ania:\n%s", body)
	}
}

// TestAdminTabs checks that each tab of the admin panel shows only its own
// sections, that an unknown ?tab= falls back to Library, and that a form
// error re-renders the tab whose form was submitted.
func TestAdminTabs(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	markers := map[string]string{
		"library": `id="scan-area"`,
		"users":   `action="/admin/users"`,
		"config":  `action="/admin/config"`,
	}
	for _, tc := range []struct{ url, tab string }{
		{"/admin", "library"},
		{"/admin?tab=library", "library"},
		{"/admin?tab=bogus", "library"},
		{"/admin?tab=users", "users"},
		{"/admin?tab=config", "config"},
	} {
		body := get(t, h, tc.url, asUser(c)).Body.String()
		for tab, marker := range markers {
			if got := strings.Contains(body, marker); got != (tab == tc.tab) {
				t.Errorf("%s: %s section shown = %v, want %v", tc.url, tab, got, tab == tc.tab)
			}
		}
		if n := strings.Count(body, `aria-current="page"`); n != 1 {
			t.Errorf("%s: %d tabs marked current, want 1", tc.url, n)
		}
	}

	body := postAs(t, h, c, "/admin/users", "name=&password=x&password_confirm=x").Body.String()
	if !strings.Contains(body, "cannot be empty") || !strings.Contains(body, markers["users"]) || strings.Contains(body, markers["library"]) {
		t.Errorf("a user form error should re-render the Users tab:\n%s", body)
	}
	body = postAs(t, h, c, "/admin/config", "page_size=-1").Body.String()
	if !strings.Contains(body, "non-negative") || !strings.Contains(body, markers["config"]) {
		t.Errorf("a config form error should re-render the Configuration tab:\n%s", body)
	}
}

func TestAdminCreateUserValidation(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")
	post := func(form string) string {
		return postAs(t, h, c, "/admin/users", form).Body.String()
	}

	if body := post("name=&password=x&password_confirm=x"); !strings.Contains(body, "cannot be empty") {
		t.Errorf("empty name should error:\n%s", body)
	}
	if body := post("name=x%3Ay&password=x&password_confirm=x"); !strings.Contains(body, ":") {
		t.Errorf("colon in name should error:\n%s", body)
	}
	if body := post("name=nowy&password=&password_confirm="); !strings.Contains(body, "Password cannot be empty") {
		t.Errorf("empty password should error:\n%s", body)
	}
	if body := post("name=nowy&password=a&password_confirm=b"); !strings.Contains(body, "do not match") {
		t.Errorf("mismatched passwords should error:\n%s", body)
	}
	if body := post("name=admin&password=x&password_confirm=x"); !strings.Contains(body, "already exists") {
		t.Errorf("duplicate name should error:\n%s", body)
	}

	// A second, non-admin account: the checkbox is respected once it's not
	// the first account.
	postAs(t, h, c, "/admin/users", "name=reader&password=x&password_confirm=x")
	u, err := srv.store.GetUserByName("reader")
	if err != nil || u == nil {
		t.Fatalf("reader not created: %v", err)
	}
	if u.IsAdmin {
		t.Error("second account should not be admin unless the checkbox was set")
	}
}

func TestAdminCannotOrphanLastAdmin(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	admin := mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")
	idPath := "/admin/users/" + strconv.FormatInt(admin.ID, 10)

	// Demoting the only admin is refused.
	if body := postAs(t, h, c, idPath+"/admin", "").Body.String(); !strings.Contains(body, "last remaining administrator") {
		t.Errorf("demoting the last admin should be refused:\n%s", body)
	}
	if u, _ := srv.store.GetUser(admin.ID); !u.IsAdmin {
		t.Error("admin flag should be unchanged")
	}

	// Deleting the only admin is refused.
	if body := postAs(t, h, c, idPath+"/delete", "").Body.String(); !strings.Contains(body, "last remaining administrator") {
		t.Errorf("deleting the last admin should be refused:\n%s", body)
	}
	if u, _ := srv.store.GetUser(admin.ID); u == nil {
		t.Error("admin account should still exist")
	}

	// With a second admin, demoting/deleting the first one is fine.
	mustCreateUser(t, srv.store, "admin2", "x", true)
	postAs(t, h, c, idPath+"/admin", "")
	if u, _ := srv.store.GetUser(admin.ID); u.IsAdmin {
		t.Error("demotion should succeed once another admin exists")
	}
}

func TestAdminSetPasswordAndDelete(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	reader := mustCreateUser(t, srv.store, "reader", "old-pass", false)
	c := login(t, h, "admin", "adminpass")
	idPath := "/admin/users/" + strconv.FormatInt(reader.ID, 10)

	postAs(t, h, c, idPath+"/password", "password=new-pass&password_confirm=new-pass")
	if !srv.checkPassword("reader", "new-pass") || srv.checkPassword("reader", "old-pass") {
		t.Error("password was not updated")
	}

	postAs(t, h, c, idPath+"/delete", "")
	if u, _ := srv.store.GetUserByName("reader"); u != nil {
		t.Error("reader should be deleted")
	}
}

// TestAdminDeleteMissing checks the bulk "delete all missing files" action:
// the button only shows up while missing records exist, and deleting them
// removes every file_missing record (and leaves present ones alone).
func TestAdminDeleteMissing(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	body := get(t, h, "/admin", asUser(c)).Body.String()
	if !strings.Contains(body, `action="/admin/missing/delete"`) || !strings.Contains(body, "Delete all missing entries (1)") {
		t.Errorf("admin panel should offer to delete the one missing record:\n%s", body)
	}

	rec := postAs(t, h, c, "/admin/missing/delete", "")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("delete missing: %d -> %q", rec.Code, rec.Header().Get("Location"))
	}

	missing, err := srv.store.ListMissingIssues()
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Errorf("all missing records should be gone, got %v", missing)
	}
	if i, _ := srv.store.GetIssue(1); i == nil {
		t.Error("the present issue should be untouched")
	}

	body = get(t, h, "/admin", asUser(c)).Body.String()
	if strings.Contains(body, `action="/admin/missing/delete"`) {
		t.Errorf("the delete-missing button should disappear once nothing is missing:\n%s", body)
	}
}

// TestAdminStatistics checks the Statistics section against the known seed
// data from newTestServer: one series ("Saga") with one present issue (10
// bytes, filename-sourced) and one missing issue.
func TestAdminStatistics(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	body := get(t, h, "/admin", asUser(c)).Body.String()
	for _, want := range []string{
		`<span class="stat-label">Series</span><span class="stat-value">1</span>`,
		`<span class="stat-label">One-shots</span><span class="stat-value">0</span>`,
		`<span class="stat-label">Locked series</span><span class="stat-value">0</span>`,
		`<span class="stat-label">Issues</span><span class="stat-value">1</span>`,
		`<span class="stat-label">Missing files</span><span class="stat-value">1</span>`,
		`<span class="stat-label">Library size</span><span class="stat-value">10 B</span>`,
		`<span class="stat-label">From ComicVine</span><span class="stat-value">0</span>`,
		`<span class="stat-label">No ComicVine metadata</span><span class="stat-value">1</span>`,
		`<span class="stat-label">Locked issues</span><span class="stat-value">0</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("admin panel stats missing %q:\n%s", want, body)
		}
	}
}

// TestAdminScanHistory checks the Scan History table renders seeded rows
// (bypassing a real scan, same directness as TestAdminStatistics).
func TestAdminScanHistory(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	// Empty state first.
	body := get(t, h, "/admin", asUser(c)).Body.String()
	if !strings.Contains(body, "No scans yet.") {
		t.Errorf("admin panel should show the empty scan history hint:\n%s", body)
	}

	if err := srv.store.RecordScanHistory(store.ScanHistoryEntry{
		StartedAt: "2024-01-01 10:00:00", FinishedAt: "2024-01-01 10:00:05",
		Found: 5, Processed: 5, Missing: 1, CVUpdated: 2, CVFailed: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.RecordScanHistory(store.ScanHistoryEntry{
		StartedAt: "2024-01-02 10:00:00", FinishedAt: "2024-01-02 10:00:03",
		Found: 2, Processed: 2, Missing: 0, Err: "walk failed",
	}); err != nil {
		t.Fatal(err)
	}

	body = get(t, h, "/admin", asUser(c)).Body.String()
	for _, want := range []string{
		"walk failed",
		"2 / 2",
		"5 / 5",
		"2 updated, 1 failed",
		"<td>5s</td>",
		"<td>3s</td>",
		"✗ Failed",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("admin panel scan history missing %q:\n%s", want, body)
		}
	}

	// A detailed row shows what changed and lists its file problems.
	if err := srv.store.RecordScanHistory(store.ScanHistoryEntry{
		StartedAt: "2024-01-03 10:00:00", FinishedAt: "2024-01-03 10:00:09",
		Found: 7, Processed: 7, Missing: 1, Detailed: true,
		Added: 3, AddedBytes: 3 << 20, Restored: 1, NewlyMissing: 2, SeriesAdded: 1,
		ProblemCount: 150, Problems: []store.ScanProblem{
			{Path: "Saga/Saga 003.cbz", Stage: "cover", Message: "zip: not a valid zip file"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	body = get(t, h, "/admin", asUser(c)).Body.String()
	for _, want := range []string{
		"+3 new",
		"↺ 1 back",
		"−2 missing",
		"+1 series",
		"⚠ 150 problems",
		"Saga/Saga 003.cbz",
		"zip: not a valid zip file",
		"…and 149 more",
		"scan-chart",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("admin panel scan history missing %q:\n%s", want, body)
		}
	}
}

// TestAdminSaveConfig checks that the Configuration form stores the
// ComicVine key, OPDS and KOReader sync toggles and page size in the
// database, applies all of them at once (no restart), and rejects a bad page
// size without changing anything.
func TestAdminSaveConfig(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	if srv.cv.Enabled() {
		t.Fatal("ComicVine should start disabled")
	}
	rec := postAs(t, h, c, "/admin/config", "comicvine_api_key=abc123&opds_enabled=1&kosync_enabled=1&page_size=15"+
		"&panel_sensitivity=high&panel_gutter_tolerance=20&panel_min_area=0.02")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin?tab=config" {
		t.Fatalf("save config: %d -> %q\n%s", rec.Code, rec.Header().Get("Location"), rec.Body)
	}

	// Everything applies right away.
	want := config.Settings{ComicVineAPIKey: "abc123", OPDSEnabled: true, KosyncEnabled: true, PageSize: 15,
		PanelSensitivity: "high", PanelGutterTolerance: 20, PanelMinArea: 0.02}
	if got := srv.settings(); got != want {
		t.Errorf("settings not applied live: %+v, want %+v", got, want)
	}
	if !srv.cv.Enabled() {
		t.Error("ComicVine client should be enabled with the new key")
	}
	if o := srv.panelOptions(); o.Sensitivity != "high" || o.GutterTolerance != 20 || o.MinPanelArea != 0.02 {
		t.Errorf("panel options not applied live: %+v", o)
	}

	// They are in the database: a new server over the same store has them.
	again, err := New(srv.cfg, srv.store, srv.covers, srv.scanners)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.settings(); got != want {
		t.Errorf("settings after restart = %+v, want %+v", got, want)
	}

	body := get(t, h, "/admin?tab=config", asUser(c)).Body.String()
	if !strings.Contains(body, `<option value="high" selected>`) {
		t.Errorf("admin panel should reflect the saved sensitivity:\n%s", body)
	}
	if !strings.Contains(body, `value="abc123"`) {
		t.Errorf("admin panel should reflect the saved key:\n%s", body)
	}
	if strings.Contains(body, "Restart required") {
		t.Errorf("no restart notice expected any more:\n%s", body)
	}

	// A bad page size is rejected and changes nothing.
	rec = postAs(t, h, c, "/admin/config", "comicvine_api_key=other&page_size=-5")
	if !strings.Contains(rec.Body.String(), "non-negative") {
		t.Errorf("negative page_size should error:\n%s", rec.Body)
	}
	if got := srv.settings(); got != want {
		t.Errorf("settings should be unchanged after a rejected save: %+v", got)
	}
	rec = postAs(t, h, c, "/admin/config", "comicvine_api_key=abc123&page_size=15&panel_sensitivity=high&panel_gutter_tolerance=500")
	if !strings.Contains(rec.Body.String(), "Gutter tolerance") {
		t.Errorf("out-of-range gutter tolerance should error:\n%s", rec.Body)
	}
	if got := srv.settings(); got != want {
		t.Errorf("settings should be unchanged after a rejected save: %+v", got)
	}

	// Clearing the key disables ComicVine again.
	postAs(t, h, c, "/admin/config", "comicvine_api_key=&page_size=15&panel_sensitivity=high")
	if srv.cv.Enabled() {
		t.Error("ComicVine client should be disabled after clearing the key")
	}
}

// TestAdminTestComicVineEmptyKey checks the "Test Connection" button's
// no-key case, which is answered without any network call.
func TestAdminTestComicVineEmptyKey(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	rec := postAs(t, h, c, "/admin/config/test-comicvine", "comicvine_api_key=")
	if rec.Code != http.StatusOK {
		t.Fatalf("test-comicvine: got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Enter an API key first.") {
		t.Errorf("expected a prompt for a key:\n%s", rec.Body)
	}
}

// TestAdminGatingBlocksNonAdmin checks that a logged-in but non-admin user
// gets 403 from scanning, metadata editing and ComicVine actions, and that
// an admin can reach them.
func TestAdminGatingBlocksNonAdmin(t *testing.T) {
	srv, _ := newTestServer(t, false)
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	mustCreateUser(t, srv.store, "reader", "readerpass", false)
	adminCookie := login(t, h, "admin", "adminpass")
	readerCookie := login(t, h, "reader", "readerpass")

	adminOnly := []string{"/series/1/edit", "/series/1/match", "/issues/1/edit", "/admin"}
	for _, path := range adminOnly {
		rec := get(t, h, path, asUser(readerCookie))
		if rec.Code != http.StatusForbidden {
			t.Errorf("reader GET %s: got %d, want 403", path, rec.Code)
		}
		rec = get(t, h, path, asUser(adminCookie))
		if rec.Code != http.StatusOK {
			t.Errorf("admin GET %s: got %d, want 200", path, rec.Code)
		}
	}

	if rec := postAs(t, h, readerCookie, "/scan", ""); rec.Code != http.StatusForbidden {
		t.Errorf("reader scan: got %d, want 403", rec.Code)
	}
	if rec := postAs(t, h, adminCookie, "/scan", ""); rec.Code != http.StatusSeeOther {
		t.Errorf("admin scan: got %d, want 303", rec.Code)
	}

	// Reading/progress stays available to non-admins.
	if rec := postAs(t, h, readerCookie, "/issues/1/read", ""); rec.Code != http.StatusSeeOther {
		t.Errorf("reader mark-read should work: got %d", rec.Code)
	}
	if rec := get(t, h, "/series/1", asUser(readerCookie)); rec.Code != http.StatusOK {
		t.Errorf("reader should still browse series: got %d", rec.Code)
	}
}
