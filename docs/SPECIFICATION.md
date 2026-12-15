# ComicNest — Technical specification (v1)

A personal comic catalog as a web application, written in Go. Inspired by Komga,
but its own, simpler thing. Successor to the **ComicsNest** concept (code in `Old/ComicsNest` —
kept only as a reference for the idea, no code is copied from it).

## 1. Goals of version 1

- One Go binary + a config file; running it starts a local web server.
- Scan the library folder (`.cbz`, `.cbr`, `.pdf`) and build a catalog: **series → issues**.
- Read metadata embedded in files (**ComicInfo.xml**).
- **Manual metadata editing** for series and issues in the browser.
- **Metadata updates from the ComicVine API** (on user request, with a match picker).
- Display covers (extracted from archives, cached on disk).
- Download the comic file on click (no built-in reader in v1).

### Out of scope for v1 (deliberately)

- An in-browser page reader (planned for v2 — the architecture shouldn't block it).
- Multiple users, login, permissions.
- Writing metadata back into ComicInfo.xml inside the archive.
- Rendering covers from PDF (PDF gets a placeholder; the file is still catalogued and downloadable).
- Automatic filesystem watching (scans are triggered manually by a button).

## 2. Technology stack

| Layer | Choice | Rationale |
|---|---|---|
| Language | Go 1.23+ | project requirement |
| HTTP | `net/http` + the stdlib router (`GET /series/{id}` patterns from Go 1.22) | zero dependencies |
| Database | SQLite via `modernc.org/sqlite` | pure Go, no cgo — trouble-free build on Windows |
| DB access | `database/sql` + hand-written queries | the schema is small; no ORM |
| Templates | `html/template` | **note:** the old project used `text/template` — an XSS hole; the new one always uses `html/template` |
| Interactivity | HTMX (a static file in `web/static/`, vendored) | editing, filters and scan status without an SPA or a build step |
| CSS | a small custom stylesheet (dark theme, cover grid) | no frameworks |
| Configuration | YAML (`gopkg.in/yaml.v3`) | as in the old project |
| CBZ | `archive/zip` (stdlib) | |
| CBR | `github.com/nwaples/rardecode/v2` | RAR reading without cgo |
| Thumbnails | `image` + `golang.org/x/image/draw` | scaling covers for the cache |
| Embedding | `embed` — templates and static assets compiled into the binary | a single binary to run |

## 3. Project structure

```
ComicNextClaude/
├── cmd/comicnest/main.go        # wiring: config → db → scanner → server
├── cmd/panelsdebug/             # developer tool: panel detection overlays + ground-truth evaluation
├── internal/
│   ├── config/                  # loading/saving config.yaml, defaults
│   ├── store/                   # SQLite schema, migrations, queries (SeriesStore, IssueStore)
│   ├── library/                 # scanner: walk, series/number recognition, sizes
│   │   ├── scanner.go
│   │   ├── archive.go           # opening CBZ/CBR, listing pages, extracting files
│   │   └── comicinfo.go         # ComicInfo.xml parser
│   ├── covers/                  # first-page extraction → JPEG thumbnail → cache
│   ├── comicvine/                # API client: search volume, get volume, get issue; rate limiter
│   ├── opds/                    # Atom/OPDS 1.2 types + feed and OpenSearch serialization (no HTTP/DB)
│   └── server/                  # HTTP handlers, routing, template rendering (+ library.go: the multi-library switcher; opds.go: the OPDS catalog)
├── web/
│   ├── templates/               # layout.html + views + HTMX partials
│   └── static/                  # htmx.min.js, styles.css, placeholder.svg, favicon.png, favicon-32.png, favicon.ico, apple-touch-icon.png
├── docs/                        # this documentation
├── .github/workflows/go.yml     # CI: tests + binaries (Win/Linux/macOS) + Docker image (Docker Hub) on every push to main, releases from v* tags
├── Dockerfile                   # image: static binary in distroless, /comics /config /data volumes (§4a)
├── docker-compose.yml           # a run example for users
├── .dockerignore
├── imgs/                        # logo.png (the icon source, 1254 px; the favicons under web/static are scaled from it) and README screenshots
├── config_example.yaml          # an annotated config template (versioned, §4)
├── config.yaml                  # created on first start (gitignored)
└── data/                        # runtime: database.sqlite, covers/ (gitignored)
```

## 4. Configuration (`config.yaml` and the admin panel's settings)

`config.yaml` holds only what the process needs before it can open its database and listen
(changes need a restart):

```yaml
port: 8080
listen: localhost              # "0.0.0.0" = reachable from the local network (needed by OPDS readers and KOReader sync)
data_dir: "./data"             # sqlite database + cover cache
```

When the file is missing, the app writes a default config and logs instructions to fill it in.
User accounts are **not** part of this file — they live in the database and are managed from the
admin panel in the browser (`/admin`, see below), not by editing YAML.

**Settings (admin panel → Configuration).** `config.Settings`: the ComicVine API key (`""` =
ComicVine features disabled, the UI says so), `opds_enabled` (OPDS catalog, §9a, default false),
`kosync_enabled` (KOReader sync, §9b, default false), `page_size` (series tiles per library
page, default 60, 0 = no pagination) and the Guided View panel detector (`panel_sensitivity`,
`panel_gutter_tolerance`, `panel_min_area`, below) and the schedule (`scan_interval_hours`, default 6,
and `release_check_interval_hours`, default 24; 0..8760, 0 = off — see "Schedule" below). Stored in the `settings` table (key/value text, a missing
row = the default; `Store.GetSettings`/`SetSettings`), edited at `POST /admin/config` and applied at
once with no restart (`Server.applySettings`): the ComicVine client takes the new key
(`comicvine.Client.SetAPIKey`, the rate limit stays shared), the OPDS and `/kosync` routes are
always mounted and answer the catch-all 404 while switched off (`Server.whenEnabled`), and the page
size is read per request. `COMICNEST_COMICVINE_API_KEY`, `COMICNEST_OPDS_ENABLED`,
`COMICNEST_KOSYNC_ENABLED`, `COMICNEST_PAGE_SIZE`, `COMICNEST_PANEL_SENSITIVITY`,
`COMICNEST_PANEL_GUTTER_TOLERANCE`, `COMICNEST_PANEL_MIN_AREA`, `COMICNEST_SCAN_INTERVAL_HOURS` and
`COMICNEST_RELEASE_CHECK_INTERVAL_HOURS` override the stored value
(`Settings.ApplyEnv`; an invalid one stops the startup); such a field is shown disabled in the
panel (the key itself is never echoed) and a save keeps its stored value, so an environment value
is never written to the database. *Migration:* these were `config.yaml` keys (the panel ones as
the `panel_detection` section: `sensitivity`, `gutter_tolerance`, `min_panel_area`); the file is
still parsed for them (`Config.Legacy`; a value the panel would reject is skipped), and at startup (`Server.loadSettings`) a key present in
the file but not in the database is moved into the database, while one the database already has
is ignored — both are logged with a request to delete the key from the file. The app never writes
`config.yaml` except to create the default one.

**Schedule (admin panel settings).** `Server.startScheduler` (started by `ListenAndServe`, so tests
get none) looks at the clock every minute (`schedule.go`). The automatic scan starts every
library (`startScans`, like "Scan All") once the most recent `scan_history` row of any library is
`scan_interval_hours` old (never scanned = at once), not while a scan runs. The check for new
issues of followed series (`runReleaseCheck`) runs once the `releases_checked_at` stamp is
`release_check_interval_hours` old (needs a ComicVine key); a failed check leaves no stamp and is
retried after an hour (`releaseRetryAfter`), not every minute. Manual runs count, and settings are
read on every tick, so a change applies at once. The admin Library tab shows the next run of
both ("Scans automatically every 6 h — next at 18:40"). Scans no longer run the check for new
issues at their end. Scans running side by side take turns in the ComicVine phase
(`Server.cvPhase`), which covers every library.

**Panel detection (admin panel settings).** Maps to `panels.Options` for the guided view (§9, the
`/issues/{id}/pages/{n}/panels` endpoint; `Server.panelOptions`). `panel_sensitivity` picks a
preset — low: cut bands ≥95% gutter, erosion 1 px, smallest panel 2% of the page; normal (default,
also empty): ≥85%, 2 px, 1.2%; high: ≥75%, 3 px, 0.8%. `panel_gutter_tolerance` (0..128) and
`panel_min_area` (0..0.5) override single parameters (0 = preset/automatic), shown under
"Advanced" in the form; `Settings.Set` rejects unknown sensitivities and out-of-range values.
Read at request time, so a change applies at once; cached layouts carry a hash of the effective
options, so a change recomputes them lazily. For tuning on real comics, `cmd/panelsdebug` (developer tool, not
shipped) renders overlay PNGs of the detected panels and scores the detector against a
hand-made ground-truth JSON (`-eval`, precision/recall/F1 at IoU ≥ 0.5, worst pages listed).

**Libraries (admin panel → Configuration → Libraries).** The comic folders live in the
`libraries` table (`id` — the stable identifier in `?lib=` and the switcher cookie —, `path` stored
exactly as entered, since it is the `series.library` stamp; migration 22, `Store.ListLibraries`/
`AddLibrary`/`RemoveLibrary`), listed in the order they were added. `POST /admin/libraries` adds
one (`Server.addLibrary`: an existing directory on the server, not the same as, inside or around
another library — compared case-insensitively on the cleaned path), `POST
/admin/libraries/{id}/delete` removes one (refused while it is being scanned; its present issues
are flagged missing in the same transaction, for the Missing files section). Both apply at once:
`Server.setLibraries` swaps the list and `Server.scanners` (one `library.Scanner` per root path,
under `Server.libMu`; a library that stays keeps its scanner and scan status; with no library a
placeholder scanner with root `""` reports "no library folder yet"). Each library has its own
`series.library` / `scan_history.library` stamp (§5); a scan of one library never touches
another's catalog (§6). More than one library also turns on the admin panel's per-library sections
and the main-menu library switcher (below, and §9). *Seeding / migration* (`Server.loadLibraries`,
once — marked by the `libraries_initialized` key in `settings`, so removing every library
sticks): an empty table is filled from an older `config.yaml`'s `libraries` (else `library`,
`Config.Legacy`), else from `COMICNEST_LIBRARY` (the Docker image's `/comics`); later starts
ignore both (a leftover `library`/`libraries` in the file is logged with a request to delete it).
At every start, issues of series stamped with a library that is no longer configured are flagged
missing (`Store.MarkOrphanedLibrariesMissing`), as before.

**The `config_example.yaml` file** (at the repo root, versioned) is the template shown to users
and the single full list of `config.yaml` options (its header also names the admin panel's
settings and their environment variables): every key there has a comment saying what it does and
what values it accepts. **Rule:** every config change (a new key, a rename or a default-value change,
a removal) goes into `config_example.yaml` with a description in the same commit — and into the
block above and into the README. The real `config.yaml` (with the API key) stays in `.gitignore`.
The API key **never goes into the code** (the old project hardcoded it — see §10).

**User accounts and the admin panel (`/admin`).** Accounts live in the `users` table
(`internal/store/users.go`, migration 8 in `internal/store/migrate.go`): login, password hashed
with bcrypt (`golang.org/x/crypto/bcrypt`, never plaintext — unlike the old, config-based system),
an `is_admin` flag, `last_login_at` (updated on every successful web login and OPDS Basic auth).
One source of truth for both the web login (`/login` form, a session in the `comicnest_session`
cookie: HttpOnly, SameSite=Strict, 30 days, an in-memory session table — a restart logs everyone
out) and OPDS (HTTP Basic with the same name/password pairs). Reading progress is per user (§5).

*First run* — zero accounts in the table: the app runs completely open (no login), and the
anonymous visitor is treated as an administrator (`Server.isAdmin`), so they see the `/admin`
panel, the scan button and the edit/ComicVine buttons, and can create the first real account from
there. The first account created **always** becomes an administrator, regardless of the checkbox
in the form — otherwise, the moment it exists, login becomes required and there would be no way
back into the panel. At that point, reading progress recorded by the anonymous visitor
(`user = ''`) is transferred to that account (`Store.AdoptAnonymousProgress`, called from
`handleAdminCreateUser`).

*Admin privileges.* The `requireAdmin` middleware (`internal/server/auth.go`) protects: the panel
itself (`/admin/*`), library scanning (`POST /scan`), series/issue metadata editing (edit forms,
unlocking, merging series, deleting a vanished file's record), and ComicVine search/matching/
scraping. A non-admin (logged in, but without the flag) gets a 403 on these routes; the templates
(`isAdmin` in `funcMap`, plus the `IsAdmin` field on the `scrape_status.html` partial's data, which
is rendered outside the normal template set) hide the corresponding buttons, so they don't see
them at all. Reading, marking progress, browsing and searching stay available to any logged-in
user — those aren't admin functions.

*Tabs.* The panel is split into three tabs — **Library** (`/admin`: scan buttons, statistics,
missing files, scan history; per library in multi-library mode), **Users** (`/admin?tab=users`) and
**Configuration** (`/admin?tab=config`) — plain links, no script: each tab is its own render of the
panel (`adminData.Tab`, picked by `adminTabFor`). A form post redirects back to its tab
(`adminURL`), and a validation error re-renders the tab owning the endpoint (`/admin/users…` →
Users, `/admin/config…` → Configuration). The tab strip carries small badges: the missing-file count
on Library and the account count on Users. Nothing on the Configuration tab needs a restart (see
Settings above).

*Account management* (Users tab, admin only): an account table (login, ✓ for admins, last login —
"never" when empty, creation date) with grant/revoke admin, change password and delete actions,
plus an add-account form. The last remaining administrator cannot have their privileges revoked or
be deleted (`Store.CountAdmins`) — that would lock everyone out of the panel permanently.

The panel also shows a Statistics section (`Store.LibraryStats`): series/one-shot/locked-series
counts, present and missing issue counts, total library size on disk, and ComicVine coverage
(from ComicVine / no ComicVine metadata / locked issues). Below it, a Scan History section lists
the most recent completed scans (`scan_history` table, migrations 9 and 14; see §6) — when they ran,
how long they took, what changed (new files and their size, files back from missing, newly missing
files, new series — as colored deltas), files processed/found, ComicVine updates, and the outcome:
OK, a warning badge with the number of per-file problems, or the scan's error. Clicking a problem/error
badge opens a card listing each problem (stage, library-relative path, message) — no JavaScript: it's
a `popover` (top layer, so the table's overflow wrapper can't clip it; Esc or a click elsewhere closes
it) placed under its badge with CSS anchor positioning, or centered on screen where that's unsupported.
Above the table an activity chart draws one column per listed scan, oldest to newest: a bar up for
files that arrived (new in green, restored in blue), a bar down for newly missing ones, log-scaled so a
first big import doesn't flatten later scans, and a dot on the axis colored by outcome; hovering a
column shows that scan's summary (pure CSS), clicking jumps to its table row (`#scan-<id>`, flashed via
`:target`).
Rows recorded before migration 14 show "—" for changes (their counters are unknown, not zero).

With more than one library configured (§4, Libraries), this becomes one block per library —
its own Statistics, its own "Scan Library" button and status, and its own Scan History — plus a
top "Scan All Libraries" button that scans every library (`POST /scan?lib=all`). With 0 or 1
libraries configured, the panel looks exactly as described above: no visual change for existing
single-library installs.

**Library pagination (`page_size`).** The home view splits the filtered series list into pages of
`page_size` tiles (default 60; `?page=N` parameter, sort and filter preserved in pager links). `0`
disables pagination; the admin panel rejects a negative value. An admin-panel setting (§4). Does not apply to OPDS (a fixed 50
entries).

The server listens on `localhost` only by default. `listen: 0.0.0.0` exposes the app on the local
network — at that point it's worth creating an administrator account in `/admin` right away,
since without any accounts the UI (including metadata editing) is open to anyone on the network.

**Config path and environment variables.** The file location comes from the `-config` flag, then
`$COMICNEST_CONFIG`, defaulting to `./config.yaml`. The variables `COMICNEST_LISTEN`,
`COMICNEST_PORT` and `COMICNEST_DATA_DIR` override values from the file (`Config.applyEnv`; an
empty value means "not set", a wrong type is a startup error); the admin panel's settings have
their own overrides (Settings, above), and `COMICNEST_LIBRARY` only seeds the first library
(Libraries, above). When the file
doesn't exist, the default config that gets created already carries values from the environment.
Accounts have no equivalent in the file or the environment — they live only in the database. The
environment-variable mechanism exists mainly for Docker (§4a), but works everywhere.

## 4a. Docker

The image (`Dockerfile`, multi-stage): a cgo-free binary built in `golang:alpine`, copied into
`gcr.io/distroless/static` (CA certificates for ComicVine, no shell). The container starts as
root: when `PUID`/`PGID` are set (the NAS convention — Synology, Unraid, linuxserver.io) the app
takes ownership of the config directory and `data_dir` for that user (skipping entries that are
already correct, so a restart with a large cover cache is cheap) and calls
`setgroups`/`setgid`/`setuid` before opening the database (`cmd/comicnest/privs_linux.go`; a no-op
off Linux). The library is never chowned. Without `PUID`/`PGID` the process stays root — the
`--user` variant with its own directory permissions also works. Reason: volumes on NAS boxes
belong to a user account (Synology: UID 1026, GID 100), and the fixed `nonroot` user from the
image had no write access to them.
The image sets `COMICNEST_CONFIG=/config/config.yaml`, `COMICNEST_LISTEN=0.0.0.0`,
`COMICNEST_LIBRARY=/comics`, `COMICNEST_DATA_DIR=/data`, so the three volumes (`/comics`
read-only, `/config`, `/data`) are enough: the first start creates a working `config.yaml` and
makes `/comics` the first library. More collections are further volumes added under Configuration
→ Libraries.
`GET /healthz` (outside login and the request log) returns `ok`; `comicnest -healthcheck` polls it
over `127.0.0.1:port` and exits 0/1 — that's the `HEALTHCHECK` in `docker-compose.yml`, since the
image has no `curl`. Publishing: the `docker` job in `.github/workflows/go.yml` builds
`linux/amd64` + `linux/arm64` (buildx + QEMU) and pushes to Docker Hub (`jaggred/comicnest`) —
`latest` and `main-<sha>` from `main`, `X.Y.Z`/`X.Y`/`X` from tags. The version reaches the image
via `--build-arg VERSION`. Usage example in `docker-compose.yml`; keep `/data` on local disk
(SQLite on SMB/NFS risks corrupting the database).

## 5. Data model (SQLite)

```sql
CREATE TABLE series (
    id                  INTEGER PRIMARY KEY,
    name                TEXT NOT NULL,            -- display name (editable)
    folder_path         TEXT UNIQUE,              -- NULL for "virtual" series from file names
    publisher           TEXT DEFAULT '',
    description         TEXT DEFAULT '',
    comicvine_volume_id INTEGER,                  -- remembered ComicVine match
    metadata_locked     INTEGER NOT NULL DEFAULT 0, -- 1 = scan/scrape won't overwrite
    created_at          TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at          TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE issues (
    id                 INTEGER PRIMARY KEY,
    series_id          INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    path               TEXT NOT NULL UNIQUE,      -- absolute file path
    file_size          INTEGER NOT NULL,          -- bytes; formatted in the view layer
    file_missing       INTEGER NOT NULL DEFAULT 0,-- the file disappeared during the last scan
    issue_number       TEXT DEFAULT '',           -- TEXT: numbers like "12.1", "Annual 1" happen
    title              TEXT DEFAULT '',
    summary            TEXT DEFAULT '',
    release_date       TEXT DEFAULT '',           -- ISO yyyy-mm-dd (or just the year)
    writer             TEXT DEFAULT '',
    artist             TEXT DEFAULT '',
    publisher          TEXT DEFAULT '',
    page_count         INTEGER DEFAULT 0,
    comicvine_issue_id INTEGER,
    metadata_source    TEXT NOT NULL DEFAULT 'filename', -- filename | comicinfo | comicvine | manual
    metadata_locked    INTEGER NOT NULL DEFAULT 0,       -- 1 = manually edited, don't overwrite
    has_comicinfo      INTEGER NOT NULL DEFAULT 0,
    comicinfo_series   TEXT,                      -- <Series> from ComicInfo.xml (migration 5): NULL = not checked yet, '' = none
    cover_cached       INTEGER NOT NULL DEFAULT 0,
    created_at         TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at         TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX idx_issues_series ON issues(series_id);
```

Metadata-overwrite rule (increasing priority):
`filename` → `comicinfo` → `comicvine` → `manual`.
A scan may overwrite data of equal or lower priority; `metadata_locked=1`
(set automatically after a manual edit) blocks everything except another manual edit.

Covers don't live in the database: a cache at `data/covers/{issue_id}.jpg` (a thumbnail ~400px
wide) plus the `cover_cached` flag. A series' cover is its first issue's cover (lowest number).

**One-shots** — the `series.one_shot` column (migration 2). Signals (any one is enough): (1) the
matched ComicVine volume has `count_of_issues == 1`, (2) ComicInfo.xml has a `Format` containing
"One-Shot" or `Count=1`, (3) after a scan the series has exactly one issue with no number. A scan
clears the flag once the series gets a second issue. UI: a "one-shot" label instead of a counter,
and the grid tile links straight to the issue. Scrape: a numberless issue plus a volume with a
single issue → that one issue gets matched.

**Streaming and reading progress** (migration 3): the `issues.file_pages` column — the actual
number of image entries in the archive (0 = not counted yet; `page_count` remains ComicInfo
metadata, editable and potentially wrong) — plus the table
`reading_progress(user, issue_id → issues ON DELETE CASCADE, page, updated_at; PK (user, issue_id))`
(migration 4 — the PK used to be just `issue_id`; old rows got `user = ''`), where `user` is the
account name from `config.yaml` (`''` = the anonymous reader with no accounts), and `page` is the
last read page, 1-based (the OPDS-PSE convention). Written via `UPSERT` with `MAX(page, new)`. A
scan fills in `file_pages` for new files and for old ones still at 0. Every progress-related query
(`ListSeries` aggregates, `ListIssuesInProgress`, `ReadingProgressFor`, …) takes `user`.

**Series from ComicInfo** (migration 5): the `issues.comicinfo_series` column stores the raw
`<Series>` value from the file, independent of the (editable) series row. `NULL` = a row from
before the migration, not checked yet, **or** an archive that couldn't be read (a zip/rar error) —
in both cases the next scan reads ComicInfo again (for old rows only for this reason; it doesn't
touch locked metadata) and fills the column; `''` = the archive was read fine but has no ComicInfo
or an empty `<Series>`, and every PDF. The column exists solely for the folder-splitting rule
(§6 point 2).

**Multiple libraries** (migration 12): the `series.library` column stamps a series with the root
path of the library it was scanned from (indexed); `scan_history.library` does the same for a scan
run. `''` means a pre-upgrade row not yet stamped — it still shows up correctly under "all
libraries" until its library is next scanned. Written by `FindOrCreateSeriesByFolder`/
`FindOrCreateSeriesByName` from each `library.Scanner`'s own root; read by `LibraryStats`,
`ListScanHistory` and `ListSeries` to scope the admin panel and the main-menu library switcher
(§4, §9) to one library or to all of them.

**Library names** (migration 13): the `library_names` table (`path` primary key, `name`) holds a
library's display-name override, set from the admin panel's per-library "Rename" field (`POST
/admin/libraries/{id}/name`, `Store.SetLibraryName`; `Server.libraryName` reads it, falling
back to the folder's own name — see §9). A runtime preference, not a `config.yaml` setting: a
rename applies immediately, with no restart and no file edit.

**Page reads** (migration 15): the `page_reads` table (`user`, `issue_id`, `page`, `day`,
`read_at`; primary key `(user, issue_id, page, day)`, cascades with the issue) logs individual
pages read, for the page-level statistics on `/stats`. `Store.RecordPageRead` inserts with `INSERT
OR IGNORE` keyed on the UTC `date('now')`, so a page counts once per day however often the reader
flips back to it; `read_at` is the first time that day. Written only by actual reading — the web
reader's `POST /issues/{id}/progress` and OPDS page streaming without `?track=0` — never by "mark as
read". OPDS clients that prefetch pages log them at fetch time, which can shorten the estimated
reading time. History starts with the migration; nothing is backfilled from `reading_progress`.

**Gap detection and releases** (migration 17): `cv_volume_issues(volume_id, cv_issue_id,
issue_number, name, cover_date, store_date, site_url; PK (volume_id, cv_issue_id))` caches ComicVine
issues; `cv_volume_sync(volume_id PK, synced_at)` marks a volume whose full issue list was fetched —
gap detection trusts only those, the release check adds partial rows without a stamp.
`series_follows(user, series_id → series ON DELETE CASCADE, follow; PK (user, series_id))` holds an
explicit follow (1) or unfollow (0); `app_meta(key, value)` holds `releases_checked_at`. Follow rule:
a series is followed when it has a `comicvine_volume_id` and the user follows it explicitly, or has
no explicit row and has any `reading_progress` for it. Gap rule: only plain integer numbers count
("055" = "55"); ComicVine series are compared against the cached list (issues dated in the future
are not missing; store date, falling back to cover date); other series are inferred between the
lowest and highest owned number and skipped when they are one-shots, under 80% integer numbers,
have fewer than 2 distinct numbers, or more than `2*owned+20` missing. `file_missing` issues count
as missing and are flagged "file disappeared"; a present copy of the same number wins.

**Story arcs and characters** (migration 18): `issues.comicinfo_extras` (NULL = ComicInfo
`Characters`/`StoryArc` not read yet, 1 = read; backfilled by the next scan) and
`issues.cv_extras_at` (NULL = ComicVine character/arc credits not fetched; backfilled in the scan's
ComicVine phase). `arcs(id, name, name_key, comicvine_id UNIQUE NULL, description, publisher,
image_url, comicvine_url, fetched_at NULL)` — `name_key` is the lower-cased, whitespace-collapsed
name; `arc_cv_issues(arc_id → arcs CASCADE, comicvine_issue_id, position, volume_id, volume_name,
issue_number, name, cover_date; PK (arc_id, comicvine_issue_id))` is the arc's full ComicVine list in
reading order, owned or not; `issue_arcs(issue_id → issues CASCADE, arc_id → arcs CASCADE,
arc_number NULL, source 'comicinfo'|'comicvine'; PK (issue_id, arc_id, source))`.
`characters(id, name, name_key, comicvine_id UNIQUE NULL)` and `issue_characters(issue_id,
character_id, source; PK (issue_id, character_id, source))`. Arcs and characters merge by
`name_key`; a ComicInfo-only row adopts the ComicVine id the first time ComicVine names it. Creators
have no table — they are split from `issues.writer` / `issues.artist` on each request
(`store.SplitCredits`).

**Recommendation dismissals** (migration 19): `recommendation_dismissals(user, series_id → series
ON DELETE CASCADE, created_at; PK (user, series_id))` — series a user marked "Not interested"; they
are left out of that user's recommendations until restored. Recommendations themselves are computed
on request (cached in memory for 5 minutes), nothing else is stored.

**Guided-view panel cache** (migration 20): `page_panels(issue_id → issues ON DELETE CASCADE, page
(0-based), rtl (0/1), file_size, mtime (unix s), version (`panels.Options.CacheVersion()` =
panels.Version×1000 + a 0..999 hash of the effective panel detection settings, §4), panels (JSON
list of {x,y,w,h} in 0..1); PK (issue_id, page, rtl))`. A row not matching the archive's current
size/mtime, the algorithm version or the configured options is recomputed on the next request, and
the issue's stale rows are dropped.

## 6. Library scanning

Started by a UI button (`POST /scan`), runs in a goroutine; the UI polls status (HTMX polling
`GET /scan/status` every 2s — a progress bar and file counter). Only one scan at a time per
library (a mutex plus an in-memory flag on each `library.Scanner`).

With multiple libraries configured (§4), each gets its own `library.Scanner` instance, one per
root path. `POST /scan?lib=` addresses one of them (a library ID) or `all` (every library,
one after another) — what the admin panel's per-library "Scan Library" and top "Scan All
Libraries" buttons post to. Before deciding which of the store's issues are missing, a scanner
filters the (store-wide) issue list down to files under its own root (`Scanner.underRoot`), so
scanning one library can't flag another library's files as missing or otherwise touch its catalog.

Algorithm:

1. `filepath.WalkDir` over the scanner's own library root (one of the configured libraries, §4),
   filtering by extension: `.cbz`, `.cbr`, `.pdf`.
2. **Assigning a series** (hybrid mode — folder, falling back to the file name):
   - a file in a subfolder → series = **the name of the nearest parent folder** (folder_path =
     the path relative to the library root); nested folders are allowed, only the immediate
     parent matters;
   - a file directly in the root → series from the **file name** (folder_path = NULL), the
     series created/found by name.
   - **A folder with several series** (pass 3, `Scanner.splitMixedFolders`, after file
     synchronization, before `ReconcileOneShots`): when the files currently on disk in *one*
     subfolder carry at least two distinct non-empty `<Series>` values in ComicInfo.xml (compared
     `TrimSpace`d, case-insensitively), the folder is "mixed". Only **issues still sitting in the
     folder's own series** are moved (`series.folder_path` = the file's directory); an issue that
     already lives in a virtual series is never touched again — that's what lets a manual rename
     (with a lock) or a ComicVine match of a split-out series survive further scans. Move target:
     first, the series another file of the same folder with the same (normalized) `Series` value
     already lives in (files added later join the renamed/matched series); failing that, a virtual
     series named after the value (`FindOrCreateSeriesByName`, `folder_path NULL`). Issues without
     ComicInfo, and ones whose `Series` equals the folder's name (case-insensitively), stay in the
     folder's series (a second "Mad Max" would just duplicate it; the value still counts when
     deciding whether the folder is mixed). The rule looks at the files physically present in the
     folder, so it's idempotent. A folder with a consistent `Series` value (even one different
     from the folder name), or with ComicInfo in only some files, is **not** split — folder =
     series remains the rule. Neither a metadata lock nor a ComicVine match protects against the
     first split (the lock covers metadata text). An emptied folder series stays in the database
     (lists hide series with no issues). Example: `Mad Max/` with "Mad Max: Fury Road" and
     "Mad Max: Fury Road: Max" → two series.
   - **Manual series merging** (series edit → "Merge into another series",
     `POST /series/{id}/merge`, `Store.MergeSeries`): every issue of the source series moves to
     the target (the target keeps its own metadata, only filling empty fields from the source),
     and the source is deleted. However the source used to be found — its `folder_path` (a
     folder series) or, for a virtual series, its `name` — is recorded as an alias pointing at the
     target (`series_folder_aliases` / `series_name_aliases`, migration 7); `FindOrCreateSeriesByFolder`/
     `FindOrCreateSeriesByName` check these tables before creating a new series. Without this, the
     next scan would no longer find an entry for that folder/name and would recreate it — silently
     un-merging the series that was just merged, on every scan. Aliases that used to point at the
     source (from an earlier merge) are repointed at the new target on a later merge, so merge
     chains (A→B, then B→C) also survive a scan.
3. **File name parsing** (extension stripped) — patterns tried in order:
   - `Title #012` → series "Title", number "012" (the old project's convention),
   - `Title 012 (2020)` → series "Title", number "012", year "2020",
   - `Title v2 015` → series "Title v2", number "015",
   - `Title 052 - Subtitle 1` → series "Title", number "052", issue title "Subtitle 1" — the
     number is the **first** number encountered (not the last), so a digit ending a subtitle
     (e.g. "Barbary Coast 1") isn't taken as the issue number instead of the real one right after
     the series name. A number that looks like a year (1900–2099) is skipped in favor of the next
     number in the name, if one exists (e.g. `2000 AD 1957` → series "2000 AD", number "1957", not
     "2000"),
   - no match → the whole name becomes the issue title, the number stays empty.
4. For a **new file**: insert a record; if it's CBZ/CBR, try reading `ComicInfo.xml` (overrides
   data from the file name, `metadata_source='comicinfo'`); extract the cover (the first image
   file in natural name-sort order) and save the thumbnail.
5. For an **existing file** (matched by `path`): refresh the size; re-read ComicInfo only when the
   record isn't `manual`/`locked`.
6. After walking the tree: records whose files weren't found get `file_missing=1` (never deleted —
   the user sees them and decides). Series with no issues left are hidden.
7. PDF: catalogued with metadata from the file name, a placeholder cover, `page_count=0`.

Once the goroutine finishes (`Scanner.run`, after the optional ComicVine follow-up phase — see §8),
it records the outcome as one row in `scan_history` (migration 9: started/finished time, found/
processed/missing counts, ComicVine updated/failed counts, the error if any; migration 14 adds
`added`/`added_bytes`, `restored` (was `file_missing`, seen again), `newly_missing` (not yet flagged,
now absent — `missing` stays the library's total), `series_added` (series of this library with an id
above `MAX(id)` taken before the walk), and the per-file problems the scan logged and carried on past —
walk/stat, add, refresh, ComicInfo and cover failures — as a JSON list in `problems`, capped at
`store.MaxScanProblems` (100) with the real total in `problem_count`; messages have the absolute path
stripped since the problem carries the relative one) — best-effort, a
write failure is logged but never fails the scan. This is what backs the admin panel's Scan History
section (§4); the in-memory `Status` struct alone would lose everything on restart.

## 7. ComicInfo.xml

Read from the archive (any location inside the CBZ/CBR, typically at the root). Field mapping (the
parser tolerates missing fields):

| ComicInfo.xml | issues / series |
|---|---|
| `Series` | series.name (only when creating a "virtual" series) |
| `Number` | issue_number |
| `Title` | title |
| `Summary` | summary |
| `Year`/`Month`/`Day` | release_date |
| `Writer` | writer |
| `Penciller` (fallback `Inker`) | artist |
| `Publisher` | publisher |
| `PageCount` | page_count (fallback: number of images in the archive) |

## 8. ComicVine integration

The client, in `internal/comicvine/`:

- The key comes from the config; no key → scrape buttons hidden/disabled with a tooltip.
- **Rate limiter**: at least 1s between requests (ComicVine's limit is 200/h per resource).
- **Rate limit reached** (HTTP 420/429 or `status_code` 107): the call fails with
  `ErrRateLimited` and the client pauses for 15 minutes (`RateLimitPause`) — every API call fails at
  once without a request until then; a new API key ends the pause. The scan's ComicVine phase stops
  at the first such error (nothing it did not get to counts as failed; it stays pending for the
  next scan) and the scan summary says "ComicVine limit reached — the next scan continues".
  Manual actions (fetch an issue or series, arc refresh, volume search, release check, key test)
  show "ComicVine's request limit has been reached — try again later (it resets within an hour)."
  instead of a pointer to the server log.
- **Scan phase stages**, shown in the scan indicator: "ComicVine: metadata X/Y" (issues of matched
  series without ComicVine data), "ComicVine: characters & story arcs X/Y" (credits backfill),
  "ComicVine: refreshing series & arcs…" (gap-detection lists, stale arcs; no count).
- 15s timeout, a custom `User-Agent`, treats `status_code != 1` as an error with a message.
- Endpoints: `search` (resources=volume), `volume/4050-{id}`, `issue/4000-{id}`. Fields fetched are
  narrowed with `field_list` (smaller responses).
- `GetVolumeIssues` (`/issues/?filter=volume:ID`, paginated, with dates — fills the gap-detection
  cache) and `RecentIssues` (`/issues/?filter=volume:ID1|ID2…,store_date:FROM|TO`, 40 volumes per
  request, paginated — the new-releases check, from 21 days back to 60 days ahead).
- Story arcs: `GET /issue/4000-{id}/` also fetches `character_credits` and `story_arc_credits`;
  `GET /story_arc/4045-{id}/` (`id,name,description,image,publisher,issues,site_detail_url`) gives the
  arc's issue list, completed with batched `/issues/?filter=id:1|2|…` (100 ids per request) for cover
  dates, volume and number. An arc is fetched once, refetched after 30 days or by the admin refresh.

The matching flow — **always with user confirmation** (the old project's biggest weakness: it
blindly took the first search result):

1. On the series page: "Match in ComicVine" → `POST /series/{id}/match` → a list of candidates
   (cover, name, publisher, start year, issue count) in an HTMX modal, each with an "Open page ↗"
   button (a link to `site_detail_url` on comicvine.gamespot.com, to verify the candidate before
   picking it) next to "Select".
2. The user picks one → `comicvine_volume_id` + `comicvine_url` (`site_detail_url` from the API)
   are saved on the series.
3. "Fetch metadata" on an issue (or "for all missing" on the series): given `comicvine_volume_id`,
   fetch the volume's issue list, match by `issue_number` (compared normalized: leading zeros
   trimmed), fetch the details, update the record (`metadata_source='comicvine'`,
   `comicvine_url`) and fetch the cover from ComicVine into the cache (replacing the archive
   thumbnail, since it's usually better). The saved `comicvine_url` (on series and issue) shows up
   as a "View on ComicVine ↗" link on the series page (action bar) and on the issue page.
4. Records with `metadata_locked=1` are skipped, with a note in the UI.
5. Undoing a match: "Remove match" on the series page (`POST /series/{id}/match/unlink`) clears
   `series.comicvine_volume_id` + `comicvine_url` (also the series' own `publisher`/`description`
   when it's unlocked — those can only have come from `EnrichSeriesFromComicVine`, since a manual
   edit always locks) and rebuilds every unlocked issue sourced from `comicvine` straight off the
   file itself: filename parsing plus its own `ComicInfo.xml`, if present — the same starting point
   a freshly scanned file gets (`library.ResetIssueMetadata`). That also re-extracts the issue's
   cover from the archive, undoing a ComicVine-downloaded one. Locked issues (manually edited) are
   left untouched. Separately, "Remove ComicVine match" on an issue
   (`POST /issues/{id}/scrape/unlink`) does the same single-issue rebuild; a locked issue is left
   untouched instead.

## 9. Web interface — views and routing

Shared layout: a header with the name and the search box. The "Scan Library" control and scan
status live in the admin panel (`/admin`), not the header. HTMX for: edit forms (modal/inline),
filters, scan progress, the ComicVine match dialog. Every view also works without JS (plain POST
forms) — HTMX only improves the UX.

**Library switcher.** With more than one library configured (§4), a dropdown in the top
navigation bar (`web/templates/layout.html`, the `multiLibrary` gate) lets the user pick one
library or "All libraries". `POST /library` (`lib=` a library ID — the same scheme `?lib=` uses
in the admin panel — or empty for "all") stores the choice in a `comicnest_library` cookie (1 year;
a raw filesystem path isn't a valid cookie value on Windows, hence the ID) and redirects back to
`/`; `Server.selectedLibrary` reads it, falling back to "all" when the ID no longer names a
configured library. The selection
scopes the home library grid and `/search` results (`Store.ListSeries`); every other view (series/
issue pages, the admin panel, OPDS) is unaffected. With 0 or 1 libraries configured, the switcher
is hidden entirely.

| Method and path | View / action |
|---|---|
| `GET /login` → `POST /login` (`name`, `password`, `next`) / `POST /logout` | login (only when the `users` table has at least one account; no accounts → redirect to `/`). The `withAuth` middleware: no session, GET → 303 to `/login?next=…`, other methods → 401; `/opds/*`, `/login`, `/logout`, `/static/*` are outside the gate. The username lives in the request context (`userFrom(r)`), shown in the layout as "👤 name" + "Log out" (`currentUser` bound per request on a template clone) |
| `GET /admin` (panel) → `POST /admin/users` (add) / `POST /admin/users/{id}/password` / `POST /admin/users/{id}/admin` (grant/revoke) / `POST /admin/users/{id}/delete` | account management — admin only (`requireAdmin`; before the first account: the anonymous visitor). The first account is always admin. The last admin cannot have their privileges revoked or be deleted |
| `POST /admin/missing/delete` | bulk-deletes every catalog record with `file_missing=1` (and its cached cover) — admin only; the button on `/admin` only shows up when at least one exists |
| `POST /admin/libraries` / `POST /admin/libraries/{id}/delete` | add a library folder (`path`; validated: existing directory, no duplicate or nesting) / remove one (its issues flagged missing; refused during its scan) — admin only, Configuration tab, applied at once (§4) |
| `GET /?sort=&filter=` | the series grid (cover, name, issue count, a green ✓ badge when every available issue is read); sort: name / recently added; filters: all / unread (no issue has real progress) / reading (there's real progress, not everything finished) / read (every available issue finished, ≥1 issue) / no ComicVine metadata (some issue sourced `filename` or `comicinfo`) / missing files (some issue `file_missing`). Aggregates computed in `ListSeries` (`LEFT JOIN reading_progress`, HAVING). Just opening and closing an issue (page 1 only) doesn't count as "real progress" — the threshold is page 2+, or an outright finish (a one-page issue) |
| `GET /series/{id}` | the series page: metadata + issue list (cover, number, title, date, size, metadata-source badge, a reading-progress bar under the cover + "read: p. X of N (P%)" / "✓ read") |
| `GET /series/{id}/edit` → `POST /series/{id}` | the series edit form (name, publisher, description) — admin only |
| `POST /series/{id}/match` / `POST /series/{id}/match/{volumeID}` | search ComicVine candidates / save the choice — admin only |
| `POST /series/{id}/scrape` | fetch ComicVine metadata for the series' unmatched issues — admin only |
| `GET /issues/{id}` | issue details (full metadata, a large cover; a "Read" / "Continue (p. X)" / "Read again" button for CBZ/CBR; with reading progress, a "Reading / Read — read X of N pages (P%) · last date" box with a bar, a "Read" row in the table; "Pages" shows `file_pages` falling back to `page_count`) |
| `GET /issues/{id}/edit` → `POST /issues/{id}` | the issue edit form (number, title, description, date, credits, publisher); saving sets `manual` + `locked` — admin only |
| `POST /issues/{id}/unlock` | remove the metadata lock — admin only |
| `GET /issues/{id}/read?page=N` | the in-browser reader (a separate `reader.html` template with no layout + `static/reader.js`): one page per screen, zoom (fit height / fit width / 20–400% scale with scrolling, remembered in `localStorage`), paging (arrow keys, Space/PageUp/PageDown, Home/End, clicking the left/right 30% of the screen, swipe, wheel when the page fits entirely, a slider), fullscreen, auto-hiding bars, preloading of neighbouring pages, ◂◂/▸▸ links on the bottom bar to the series' previous/next readable issue (no end-of-issue popup — the user leaves on their own; an earlier "End of issue" overlay was removed on request). Start page: `?page=` → progress (if < page count) → 1. CBZ/CBR present on disk only (404 for PDF/missing); no `file_pages` yet → counted and saved |
| `GET /issues/{id}/pages/{n}?track=0` | the same handler as OPDS; `track=0` (used by the reader, which preloads) does not record progress |
| `GET /issues/{id}/pages/{n}/panels[?rtl=1]` | guided view: `{"page":n,"panels":[{"x","y","w","h"},…]}` (normalized 0..1, reading order; a single `{0,0,1,1}` panel = no layout found, page normally). Detected on demand by `internal/panels` (gutter-based, no ML: grayscale ≤1200 px long side; gutter shade = dominant shade of the page frame, white/black/coloured, ≥30% of the frame must agree so one-sided bleeds are fine; tolerance tightened for flat digital gutters; flood fill from the frame; content eroded to cut balloon/art bridges over gutters; recursive XY-cut along bands ≥85% gutter (sensitivity-dependent; inside pieces whose art is largely gutter-coloured only clean bands bounded by straight panel edges); unsplittable pieces → solid connected components (overlapping/L layouts), else dark border lines of touching panels (light pages), else inner gutters of another colour; boxes contained in others merged, specks dropped, slivers merged, reading order by an XY-cut over the boxes; 0–1 / >20 panels or <20% coverage → full page; tuned by the panel detection settings, §4) and cached in `page_panels`; same login gate as the page endpoint; 404 for bad pages, unknown issues, missing files and non-CBZ/CBR. In the reader: ▦ / `g` toggles guided view (localStorage, default off); the fitted page is zoomed onto one panel at a time (CSS transform 0.3 s, none for `prefers-reduced-motion`, neighbours dimmed); next/prev step through panels and across pages; "panel i/n" badge, `v` / double-tap middle shows the whole page; zoom controls leave guided view; progress stays per page |
| `POST /issues/{id}/progress` (`page=`, 1-based) | explicit progress recording from the reader (a fetch after each page change, debounced 400ms, `sendBeacon` on leaving the page); `MAX` against the existing value, as in OPDS; 400 out of range; 204 |
| `POST /issues/{id}/read` / `POST /issues/{id}/unread` | mark an issue as read (progress = page count; an archive with uncounted pages gets counted now; an unknown page count is a flash error) / unread (clears progress). The `next` field (local paths only) returns to the list page; without it, redirect to the issue page with `?msg=` |
| `POST /issues/{id}/scrape` | ComicVine for a single issue — admin only |
| `GET /issues/{id}/cover` | the cached thumbnail (Cache-Control; a placeholder when none exists) |
| `GET /issues/{id}/download` | the comic file (`Content-Disposition: attachment`, the original name, `Content-Type` by extension: `application/vnd.comicbook+zip` / `-rar` / `application/pdf`) |
| `POST /scan` — admin only / `GET /scan/status` | start a scan / an HTMX progress partial |
| `POST /library` | set (or clear) the main menu's library selection — a `comicnest_library` cookie — and redirect to `/`; only meaningful with more than one library configured |
| `GET /gaps` / `GET /gaps.txt` | series with missing issues, most missing first, scoped by the library selector; `.txt` is a plain-text wishlist, one `Series: #12-14, #20` line per series |
| `GET /releases` | releases (store date) of followed series: this week (Monday-first), last week, upcoming (60 days); a hint without a ComicVine key |
| `POST /releases/check` | admin only: background, single-flight ComicVine check for new issues of followed series (also automatic, every `release_check_interval_hours`); redirects to `next` or `/releases` |
| `POST /series/{id}/follow` | toggles the user's follow state of a ComicVine-matched series (explicit; overrides the implicit "started reading" rule); redirects back |
| `GET /?filter=gaps` | the grid filter "has gaps" (series with missing issues; tiles show the missing count) |
| `GET /arcs` | story arcs with at least one owned issue (owned / total, read count, first cover); `?q=` filter; spans all libraries |
| `GET /arcs/{id}` | the arc's reading order: owned entries (reader link, read state) and missing ones (volume + number + cover date), counts, "Continue reading" to the first unread owned issue |
| `POST /arcs/{id}/refresh` | admin only: re-fetch the arc's issue list from ComicVine |
| `GET /characters` / `GET /characters/{id}` | character index (`?q=`, top 300 by issue count) / every present issue featuring the character, grouped by series |
| `GET /creators` / `GET /creators/{name}` | creator index (`?q=`) / a creator's issues by role (writer, artist) and series; `{name}` is the normalized name, path-escaped |
| `GET /recommendations` | "For you": per-user buckets of recommended series/issues with reasons (writers you like, characters you follow, continue a story arc, unfinished series, popular on this server), scoped by the library selector, plus the "Hidden from recommendations" list; the home page (page 1, unfiltered) shows a compact strip, the series page a "More like this" section |
| `POST /recommendations/dismiss` / `POST /recommendations/restore` | form `series` (+ optional `next`): hide a series from the user's recommendations / undo it; 404 for an unknown series |
| `GET /search?q=` | results by series name, title and issue numbers (LIKE) |
| `GET /static/...` | static assets from `embed.FS` |
| `GET /healthz` | a liveness probe (`ok`, no login) — Docker/orchestrators |

Filters on the series page and in the grid: all / no metadata (`metadata_source='filename'`) /
from ComicVine / missing files — the equivalent of all/scraped/unscraped in the old project.

## 9a. OPDS catalog (`opds_enabled: true`)

OPDS 1.2 (Atom) — a format supported by comic readers (Panels, Chunky, Moon+ Reader, Librera,
KOReader, Mihon via an extension). The whole catalog — feeds, covers and the files themselves —
lives under the `/opds` prefix, so HTTP Basic auth (accounts from the `users` table, §4) covers
everything a reader touches; the logged-in user lands in the request context, so `pse:lastRead`,
"Currently reading" and streaming progress are theirs. With no accounts the catalog is open (an
anonymous reader). The routes are always registered; while OPDS is switched off in the admin
panel (§4) they answer the catch-all 404, so the toggle applies without a restart.

With multiple libraries configured (§4), OPDS still serves one combined catalog across all of
them, regardless of the main menu's library selection — a deliberate scope decision, not a
limitation slated to be fixed.

Every feed carries an `<icon>` with the absolute address `/static/favicon.png` (192×192) — readers
show it next to the catalog name. The icon lives under `/static`, i.e. outside Basic auth, so a
reader fetches it even without credentials. The same artwork (`web/static/favicon.png`,
`favicon-32.png`, `favicon.ico`, `apple-touch-icon.png` — all scaled down from `imgs/logo.png`,
the icon's source) is also the favicon of the web pages: links in the layout's, login's and
reader's `<head>`, plus the `GET /favicon.ico` route (outside login, outside the request log).

| Path | Feed |
|---|---|
| `GET /opds` | the navigation root: "All series", "Currently reading", "Recently added", "Unread", "Read" + a `search` link |
| `GET /opds/series?page=N` | navigation: series alphabetically (50/page, `next`/`previous`, `opensearch:totalResults`); an entry is a `subsection` link to the series feed + the first issue's cover |
| `GET /opds/series/{id}?page=N` | acquisition: the series' issues in number order (excluding `file_missing`) |
| `GET /opds/recent?page=N` | acquisition: issues by `created_at DESC` (rel `sort/new`) |
| `GET /opds/reading` | acquisition, "Currently reading": issues from `reading_progress` whose last page is 2+ and below the page count (or the page count is unknown), by last read time (LIMIT 100). Page 1 alone (opened and closed) doesn't count as started reading |
| `GET /opds/read?page=N` | acquisition, "Read": issues whose last saved page reached the page count, by completion time descending (50/page) |
| `GET /opds/unread?page=N` | acquisition, "Unread": issues with no `reading_progress` entry for the given user, or with progress limited to page 1 alone (and unfinished), by date added descending (50/page) |
| `GET /opds/issues/{id}/pages/{n}?width=W` | page `n` (0-based) from a CBZ/CBR archive (OPDS-PSE); without `width`, the original file with its type by extension; with `width`, scaled down to W px (max 4000) and JPEG; fetching a page records progress `n+1` (`MAX` against the existing value); 404 out of range, for PDFs and for missing files |
| `GET /opds/search?q=` | acquisition: one flat list of issues by series name / title / number (LIMIT 200) |
| `GET /opds/opensearch.xml` | the OpenSearch description with the template `…/opds/search?q={searchTerms}` and an `<Image>` (the catalog icon) |
| `GET /opds/issues/{id}/file` | the same handler as `/issues/{id}/download` (Range/HEAD via `http.ServeFile`) |
| `GET /opds/issues/{id}/cover` | the same handler as `/issues/{id}/cover` |

**Page streaming (OPDS-PSE 1.2, `xmlns:pse="http://vaemendis.net/opds-pse/ns"`).** Every CBZ/CBR
issue with a known page count carries a link
`rel="http://vaemendis.net/opds-pse/stream" type="image/jpeg" href="…/opds/issues/{id}/pages/{pageNumber}?width={maxWidth}" pse:count="N"`,
plus — once it's been read — `pse:lastRead` (1-based) and `pse:lastReadDate` (RFC 3339). Readers
(Panels, Chunky, Librera, Moon+…) read pages without downloading the file and resume from
`lastRead`. Progress is generated server-side from page requests (readers don't report it any
other way) — prefetching a few pages ahead inflates it slightly; going back to an earlier page
never lowers it. Page count: `issues.file_pages` (the actual image entries in the archive, counted
during a scan — also for previously catalogued files — and lazily on first streaming), falling
back to metadata `page_count`. PDFs have no PSE link (no page rendering).

Issue entry: title `Series #number – title`, `author` from the `writer` field (split on commas),
`dc:publisher`, `dc:issued` (release date), `summary` (the description, or, when empty, "Art:
…"), an `http://opds-spec.org/acquisition` link with `type` by extension
(`application/vnd.comicbook+zip`, `application/vnd.comicbook-rar`, `application/pdf`), and
`image`/`image/thumbnail` links only when `cover_cached=1` (instead of a link to the placeholder
SVG). Links are **absolute** (scheme + `Host` from the request, honoring
`X-Forwarded-Proto/Host`), since some readers mishandle relative `href`s. The HTML layout adds a
`<link rel="alternate" type="…opds-catalog…">` (autodiscovery) and an "OPDS" badge in the header.

Client compatibility: Thorium Reader (3.5.x) validates the catalog address with `validator.isURL`
and `require_tld` (the `THORIUM_ISURL_REQUIRE_TLD_FALSE` build flag isn't set in official
releases), so it rejects `http://localhost:…` **before** sending the request ("Error accessing the
feed"), while IP addresses (`127.0.0.1`, a LAN IP) are accepted. Thorium handles Basic auth from
the `WWW-Authenticate: Basic` header (a login prompt, then `Authorization: Basic` on later
requests). That's why the startup message prints every reachable address (localhost + the IPv4 of
every interface when bound to `0.0.0.0`).

A Thorium limitation (noted, not worked around): it renders navigation entries as plain text with
no thumbnails, shows covers only for publications, and clicking a publication opens an info dialog
with no navigation into the catalog. An attempt at a "shelf" view (series as `rel="collection"`
groups with issues, single releases as publications) was tried and rolled back at the user's
request — it made a bigger mess than a plain list in Thorium.

## 9b. KOReader progress sync (`kosync_enabled: true`)

A server for KOReader's kosync plugin (the koreader-sync-server API) under `/kosync`; set "Custom sync server" to `http://<host>:<port>/kosync`. The routes are always registered and answer the catch-all 404 while sync is switched off; the toggle applies at once (§4). The `/kosync` paths are outside the web login gate and carry their own header auth.

| Route | Result |
|---|---|
| `GET /kosync/healthcheck` | 200 `{"state":"OK"}` (no auth) |
| `POST /kosync/users/create` | 403 `{"message":"Registration is disabled; ..."}` — accounts are admin-created |
| `GET /kosync/users/auth` | 200 `{"authorized":"OK"}` / 401 `{"message":"Unauthorized"}` |
| `PUT /kosync/syncs/progress` | body `{document, progress, percentage, device, device_id}` → 200 `{document, timestamp}`; 403 `{"message":"Invalid request"}` for a malformed body |
| `GET /kosync/syncs/progress/{document}` | `{document, progress, percentage, device, device_id, timestamp}` or `{}` |

**Auth.** Headers `x-auth-user` and `x-auth-key` (md5 hex of the password). bcrypt cannot verify an md5, so `users.kosync_key` stores the md5 whenever the plaintext is seen (web login, OPDS Basic auth, admin create / reset password) while kosync is enabled. Compared in constant time, case-insensitive. An account that has not logged in since enabling gets 401. With no accounts the endpoints are open and belong to the anonymous reader. The md5 is unsalted and equivalent to the password for `/kosync` only.

**Documents.** `issue_hashes(issue_id, md5_partial, md5_filename, file_size, mtime)`, filled by the scanner (backfill for issues without a row; recomputed when size or mtime changes). Partial MD5 = md5 over up to 1024 bytes read at offsets 0 and `1024<<(2i)` for i = 0..10, stopping at the first offset at or past EOF (KOReader `util.partialMD5`, whose i = -1 offset is 0 because of LuaJIT's 32-bit shift). Filename MD5 = md5 of the base name. A document id matches an issue by either hash; files present on disk win a collision.

**Progress.** `kosync_progress(user, document, progress, percentage, device, device_id, timestamp)` stores the last push per user and document id, in or out of the library. For a library issue the page (the `progress` string, else derived from `percentage`, clamped to the page total) goes to `reading_progress` (highest page kept) and `page_reads`; page ≥ total means finished. GET returns the user's `reading_progress` (`device` "ComicNest", `device_id` "comicnest", `percentage` = page/total) when it is strictly newer than the last push, else the stored push.

**Config.** `kosync_enabled` (default false), an admin-panel setting (Admin → Configuration, §4), `COMICNEST_KOSYNC_ENABLED`. The startup output prints the sync URL(s) when it is on.

## 10. Security and quality notes

- **The old project has a hardcoded ComicVine key in `Old/ComicsNest/apiProcessor.go`, and it's in
  git history — the key should be treated as leaked and revoked/replaced.**
- `html/template` instead of `text/template` (XSS escaping — ComicVine descriptions contain HTML;
  render it sanitized or as plain text).
- Files are only ever served by database `id` — never by a path from a request parameter (no
  path-traversal surface).
- One connection pool to SQLite for the whole app (not opened per request as in the old project);
  `PRAGMA journal_mode=WAL`, `busy_timeout`.
- Every handler error → log + an error page/partial; no `log.Fatal` at runtime.
- The server listens on `localhost` by default (a personal app, no auth).
