package server

import (
	"log"
	"sync"
	"time"

	"comicnest/internal/store"
)

// The scheduler runs the periodic jobs set in the admin panel (Configuration
// → Schedule): a scan of every library each ScanIntervalHours, and the check
// for new issues of followed series each ReleaseCheckIntervalHours. Both
// intervals count from the last run, manual ones included, and are read on
// every tick, so a changed setting applies at once.

// schedulerTick is how often the scheduler looks at the clock.
const schedulerTick = time.Minute

// releaseRetryAfter keeps a failing automatic check for new issues (no
// network, ComicVine's rate limit…) from repeating on every tick; only a
// clean check moves the regular interval on.
const releaseRetryAfter = time.Hour

// scheduler holds what the periodic jobs remember between ticks.
type scheduler struct {
	mu             sync.Mutex
	releaseTriedAt time.Time // last automatic check for new issues, failed or not
}

// startScheduler runs the periodic jobs in the background until the process
// exits. Called by ListenAndServe, so tests building a Server get none.
func (s *Server) startScheduler() {
	go func() {
		t := time.NewTicker(schedulerTick)
		defer t.Stop()
		for now := range t.C {
			s.runScheduled(now)
		}
	}()
}

// runScheduled starts whatever is due at now.
func (s *Server) runScheduled(now time.Time) {
	if s.scanDue(now) {
		log.Printf("schedule: starting the automatic scan of every library")
		targets, _ := s.resolveScanTargets("all")
		s.startScans(targets)
	}
	if s.releaseCheckDue(now) {
		s.sched.mu.Lock()
		s.sched.releaseTriedAt = now
		s.sched.mu.Unlock()
		if s.releases.tryStart() {
			log.Printf("schedule: checking ComicVine for new issues of followed series")
			s.runReleaseCheck()
		}
	}
}

// nextScan is when the next automatic scan is due; false when automatic
// scanning is off or there is no library. A library never scanned is due now.
func (s *Server) nextScan(now time.Time) (time.Time, bool) {
	hours := s.settings().ScanIntervalHours
	if hours <= 0 || len(s.libraryList()) == 0 {
		return time.Time{}, false
	}
	last, ok := s.lastScanStart()
	if !ok {
		return now, true
	}
	return last.Add(time.Duration(hours) * time.Hour), true
}

// scanDue reports whether the automatic scan should start now: it is due and
// no library is being scanned already.
func (s *Server) scanDue(now time.Time) bool {
	next, ok := s.nextScan(now)
	if !ok || next.After(now) {
		return false
	}
	targets, _ := s.resolveScanTargets("all")
	for _, sc := range targets {
		if sc.Status().Running {
			return false
		}
	}
	return len(targets) > 0
}

// lastScanStart is when the most recent recorded scan of any library began.
func (s *Server) lastScanStart() (time.Time, bool) {
	h, err := s.store.ListScanHistory(1, "")
	if err != nil {
		log.Printf("schedule: scan history: %v", err)
		return time.Time{}, false
	}
	if len(h) == 0 {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", h[0].StartedAt, time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// nextReleaseCheck is when the next automatic check for new issues is due;
// false when it is off or there is no ComicVine key. Never checked = now.
func (s *Server) nextReleaseCheck(now time.Time) (time.Time, bool) {
	hours := s.settings().ReleaseCheckIntervalHours
	if hours <= 0 || !s.cv.Enabled() {
		return time.Time{}, false
	}
	next := now
	last, ok, err := s.store.MetaTime(store.MetaReleasesChecked)
	if err != nil {
		log.Printf("schedule: release stamp: %v", err)
	}
	if ok {
		next = last.Add(time.Duration(hours) * time.Hour)
	}
	s.sched.mu.Lock()
	retry := s.sched.releaseTriedAt.Add(releaseRetryAfter)
	s.sched.mu.Unlock()
	if retry.After(next) {
		next = retry
	}
	return next, true
}

// releaseCheckDue reports whether the automatic check for new issues should
// run now.
func (s *Server) releaseCheckDue(now time.Time) bool {
	next, ok := s.nextReleaseCheck(now)
	return ok && !next.After(now) && !s.releases.status().Running
}

// scheduleView describes a periodic job for the admin panel.
type scheduleView struct {
	On    bool
	Hours int
	Next  string // local "15:04", "Mon 15:04" beyond today, or "soon"
}

// nextLabel formats a due time for the admin panel.
func nextLabel(next, now time.Time) string {
	if !next.After(now.Add(schedulerTick)) {
		return "soon"
	}
	next = next.Local()
	if y, m, d := next.Date(); y == now.Local().Year() && m == now.Local().Month() && d == now.Local().Day() {
		return next.Format("15:04")
	}
	return next.Format("Mon 15:04")
}

// scanSchedule is the automatic scan's state for the admin panel.
func (s *Server) scanSchedule() scheduleView {
	now := time.Now()
	v := scheduleView{Hours: s.settings().ScanIntervalHours}
	if next, ok := s.nextScan(now); ok {
		v.On, v.Next = true, nextLabel(next, now)
	}
	return v
}

// releaseSchedule is the automatic check for new issues' state for the admin
// panel.
func (s *Server) releaseSchedule() scheduleView {
	now := time.Now()
	v := scheduleView{Hours: s.settings().ReleaseCheckIntervalHours}
	if next, ok := s.nextReleaseCheck(now); ok {
		v.On, v.Next = true, nextLabel(next, now)
	}
	return v
}
