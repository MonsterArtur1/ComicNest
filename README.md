<p align="center">
  <img src="imgs/logo.png" alt="ComicNest logo" width="180">
</p>

<h1 align="center">ComicNest</h1>

<p align="center">Your comic collection as a personal web library — on your PC or NAS, in your browser and in your comic reader apps.</p>

---

ComicNest is a small self-hosted server for your comics. Point it at the folders where your
`.cbz`, `.cbr` and `.pdf` files live, and it builds a catalog of series and issues with covers,
metadata and reading progress.

- **Runs locally** — one program, one config file, no cloud account.
- **Read-only** — the app never modifies or reorganises your files.

## What it does

📚 **Scans your library**
Folders become series; issue numbers and years come from file names, and embedded
`ComicInfo.xml` metadata is picked up automatically. Re-scans find new and missing files
without duplicates.

🔎 **Fetches metadata from ComicVine**
Match a series once, then pull descriptions, credits, release dates and covers. Your own
edits are locked and never overwritten.

📖 **Reads comics in the browser**
A full-screen reader for CBZ/CBR with zoom, keyboard and touch paging, which resumes where you
left off. **Guided view** (▦ or `g`) goes panel by panel — made for reading on a phone.

📱 **Installs like an app on your phone**
Add it to the home screen on iOS or Android and it opens full-screen, with its own icon.

📲 **Serves an OPDS catalog**
For reader apps on phones and tablets (Panels, Chunky, Moon+ Reader, Librera, KOReader,
Thorium…) — browse, search, download, or stream pages straight from the server.

🗂️ **Builds reading orders for events**
Story arcs become reading orders across series: what you own, what's missing, how far you've
read, and a "Continue reading" button.

✨ **Recommends what to read next**
A "For you" page built from your own library — writers and characters you like, arcs you
started, series you left unfinished. Every suggestion says why.

🧩 **Shows what you're missing and what's new**
Gaps in each series ("Missing: #12–14"), a wishlist page, and new releases of the series you
follow.

🔄 **Syncs progress with KOReader**
Your page follows you between e-ink readers, the web reader and OPDS apps.

🌙 Dark theme, works without JavaScript.

## Screenshots

<p align="center">
  <img src="imgs/scrn1.jpg" alt="Library grid with covers, sorting and reading filters" width="800">
</p>
<p align="center"><em>The library: every series as a tile, with sorting and reading filters.</em></p>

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
      <br><em>On a phone, installed on the home screen.</em>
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

The `latest` pre-release is the newest build; numbered releases (`v1.2.0`) are the stable ones.

> Prefer Docker? Skip to [Running with Docker](#running-with-docker).

### 2. First run

1. Put the file in a folder of its own and start it (double-click on Windows, or run it from a
   terminal). The first start creates `config.yaml` next to it with working defaults.
2. Open **http://localhost:8080/** and go to the **⚙ Admin** panel.
3. Under **Configuration → Libraries**, add the folder with your comics.
4. On the **Library** tab, click **Scan Library**.

The first scan of a large collection takes a while (covers are extracted, pages counted); a
progress bar shows where it is. Later scans are much faster.

To use a different config file: `comicnest -config /path/to/config.yaml`.

### 3. Install on your phone

Open ComicNest in your phone's browser and add it to the home screen:

- **iPhone / iPad** — Safari → Share → **Add to Home Screen**.
- **Android** — Chrome → ⋮ → **Add to Home screen** / **Install app**. Chrome opens it as a
  full-screen app when the server is reached over HTTPS; over plain HTTP it adds a shortcut.

The server has to be reachable from your network — see `listen` below.

## Configuration

ComicNest is configured in two places.

### `config.yaml`

What the server needs before it starts. Changes need a restart. A commented example is in
[`config_example.yaml`](config_example.yaml).

```yaml
port: 8080          # HTTP port
listen: localhost   # "localhost" = this computer only; "0.0.0.0" = the whole local network
data_dir: ./data    # SQLite database and cover cache
```

> **Opening the server to your network.** Set `listen: 0.0.0.0` to reach ComicNest from
> phones, tablets and reader apps — and create an admin account first, otherwise anyone on the
> network can edit your library.

### Admin panel

Everything else lives in the admin panel (`/admin`), is stored in the database and applies
immediately.

| Setting | Where | What it does |
|---|---|---|
| Libraries | Configuration | Your comic folders, scanned recursively. Add or remove by path. |
| ComicVine API key | Configuration | Enables matching and metadata download. "Test Connection" checks it. |
| OPDS catalog | Configuration | Turns on `/opds` for reader apps. |
| KOReader sync | Configuration | Turns on `/kosync` for KOReader. |
| Series per page | Configuration | Library grid page size; 0 = everything on one page. |
| Panel detection | Configuration | Guided view sensitivity: `low`, `normal` (default) or `high`. |
| Automatic scan | Configuration → Schedule | Scans every library every N hours (default 6; 0 = off). |
| New issues check | Configuration → Schedule | Asks ComicVine for new issues of followed series every N hours (default 24; 0 = button only). |
| Accounts | Users | Logins with their own reading progress. |

**Libraries.** With several libraries you keep collections apart (e.g. Marvel / DC). Each gets
its own scan button, statistics and display name, and the top bar gets a library switcher.
OPDS always serves one combined catalog. Removing a library marks its issues missing — the
files are never touched.

**ComicVine.** Without a key everything else works; matching is simply disabled. Get a free
key at [comicvine.gamespot.com/api](https://comicvine.gamespot.com/api/).

**Panel detection.** `high` finds more panels on crowded or borderless pages but splits busy
art more often; `low` only trusts clean gutters. Two advanced overrides (gutter tolerance,
minimum panel area) are under "Advanced". Developers can inspect the detector with
`go run ./cmd/panelsdebug -out <dir> <archives or folders>`.

**Accounts.** Until the first account exists, ComicNest is open and treats you as an admin —
create one in `/admin` (it becomes an admin automatically). From then on the web UI and OPDS
apps ask for a login.

- Each account has its own progress, filters and "currently reading" list.
- Only admins can scan, edit metadata and use ComicVine.
- The last remaining admin can't be demoted or deleted.

### Environment variables

| Variable | Effect |
|---|---|
| `COMICNEST_PORT`, `COMICNEST_LISTEN`, `COMICNEST_DATA_DIR` | Override `config.yaml`. |
| `COMICNEST_CONFIG` | Path to `config.yaml`. |
| `COMICNEST_COMICVINE_API_KEY`, `COMICNEST_OPDS_ENABLED`, `COMICNEST_KOSYNC_ENABLED`, `COMICNEST_PAGE_SIZE`, `COMICNEST_PANEL_SENSITIVITY`, `COMICNEST_PANEL_GUTTER_TOLERANCE`, `COMICNEST_PANEL_MIN_AREA`, `COMICNEST_SCAN_INTERVAL_HOURS`, `COMICNEST_RELEASE_CHECK_INTERVAL_HOURS` | Force an admin panel setting. The field is then locked in the panel, and the value is never saved. |
| `COMICNEST_LIBRARY` | First library of a fresh install (the Docker image sets `/comics`). |

## Organising your comics

The preferred layout is **one folder per series**:

```
D:/Comics/
├── Batman/
│   ├── Batman #001.cbz
│   └── Batman #002.cbz
└── Saga/
    └── Saga 055 (2020) (Digital).cbz
```

- Loose files in the root folder are fine too; the series name then comes from the file name.
- Recognised patterns include `Title #012`, `Title 012 (2020)` and `Title v2 015`.
  Bracketed groups like `(Digital)` are ignored; a `(YEAR)` becomes the release year.
- A single unnumbered file in its own folder is a one-shot.
- Files in one folder with different `Series` in their `ComicInfo.xml` are split into
  separate series.

Metadata sources are ranked **file name → ComicInfo.xml → ComicVine → your manual edits**. A
scan or ComicVine update never overwrites a higher-ranked source, and a manual edit locks the
record (🔒) until you unlock it.

## Running with Docker

The image [`jaggred/comicnest`](https://hub.docker.com/r/jaggred/comicnest) is about 15 MB,
built for `linux/amd64` and `linux/arm64` (x86 servers, Raspberry Pi, ARM NAS units).
Tags: `latest` is the newest build; `1.2.0` / `1.2` / `1` are stable releases.

| Path in container | Purpose | Mount as |
|---|---|---|
| `/comics` | your comic library | read-only |
| `/config` | `config.yaml` | read-write |
| `/data` | SQLite database and cover cache | read-write, on a **local disk** (SQLite on SMB/NFS shares can corrupt) |

### docker-compose

Copy [`docker-compose.yml`](docker-compose.yml), change the comics path and `PUID`/`PGID`,
and run `docker compose up -d`.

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

**First start.** The container creates `config/config.yaml` and makes `/comics` the first
library. Open `http://<your-host>:8080/`, go to `/admin` and click **Scan Library**. More
collections? Mount them as more volumes (e.g. `/comics2`) and add them under
Configuration → Libraries.

**PUID / PGID.** The container starts as root, gives `/config` and `/data` to the user you
specify, then drops to that user — the linuxserver.io convention, so your files are owned by
you. Without them it keeps running as root.

| System | PUID / PGID |
|---|---|
| Synology | your account's UID (usually `1026`, check with `id <username>`) / `100` |
| Unraid | `99` / `100` |

**Updating.** `docker compose pull`, then `docker compose up -d`. Database migrations run
automatically.

## Reader apps (OPDS)

1. Tick **Enable OPDS catalog** in Admin → Configuration.
2. Make sure `config.yaml` has `listen: 0.0.0.0` (already the case in Docker).
3. Add a catalog in your reader app:

   ```
   http://<address-of-your-server>:8080/opds
   ```

The catalog offers **all series**, **currently reading**, **recently added** and **search**.
Readers that support page streaming (Panels, Chunky, Librera, Moon+ Reader…) open CBZ/CBR
issues straight from the server, resume at the last page, and share progress with the web
interface. PDFs are download-only.

- With accounts, the reader asks for a login and sees that user's progress.
- Thorium Reader refuses `localhost` — use `http://127.0.0.1:8080/opds` on the same computer.
- The server prints all working addresses when it starts.

### KOReader progress sync

Your position in a comic follows you between KOReader devices, the web reader and OPDS apps
(pages read in KOReader also count in "Your stats").

1. Tick **Enable KOReader progress sync** in Admin → Configuration.
2. Log in to the ComicNest web UI once with your account (needed once after enabling sync).
3. In KOReader: Tools → Progress sync → Custom sync server → `http://<host>:8080/kosync`,
   then **Login** with your ComicNest username and password. ("Register" is disabled —
   accounts are created by the admin.)
4. Leave document matching on "Binary" (default) or use "Filename"; both work. Files outside
   the library still sync between your KOReader devices.

> **Security note.** KOReader authenticates with an MD5 of your password, so while sync is on
> ComicNest also stores an unsalted MD5 for each account. Use a password you don't reuse, and
> put ComicNest behind HTTPS if it's reachable from the internet.

Progress from KOReader only moves ComicNest progress forward.
