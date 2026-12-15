package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"comicnest/internal/config"
	"comicnest/internal/covers"
	"comicnest/internal/library"
	"comicnest/internal/server"
	"comicnest/internal/store"
)

// version is stamped by the build (-ldflags "-X main.version=…"); "dev" for
// plain `go build` / `go run`.
var version = "dev"

func main() {
	// Config path: -config flag, else $COMICNEST_CONFIG, else ./config.yaml.
	defaultPath := os.Getenv(config.EnvPrefix + "CONFIG")
	if defaultPath == "" {
		defaultPath = "config.yaml"
	}
	configPath := flag.String("config", defaultPath, "path to config.yaml (also $COMICNEST_CONFIG)")
	healthcheck := flag.Bool("healthcheck", false, "probe the running server's /healthz and exit (Docker HEALTHCHECK)")
	flag.Parse()

	if *healthcheck {
		os.Exit(probeHealth(*configPath))
	}

	log.Printf("ComicNest %s", version)
	server.Version = version
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	log.Printf("config: %s", *configPath)

	// Containers: PUID/PGID → own the writable dirs and switch user before
	// opening anything (see privs_linux.go).
	if err := dropPrivileges(*configPath, cfg.DataDir); err != nil {
		log.Fatalf("privileges: %v", err)
	}

	coversDir := filepath.Join(cfg.DataDir, "covers")
	if err := os.MkdirAll(coversDir, 0o755); err != nil {
		log.Fatalf("creating data dir: %v", err)
	}

	dbPath := filepath.Join(cfg.DataDir, "database.sqlite")
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()

	libPaths := cfg.LibraryPaths()
	if len(libPaths) > 1 {
		log.Printf("libraries: %d configured", len(libPaths))
		for _, p := range libPaths {
			log.Printf("  - %s", p)
		}
	} else {
		log.Printf("library: %s", cfg.Library)
	}
	// A library removed from config.yaml has no Scanner anymore, so nothing
	// would ever notice its files are no longer reachable — flag its issues
	// missing now, the same way a scan flags a file that vanished from disk.
	if n, err := st.MarkOrphanedLibrariesMissing(libPaths); err != nil {
		log.Printf("startup: marking orphaned library issues missing: %v", err)
	} else if n > 0 {
		log.Printf("startup: %d issue(s) from a library no longer in config.yaml marked missing (see the admin panel's Missing files section)", n)
	}
	log.Printf("database: %s", dbPath)
	userCount, err := st.CountUsers()
	if err != nil {
		log.Fatalf("store: counting users: %v", err)
	}
	if userCount > 0 {
		log.Printf("users: %d account(s) (web login + OPDS basic auth) — manage at /admin", userCount)
	} else {
		log.Printf("users: none yet — app runs open; the first visitor is an anonymous admin who can create one at /admin")
	}
	coverCache := covers.New(coversDir)
	// A scanner per configured library; with none configured, a single
	// placeholder scanner (root "") keeps the "set the library path" error
	// surfacing in the UI exactly as before multi-library support existed.
	scanners := make(map[string]*library.Scanner)
	if len(libPaths) == 0 {
		scanners[""] = library.NewScanner(st, coverCache, "")
	} else {
		for _, p := range libPaths {
			scanners[p] = library.NewScanner(st, coverCache, p)
		}
	}

	srv, err := server.New(cfg, st, coverCache, scanners)
	if err != nil {
		log.Fatalf("server: %v", err)
	}
	// The admin panel's settings (database, see server/settings.go) are
	// known only now; they can change at runtime without a restart.
	set := srv.Settings()
	if set.ComicVineAPIKey == "" {
		log.Printf("comicvine: disabled (no API key — set one in the admin panel)")
	} else {
		log.Printf("comicvine: enabled")
	}
	switch {
	case !set.OPDSEnabled:
		log.Printf("opds: disabled (enable it in the admin panel)")
	case userCount > 0:
		log.Printf("opds: enabled (basic auth with user accounts)")
	default:
		log.Printf("opds: enabled (no auth yet)")
	}
	if (set.OPDSEnabled || set.KosyncEnabled) && cfg.Listen == "localhost" {
		log.Printf("listening on localhost only — set listen: 0.0.0.0 in config.yaml to reach OPDS/KOReader sync from other devices")
	}
	if set.KosyncEnabled {
		log.Printf("kosync: enabled (KOReader progress sync at /kosync; accounts log in to the web UI once to enable sync)")
	} else {
		log.Printf("kosync: disabled (enable it in the admin panel)")
	}
	log.Fatal(srv.ListenAndServe())
}

// probeHealth GETs /healthz on the configured port and returns a process exit
// code (0 = healthy). Used as the container HEALTHCHECK, since the distroless
// image has no curl or shell.
func probeHealth(configPath string) int {
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck: config:", err)
		return 1
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", cfg.Port))
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.Status)
		return 1
	}
	return 0
}
