package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"comicnest/internal/comicvine"
	"comicnest/internal/config"
	"comicnest/internal/store"
)

// waitForScans waits until no library of srv is being scanned.
func waitForScans(t *testing.T, srv *Server) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		busy := false
		targets, _ := srv.resolveScanTargets("all")
		for _, sc := range targets {
			busy = busy || sc.Status().Running
		}
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan did not finish")
}

// TestScheduledScan: the automatic scan is due when a library was never
// scanned or the last scan is ScanIntervalHours old, never while a scan
// runs, and not at all with the interval at 0.
func TestScheduledScan(t *testing.T) {
	srv, _ := newTestServer(t, false)
	now := time.Now()

	if got := srv.settings().ScanIntervalHours; got != config.DefaultScanIntervalHours {
		t.Fatalf("default scan interval = %d, want %d", got, config.DefaultScanIntervalHours)
	}
	if !srv.scanDue(now) {
		t.Fatal("never scanned: the automatic scan should be due")
	}
	srv.runScheduled(now)
	if srv.scanDue(now) {
		t.Error("due again while the scheduled scan runs")
	}
	waitForScans(t, srv)
	if _, ok := srv.lastScanStart(); !ok {
		t.Fatal("the scheduled scan left no history")
	}

	if srv.scanDue(time.Now()) {
		t.Error("due right after a scan")
	}
	if !srv.scanDue(time.Now().Add(6*time.Hour + time.Minute)) {
		t.Error("not due 6 hours after the last scan")
	}
	if srv.scanDue(time.Now().Add(5 * time.Hour)) {
		t.Error("due before the interval passed")
	}

	setSettings(srv, func(s *config.Settings) { s.ScanIntervalHours = 0 })
	if srv.scanDue(time.Now().Add(1000 * time.Hour)) {
		t.Error("due with automatic scanning off")
	}
}

// TestScheduledReleaseCheck: the automatic check for new issues runs every
// ReleaseCheckIntervalHours after the last clean check, needs a ComicVine
// key, can be turned off, and a failed attempt waits releaseRetryAfter.
func TestScheduledReleaseCheck(t *testing.T) {
	var requests atomic.Int32
	cvSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, `{"error":"OK","status_code":1,"results":[]}`)
	}))
	defer cvSrv.Close()
	srv, _ := newTestServer(t, false)
	now := time.Now()

	if srv.releaseCheckDue(now) {
		t.Error("due without a ComicVine key")
	}
	srv.cv = comicvine.NewWithBaseURL("key", cvSrv.URL, time.Millisecond)
	// Settings carry the key too (applySettings sets it on the client).
	setSettings(srv, func(s *config.Settings) { s.ComicVineAPIKey = "key" })
	if !srv.releaseCheckDue(now) {
		t.Fatal("never checked: the check should be due")
	}
	srv.runScheduled(now)
	if _, ok, _ := srv.store.MetaTime(store.MetaReleasesChecked); !ok {
		t.Fatal("the scheduled check did not run (no stamp)")
	}
	if srv.releaseCheckDue(time.Now()) {
		t.Error("due right after a check")
	}
	if !srv.releaseCheckDue(time.Now().Add(24*time.Hour + time.Minute)) {
		t.Error("not due 24 hours after the last check")
	}

	setSettings(srv, func(s *config.Settings) { s.ReleaseCheckIntervalHours = 0 })
	if srv.releaseCheckDue(time.Now().Add(1000 * time.Hour)) {
		t.Error("due with automatic checks off")
	}

	// A failed attempt (no stamp) is retried after releaseRetryAfter, not on
	// every tick.
	setSettings(srv, func(s *config.Settings) { s.ReleaseCheckIntervalHours = 1 })
	if err := srv.store.SetMeta(store.MetaReleasesChecked, ""); err != nil {
		t.Fatal(err)
	}
	srv.sched.releaseTriedAt = now
	if srv.releaseCheckDue(now.Add(30 * time.Minute)) {
		t.Error("a failed check was retried within releaseRetryAfter")
	}
	if !srv.releaseCheckDue(now.Add(releaseRetryAfter + time.Minute)) {
		t.Error("a failed check was not retried after releaseRetryAfter")
	}
}

// TestAdminSchedule: the Configuration form stores both intervals and rejects
// bad ones; the Library tab says when the next automatic runs are and names
// the check "new issues", not "new releases".
func TestAdminSchedule(t *testing.T) {
	srv, _ := newTestServer(t, false)
	srv.cv = comicvine.NewWithBaseURL("key", "http://127.0.0.1:1", time.Millisecond)
	setSettings(srv, func(s *config.Settings) { s.ComicVineAPIKey = "key" })
	h := srv.Handler()
	mustCreateUser(t, srv.store, "admin", "adminpass", true)
	c := login(t, h, "admin", "adminpass")

	cfgPage := get(t, h, "/admin?tab=config", asUser(c)).Body.String()
	mustContain(t, "config tab", cfgPage, `name="scan_interval_hours"`, `value="6"`,
		`name="release_check_interval_hours"`, `value="24"`)

	lib := get(t, h, "/admin", asUser(c)).Body.String()
	mustContain(t, "library tab", lib, "Scans automatically every 6 h", "New issues of followed series",
		"Check for new issues", "Runs automatically every 24 h")
	if strings.Contains(lib, "<h2>New releases</h2>") || strings.Contains(lib, "Check for new releases") {
		t.Error("the library tab's section or button still says new releases")
	}

	base := "comicvine_api_key=key&page_size=60&panel_sensitivity=normal"
	if rec := postAs(t, h, c, "/admin/config", base+"&scan_interval_hours=12&release_check_interval_hours=0"); rec.Code != http.StatusSeeOther {
		t.Fatalf("save: %d\n%s", rec.Code, rec.Body)
	}
	if s := srv.settings(); s.ScanIntervalHours != 12 || s.ReleaseCheckIntervalHours != 0 {
		t.Fatalf("saved intervals = %d / %d, want 12 / 0", s.ScanIntervalHours, s.ReleaseCheckIntervalHours)
	}
	lib = get(t, h, "/admin", asUser(c)).Body.String()
	mustContain(t, "library tab after save", lib, "Scans automatically every 12 h", "Automatic checks are off.")

	for _, bad := range []string{"scan_interval_hours=-1", "scan_interval_hours=99999", "release_check_interval_hours=abc"} {
		rec := postAs(t, h, c, "/admin/config", base+"&"+bad)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "is not a number of hours") {
			t.Errorf("%s: %d, want the form error", bad, rec.Code)
		}
	}
	if s := srv.settings(); s.ScanIntervalHours != 12 {
		t.Errorf("a rejected save changed the scan interval to %d", s.ScanIntervalHours)
	}

	postAs(t, h, c, "/admin/config", base+"&scan_interval_hours=0&release_check_interval_hours=24")
	mustContain(t, "scanning off", get(t, h, "/admin", asUser(c)).Body.String(), "Automatic scanning is off.")
}
