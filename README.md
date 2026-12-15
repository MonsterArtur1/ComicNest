<p align="center">
  <img src="imgs/logo.png" alt="ComicNest logo" width="180">
</p>

<h1 align="center">ComicNest</h1>

<p align="center">Your comic collection as a personal web library — on your PC or NAS, in your browser and in your comic reader apps.</p>

---

ComicNest is a small self-hosted server for a personal comic library. Point it at the folder
where your `.cbz`, `.cbr` and `.pdf` files live, and it builds a catalog of series and issues
with covers, metadata and reading progress. Everything runs locally: one program, one config
file, no cloud account. Your library is **read-only**, the **app didin't modify** or reorganise your library. 

**What it does**

- **Scans your library** — folders become series, issue numbers and years are read from file
  names, and metadata embedded in the archives (`ComicInfo.xml`) is picked up automatically.
  Re-scanning finds new and missing files without creating duplicates.
- **Shows covers** taken from the first page of each archive, cached on disk.
- **Fetches metadata from ComicVine** — match a series to a ComicVine volume, then pull
  descriptions, publishers, release dates and cover art for a single issue or the whole series.
  Anything you edit by hand is locked and never overwritten by automatic updates.
- **Lets you browse and search** — a series grid with sorting, filters (unread, in progress,
  finished, missing ComicVine data, missing files) and pagination, series pages, issue details
  and direct downloads.
- **Reads comics in the browser** — a full-screen page reader for CBZ/CBR with zoom, keyboard,
  mouse and touch paging. It resumes where you left off and shares progress with your reader
  apps.
- **Guided view** — read panel by panel on a phone: the reader finds the panels on each page and
  zooms and pans from one to the next, then on to the next page. Panel detection runs on the
  server (pure Go, cached per page); pages without a clear panel layout read normally. Toggle it
  with ▦ in the reader toolbar or the `g` key. If it misses panels or splits too eagerly on your
  comics, tune the panel detection sensitivity in Admin → Configuration.
- **Serves an OPDS catalog** for comic reader apps on phones and tablets (Panels, Chunky,
  Moon+ Reader, Librera, KOReader, Thorium…). Readers can browse, search, download, or stream
  pages straight from the server without downloading the file.
- **Builds reading orders for events** — story arcs from ComicInfo (`StoryArc`) and ComicVine
  become reading orders across series (`/arcs`): what you own ✅, what's missing ⬜, how far you've
  read, and a "Continue reading" button that jumps to the next issue, whichever series it's in.
- **Character and creator pages** — click a character, writer or artist on an issue page to see
  every issue in your library they appear in, grouped by series, with your read state
  (`/characters`, `/creators`).
- **Recommends what to read next** — a "For you" page and home-page strip built from your own
  library, with no external services: more from writers and artists you read, characters you
  follow, the next issue of a story arc you started, series you left unfinished, and series other
  readers on the server finished. Every tile says why ("Because you read Saga — same writer: Brian
  K. Vaughan"); "Not interested" hides a series (restorable). Series pages get "More like this".
- **Shows what you're missing and what's new** — every series page says "Owned 37 of 42 ·
  Missing: #12–14, #20" (from the ComicVine issue list, or inferred from issue numbers), a
  "has gaps" grid filter and a wishlist page (`/gaps`, plus `/gaps.txt` to take shopping). Series
  you follow get a "New releases" strip on the home page and a `/releases` page with this week,
  last week and upcoming issues. Nothing is ever downloaded — it's a list, not a grabber.
- **Syncs progress with KOReader** — ComicNest doubles as a KOReader sync server, so your
  page follows you between e-ink readers, the web reader and OPDS apps (and counts in your stats).
- **Supports several users** — accounts (with separate reading progress) created from an
  in-browser admin panel, used by both the web interface and the OPDS catalog. Editing
  metadata, scanning the library and ComicVine search are admin-only; everyone else can
  browse, read and track their own progress.
- Dark theme, works without JavaScript.

## Screenshots

<p align="center">
  <img src="imgs/scrn1.jpg" alt="Library grid with covers, sorting and reading filters" width="800">
</p>
<p align="center"><em>The library: every series as a tile, with sorting, reading filters</em></p>

<table>
  <tr>
    <td align="center" width="50%">
      <img src="imgs/scrn2.jpg" alt="Series page with the list of issues">
      <br><em>A series: description from ComicVine, issue list with metadata source.</em>
    </td>
    <td align="center" width="50%">
      <img src="imgs/scrn3.jpg" alt="Issue details with cover and metadata">
      <br><em>An issue: cover, summary, credits, file details and actions.</em>
    </td>
  </tr>
  <tr>
    <td align="center" width="50%">
      <img src="imgs/scrn4.png" alt="Library grid on a mobile phone, with a favorites filter">
      <br><em>Mobile view: the library grid installed as a web application or page.</em>
    </td>
    <td align="center" width="50%">
      <img src="imgs/scrn5.jpg" alt="Admin panel with library statistics and configuration">
      <br><em>Admin panel: library statistics, configuration.</em>
    </td>
  </tr>
</table>

<p align="center">
  <img src="imgs/guided-view.webp" alt="Guided view: the reader zooms and pans from one panel to the next" width="427">
</p>
<p align="center"><em>Guided view: the reader moves panel by panel, then on to the next page.</em></p>

## Getting started

### 1. Download

Grab the file for your system from the **Releases** page on GitHub:

| System | File |
|---|---|
| Windows | `comicnest-windows-amd64.exe` |
| Linux (x64) | `comicnest-linux-amd64` |
| Linux (ARM, e.g. Raspberry Pi) | `comicnest-linux-arm64` |
| macOS (Apple Silicon) | `comicnest-darwin-arm64` |

The `latest` pre-release is always the newest build; numbered releases (`v1.2.0`) are the
stable ones. Prefer Docker? Skip to [Running with Docker](#running-with-docker).

### 2. First run

Put the file in a folder of its own and start it (double-click on Windows, or run it from a
terminal). The first start creates `config.yaml` next to it with working defaults.

Now open **http://localhost:8080/** in your browser and open the **⚙ Admin** panel. Under
**Configuration → Libraries** add the folder with your comics, then click **Scan Library** on the
**Library** tab. The first scan of a large collection takes a while, because covers are
extracted and pages counted; a progress bar shows where it is. Later scans are much faster.

To start with a different config file location, run `comicnest -config /path/to/config.yaml`.

### 3. Configuration

`config.yaml` holds only what the server needs before it starts: port, network interface and
data folder. A fully commented example is in the
repository as [`config_example.yaml`](config_example.yaml); you can copy it and edit. The keys:

```yaml
port: 8080                    # HTTP port of the server
listen: localhost             # "localhost" = this computer only; "0.0.0.0" = the whole local network (needed for OPDS reader apps)
data_dir: ./data              # runtime data: SQLite database and cover cache
```

Everything else is set from the browser, in the admin panel at `/admin`, and kept in the
database: user accounts, and in **Admin → Configuration** the library folders, the ComicVine
API key, the OPDS catalog and KOReader sync switches, series per page and Guided View panel
detection. A few things worth
knowing:

- **Libraries.** Admin → Configuration → Libraries lists your comic folders; add one by its path
  on the server (scanned recursively for cbz / cbr / pdf) or remove one — at once, no restart.
  Add several to keep separate collections apart (e.g. Marvel/DC, or your comics vs. someone
  else's): each library gets its own scan button, statistics, scan history and display name
  ("Rename") on the Library tab, plus a dropdown in the top bar to browse one library or all of
  them. OPDS is unaffected either way: it always serves one combined catalog. Removing a library
  marks its issues missing (the files are not touched); clean them up in Missing files, or add the
  folder again and rescan to get them back. A folder inside another library is refused.

- **Opening the server to your network.** By default ComicNest listens on `localhost` only.
  Set `listen: 0.0.0.0` to reach it from phones, tablets and other computers. If you do that,
  create an admin account first, otherwise anyone on the network can edit your library.
- **Admin → Configuration.** The ComicVine API key (with a "Test Connection" button, so a bad
  key is caught before it's saved), the OPDS catalog and KOReader sync switches, series per
  page and Guided View panel detection. Every change applies at once — no restart. These used to
  be `config.yaml` keys (`library`/`libraries`, `comicvine_api_key`, `opds_enabled`,
  `kosync_enabled`, `page_size`, the `panel_detection` section): if your file still has them, the
  first start moves their values into the database and the log asks you to delete them from the
  file; after that they are ignored. Editing `config.yaml` itself (`port`, `listen`, `data_dir`)
  still needs a restart.
- **User accounts and the admin panel.** Until you create the first account, ComicNest runs
  wide open and treats you as an anonymous admin, so you can visit `/admin` and create one —
  it becomes an admin automatically. From then on the web UI asks for a login, and OPDS reader
  apps ask for the same name and password. Each account has its own reading progress: progress
  bars, "read" marks, filters and the "currently reading" list are personal. Only admin accounts
  can scan the library, edit series/issue metadata, or search/match ComicVine; other accounts
  can browse, read and track their own progress. The admin panel also shows each account's last
  login time and lets you promote, demote, reset the password of, or delete an account (the
  last remaining admin is protected from demotion/deletion).
- **ComicVine.** Without a key everything works, but matching and metadata download are
  disabled and the interface says so. Get a free key at comicvine.gamespot.com/api.
- **Guided View panel detection** (Admin → Configuration). Sensitivity is `normal` by default;
  `high` splits more aggressively (more panels found on crowded or borderless pages, more false
  splits on busy art), `low` only trusts clean gutters. Under "Advanced" there are two overrides:
  gutter tolerance (how far a pixel may be from the gutter colour, 0..128, 0 = automatic) and
  minimum panel area (fraction of the page, 0 = the sensitivity's default). Changes apply at
  once; pages already analysed are re-detected as they are opened. Developers can inspect the detector on their own
  comics with `go run ./cmd/panelsdebug -out <dir> <archives or folders>` (overlay PNGs; `-eval`
  scores it against a hand-made ground-truth file).
- **Environment variables.** Every `config.yaml` key can be overridden with `COMICNEST_<KEY>`
  (for example `COMICNEST_LISTEN=0.0.0.0`), and so can the admin panel's settings
  (`COMICNEST_COMICVINE_API_KEY`, `COMICNEST_OPDS_ENABLED`, `COMICNEST_KOSYNC_ENABLED`,
  `COMICNEST_PAGE_SIZE`, `COMICNEST_PANEL_SENSITIVITY`, `COMICNEST_PANEL_GUTTER_TOLERANCE`,
  `COMICNEST_PANEL_MIN_AREA`) — such a field is then locked in the admin panel, and its environment
  value is never saved anywhere. `COMICNEST_LIBRARY` is different: it only names the first
  library of a fresh install (the Docker image sets `/comics`) and is ignored once libraries
  exist. `COMICNEST_CONFIG` sets the config file path. Values from the environment win over the
  file and the database. This is what the Docker
  image uses, but it works anywhere.

### 4. Organising your comics

The preferred layout is **one folder per series**:

```
D:/Comics/
├── Batman/
│   ├── Batman #001.cbz
│   └── Batman #002.cbz
└── Saga/
    └── Saga 055 (2020) (Digital).cbz
```

Loose files in the root folder are fine too; the series name is then taken from the file
name. Recognised patterns include `Title #012`, `Title 012 (2020)` and `Title v2 015`.
Bracketed groups after the number, such as `(Digital)`, are ignored, and a `(YEAR)` becomes
the release year. A single unnumbered file in its own folder is treated as a one-shot. If the
files in one folder carry different `Series` values in their `ComicInfo.xml`, they are split
into separate series accordingly (a folder whose files all agree stays one series).

Metadata sources are ranked: **file name → ComicInfo.xml → ComicVine → your manual edits**.
A scan or a ComicVine update never overwrites data from a higher-ranked source, and a manual
edit locks the record (🔒) until you unlock it.

## Running with Docker

The image `jaggred/comicnest` (on [Docker Hub](https://hub.docker.com/r/jaggred/comicnest)) is about 15 MB and is built for `linux/amd64`
and `linux/arm64`, so it runs on x86 servers, Raspberry Pi and ARM-based NAS units. Tags:
`latest` is the newest build, `1.2.0` / `1.2` / `1` are stable releases.

The container uses three directories:

| Path in container | Purpose | Mount as |
|---|---|---|
| `/comics` | your comic library | read-only |
| `/config` | `config.yaml` | read-write |
| `/data` | SQLite database and cover cache | read-write, on a **local disk** (SQLite on SMB/NFS shares can corrupt) |

### docker-compose

Copy [`docker-compose.yml`](docker-compose.yml) from the repository, change the comics path
and the `PUID`/`PGID` values, and run:

```
docker compose up -d
```

```yaml
services:
  comicnest:
    image: jaggred/comicnest:latest
    container_name: comicnest
    ports:
      - "8080:8080"
    volumes:
      - /path/to/your/comics:/comics:ro
      - ./config:/config
      - ./data:/data
    environment:
      # PUID: "1026"          # run as this user — see below
      # PGID: "100"
      TZ: Europe/Warsaw
      # Optional overrides; anything set here beats config.yaml and the admin panel:
      # COMICNEST_COMICVINE_API_KEY: ""
      # COMICNEST_OPDS_ENABLED: "true"
    healthcheck:
      test: ["CMD", "/comicnest", "-healthcheck"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 10s
    restart: unless-stopped
```

**PUID / PGID.** The container starts as root, gives ownership of `/config` and `/data` to
the user you specify, and then drops to that user before opening anything — the same
convention as linuxserver.io images, so your files end up owned by you, not by root. On a
Synology NAS use the UID of your account (usually `1026`; check with `id <username>` over
SSH) and GID `100` (the `users` group). On Unraid use `99` / `100`. If you leave both out,
the container keeps running as root.

**First start.** The container creates `config/config.yaml` with the right paths already
filled in (`listen: 0.0.0.0`, `data_dir: /data`), and `/comics` becomes the first library. Open
`http://<your-host>:8080/` — you'll be an anonymous admin until you create your first account —
then `/admin`: click **Scan Library**, and add your ComicVine key under **Configuration** if you
want ComicVine features (no restart needed). To serve more collections, mount them as more
volumes (e.g. `/comics2`) and add them under Configuration → Libraries.

**Updating.** `docker compose pull` followed by `docker compose up -d`. Database migrations
run automatically on start.

## Reader apps (OPDS)

Tick **Enable OPDS catalog** in Admin → Configuration (it applies at once), make sure
`config.yaml` has `listen: 0.0.0.0` (already the case in Docker), and add a catalog in your
reader app with the address:

```
http://<address-of-your-server>:8080/opds
```

The catalog offers **all series** with covers, **currently reading**, **recently added** and
**search**. Readers that support page streaming (Panels, Chunky, Librera, Moon+ Reader…) open
CBZ/CBR issues directly from the server without downloading the file, resume at the last page,
and their progress shows up in the web interface as well. PDFs are download-only.

If you created accounts in the admin panel, the reader will ask for a login and see that
user's progress. On the
same computer (for example Thorium Reader on a PC) use `http://127.0.0.1:8080/opds` — Thorium
refuses `localhost`. The server prints all working addresses when it starts.

### KOReader progress sync

ComicNest can act as a KOReader sync server, so your position in a comic follows you between
KOReader devices and the web reader / OPDS apps (pages you read in KOReader also count in
"Your stats").

1. Tick "Enable KOReader progress sync" in Admin → Configuration (it applies at once; or set
   `COMICNEST_KOSYNC_ENABLED=true`).
2. Log in to the ComicNest web UI once with your account (existing accounts must do this after
   enabling sync).
3. In KOReader: Tools → Progress sync → Custom sync server → enter
   `http://<host>:8080/kosync`, then Login with your ComicNest username and password.
   "Register" is disabled — accounts are created by the admin.
4. Leave document matching on "Binary" (default) or use "Filename"; both are recognized. Files
   that aren't in the library still sync between your KOReader devices.

Caveats: KOReader authenticates with an MD5 of your password, so while sync is enabled
ComicNest stores an unsalted MD5 verifier for each account in addition to the normal bcrypt
hash — use a password you don't reuse, and put ComicNest behind HTTPS if it is reachable from
the internet. Progress from KOReader only moves ComicNest progress forward; page statistics
count the page reported at each sync.
