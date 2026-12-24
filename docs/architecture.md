# Architecture

dumps has three parts: a bash CLI that runs on your machine, a Go binary (`dumpsd`) that runs on the server, and two browser scripts that `dumpsd` injects into published pages. The CLI only ships raw HTML. Everything that changes the state of the server (inject the bar, activate, build home and listing) is done by `dumpsd`, the single writer.

## Components

| Part | Where | Job |
|------|-------|-----|
| `cli/dumps` | your machine | Validates the source, renders the thumbnail, ships raw HTML over ssh/rsync (or copies locally), calls `dumpsd` |
| `dumpsd` | server | `prepare` injects bar, footer and Open Graph; `unprepare` takes them back out (used by `dumps pull`); `activate` swaps a dump in atomically; `render` writes home and listing; `apply` runs admin actions from the CLI; `serve` is the admin HTTP API (see [configuration.md](configuration.md)) |
| `web/dumps-bar.js` | browser | Defines `<dumps-bar>` (share button, clean mode) and `<dumps-footer>` (authors) |
| `web/dumps-ga.js` | browser | Appended to the bar when `DUMPS_GA_ID` is set; loads GA4 and reports `share` and `dumps_clean_mode` |
| `agents/` | your machine | The `dump-this` skill and the `/dump-this` command, linked by `dumps install-agent` ([agent.md](agent.md)) |
| `site/` | GitHub Pages | The project landing page, published at https://grippado.github.io/dumps/ |
| Reverse proxy | server | Serves `dumps/` to the public (Caddy example in `deploy/Caddyfile`), and the admin listener |
| Tunnel | server | Exposes the proxy to the internet (cloudflared example in `deploy/cloudflared.yml`) |

In production the proxy serves the files, and `dumpsd serve` only answers the admin API (`/_dumps/api/*`) and `/healthz`. In a container, the proxy is a sidecar in the same pod and `dumpsd` keeps its loopback bind, or `--listen-any` opens the bind when the auth mode verifies identity ([container.md](container.md)). With `--static --auth jwt --serve-dumps`, `dumpsd` serves `dumps/` itself and authorizes every read: a dump is readable by its owner or an admin, and a denied read is a 404 identical to a missing id (see [security.md](security.md)). In local mode, `dumps serve-local` turns on `--static` and `dumpsd` serves everything on loopback, with the dumps and the admin on two different origins ([local.md](local.md)).

The CLI only uploads into `dumps-staging/` and temporary files in `dumps-meta/`. `dumpsd` is the only writer of the public `dumps/` folder, the manifests and the listing.

## Server directory layout

All paths are relative to `DUMPS_ROOT` (default: the ssh home directory; in local mode, `~/.local/share/dumps`).

```text
bin/dumpsd                  the server binary
dumps/                      public docroot
  index.html                home page (written by render)
  manifest.webmanifest      web app manifest (written by render)
  <id>/                     one folder per dump
  _/dumps-bar.js            bar, footer and optional GA4 script, shared by all dumps
  _/thumbs/<id>.jpg         thumbnails
  _/*.png, _/*.svg          favicon and app icons (written by render)
dumps-meta/
  <id>.json                 manifest of each dump
  .site.json                optional site config (see configuration.md)
  .render.lock              flock file
dumps-staging/              uploads before activation
admin/                      private listing (index.html), name set by listing_dir
```

The public proxy serves only `dumps/`. The manifests, staging area and listing directory are never under it. The folder `_` holds shared assets and cannot be a dump id, because ids must start with a letter or a digit.

A manifest looks like this:

```json
{
  "v": 1,
  "id": "abc",
  "title": "My page",
  "kind": "file",
  "entry": "index.html",
  "source_name": "page.html",
  "bytes": 2048,
  "created": "2026-01-01T10:00:00-0300",
  "updated": "2026-01-01T10:00:00-0300",
  "url": "https://dumps.example.com/abc/",
  "machine": "laptop",
  "bar": true,
  "footer": true,
  "authors": [{ "name": "Ada Lovelace", "url": "https://example.com" }],
  "thumb": true,
  "archived": false,
  "title_locked": false,
  "source": "cli"
}
```

`kind` is `file` or `dir`. `source` is `cli` or `agent`: `dumps publish --source agent` stores `agent`, and a republish without the flag keeps the previous value. Manifests written before this field existed have no `source`. `thumb_v` exists only after `dumps thumb`: it versions the image link on the home, because `updated` does not change there. `thumb_auto` marks the generic cover drawn by `dumpsd` when a publish over HTTPS or MCP brings no image. A dump published over HTTPS also has `publisher`, the identity the login mode returned (see [Publish flow over HTTPS](#publish-flow-over-https)).

## Publish flow

`dumps publish <file|folder>` does the following.

1. **Validate locally.** The source must exist, be a `.html`/`.htm` file or a folder with `index.html`, must not be inside (or contain) a path in `DUMPS_BLOCKED_PATHS`, and symlinks in a folder must stay inside it. The id must match `^[a-z0-9][a-z0-9-]{0,62}$`.
2. **Preflight.** Checks `DUMPS_URL`, reaches the server (exit 3 if not), runs `bin/dumpsd version` (exit 4 if missing, a warning if it differs from the repo), and runs `bin/dumpsd capabilities`. `prepare` and `activate` are required (and `unprepare` for `dumps pull`), otherwise exit 4 with a hint to run `dumps install-dumpsd`.
3. **Id.** Uses `--id`, or generates 10 random characters from `a-z2-7` and retries up to 3 times if the id is taken. Republishing the same id replaces the dump and keeps `created`, the archived state, a renamed title and the `source`.
4. **Build the bundle.** Copies the content to a temp dir (`rsync -aL`, skipping `.DS_Store` and `.git/`), builds `dumps-bar.js` (plus the GA4 snippet when `DUMPS_GA_ID` is set) and renders a 640px JPEG thumbnail with headless Chrome. If the thumbnail fails, a warning is printed and the home uses a placeholder.
5. **Stage.** Clears `dumps-staging/<id>` on the server, then uploads the content to `dumps-staging/<id>/`, the bar to `dumps-staging/<id>.bar.tmp`, the manifest to `dumps-meta/.<id>.json.tmp` and the thumbnail to `dumps-staging/<id>.thumb.tmp`. Nothing public changes yet.
6. **Prepare.** `dumpsd prepare` reads a JSON spec on stdin and edits the staged files: it injects `<dumps-bar>` and the script tag after `<body>`, `<dumps-footer>` before `</body>`, and Open Graph and Twitter card meta tags in the `<head>`, in every `.html`/`.htm` file (UTF-16 files are skipped, existing tags are respected). It also writes the final byte count into the manifest.
7. **Activate.** The CLI runs `dumpsd activate <id>`. Under the lock, it backs up the current content, manifest, bar and thumbnail (`dumps-staging/<id>.old` and friends), then renames staging into `dumps/<id>`, moves the manifest, bar and thumbnail into place and re-renders home and listing. The lock is taken by `dumpsd` itself, so the server needs no `flock` command and a macOS server works.
8. **Rollback.** If any step of the swap or the render fails, `activate` restores the backups, removes the staging leftovers, re-renders and exits 4 ("previous version restored"). On success the backups are deleted.
9. **Result.** The CLI prints the dump URL: `<DUMPS_URL>/<id>/`.

If the CLI fails or is interrupted before activation, a trap removes the staging files and prints that nothing changed. If the connection drops during activation, the CLI exits 4 with an uncertain state and asks you to check with `dumps list`.

## Publish flow over HTTPS

With `DUMPS_TRANSPORT=https` the CLI never touches ssh. It validates the source and builds the thumbnail as above, then sends one `multipart/form-data` request to `<DUMPS_ADMIN_ORIGIN>/_dumps/api/publish` with the `tar.gz` of the content, the optional thumbnail and a JSON `fields` part.

1. **Gates.** The server checks the login, `POST`, the exact `Origin`, and that `serve --publish` is on (otherwise `404`). The upload has a body cap, a total timeout and an idle timeout, set per request.
2. **Receive and extract.** The parts are streamed to a per-request folder `dumps-staging/.upload-*`, then the bundle is extracted there, outside the lock, with the checks listed in [configuration.md](configuration.md#publishing-over-https).
3. **One lock acquisition.** Under the lock the server checks that the installed bar exists (`409` otherwise), resolves the id (generating one when absent), reads the previous manifest, builds the manifest and the `prepare` spec itself, clears stale files of its own staging names, moves the bundle into `dumps-staging/.pub-<id>` (not the `<id>` folder an ssh publish uses), runs `prepare`, then activates (the same swap code as over ssh) with the same backup and rollback.
4. **Answer.** `{"ok":true,"id","url","bytes"}`.

The shared bar `dumps/_/dumps-bar.js` is never taken from the request: it runs inside every dump, and a publisher credential must not be able to replace it. The publish uses the bar already installed, and its hash is the `?v=` of the injected script tag. The manifest gets one extra field, `publisher`, with the authenticated identity; the home and the listing do not show it.

`dumps list`, `archive`, `unarchive`, `edit`, `thumb`, `rm`, `regen`, `verify`, `pull`, `install-dumpsd`, `rollback-dumpsd` and `serve-local` still need ssh and refuse to run on this transport.

## Pull flow

`dumps pull <id>...|--all --from <destination>` copies dumps from a remote destination into the local dumps. It is one way and one time: after it the local instance is the source again.

1. **Read the source.** A child `dumps --to <destination>` lists the manifests (over ssh, or from a second local root) and, for the chosen ids, copies `dumps/<id>/` and the manifest into a temporary folder. The ids come from the remote manifests and are validated before they are used in a path; symlinks are not copied. An `https` source is refused (exit 1): that transport has no read endpoint.
2. **Plan.** Against the local manifests: `--all` keeps the ids missing locally, an explicit id that exists locally is skipped unless `--force`, and an id missing on the remote exits 1 before anything is written. `--dry` stops here.
3. **Undo the injection.** The disk of the source only holds the HTML after `prepare` (bar, footer, Open Graph and the script tag), there is no raw copy. The local `dumpsd unprepare --dir <copy> --url <manifest url>` removes exactly what `prepare` writes and that carries the source URL, so the republish does not stack a second bar and does not keep the remote URL in `og:url`. The CLI then checks the result: if the HTML still has an injected bar or footer element (one that carries a `dump-url`), the injected script tag, the remote thumbnail URL or the remote `og:url`, that id fails and is not published.
4. **Publish locally.** Each id goes through `dumps publish --id <id>` into the local instance (stage, `prepare`, `activate`, with the same backup and rollback), with the title (when it was set by hand or differs from the HTML `<title>`), `--no-bar`, `--no-footer`, authors and `source` of the remote manifest, and `--hidden` when the remote is archived. When the remote is active and the local dump was archived, `dumps unarchive` follows. The local `dumpsd` is the only writer; the CLI never writes manifests. A failure on one id (read or publish) is counted and the next id goes on; the exit code is 3 when every failure was a lost connection and 4 otherwise.

## Single writer and the lock

`render`, `activate`, the HTTPS publish and every admin action (`archive`, `unarchive`, `title`, `thumb`, `delete`) take an exclusive `flock` on `dumps-meta/.render.lock` and wait up to 60 seconds. This serializes concurrent publishes and admin clicks. Home and listing are written to a temporary file in the target directory, synced and renamed, so a reader never sees a half-written page. `dumpsd` ignores SIGHUP so a dropped ssh session does not kill it mid-write.

`render --no-lock` exists for callers that already hold the lock. Do not use it day to day.

Because `flock` is used, `dumpsd` targets Unix systems (Linux, macOS, Android).

## Admin flow

The admin page is the private listing at `<DUMPS_LIST_URL>`. In production the default is `<DUMPS_URL>/_dumps/` unless you set `DUMPS_LIST_URL` to the admin host. In local mode it is `http://localhost:8091/_dumps/`. Its buttons call `POST /_dumps/api/<archive|unarchive|title|delete>` with `{"id": "..."}` (plus `"title"` for `title`).

1. The browser reaches the admin host. Your login layer (Cloudflare Access, Tailscale, or an OIDC or IAP proxy with `--auth jwt`) authenticates the user.
2. The proxy sends `/_dumps/api/*` to `dumpsd serve` on `127.0.0.1:8090` and serves `/_dumps/*` from the listing directory.
3. `dumpsd` verifies the identity, the `Origin` header, the content type and the body ([auth.md](auth.md)), then (with `--auth jwt`, the role of the caller) changes the manifest under the lock and re-renders. If the render fails, the previous manifest is restored.

In local mode there is no proxy: `dumpsd serve --auth none --static` (or `--auth jwt --static --serve-dumps`) has two listeners, the dumps on `DUMPS_LISTEN` and the admin (listing and API) on `DUMPS_ADMIN_LISTEN`. The API accepts only the admin origin, so JavaScript in a dump cannot call it.

From the terminal, `dumps archive|unarchive|edit|thumb|rm <id>` runs `dumpsd apply` on the server over ssh instead of the HTTP API. It does not go through the login, because whoever gets there already has ssh.

`archive` removes a dump from the home but keeps its link alive. `delete` removes the content, manifest and thumbnail.

In the listing, a dump published with `--source agent` shows a **do agente** badge. If it is also archived, its toggle button reads **Publicar** (highlighted) instead of **Desarquivar**, and it calls the same `unarchive` action. See [agent.md](agent.md).

## What runs where

| Where | What |
|-------|------|
| Your machine | `cli/dumps`, headless Chrome (thumbnails), the assembly of the bar and the JSON spec, `go build` for `dumpsd` (`dumps install-dumpsd` cross-compiles for `DUMPS_TARGET`) |
| Your machine to the server | The upload (rsync over ssh) |
| Server | `dumpsd` (`prepare`, `activate`, `render`, `apply` as short-lived commands over ssh, plus the `serve` service), reverse proxy, tunnel |
| Browser | `dumps-bar.js`, and the admin page script |
| Local mode | All of the above on one machine; `dumpsd serve --auth none --static` replaces the proxy and the tunnel |

The server needs `rsync` and `bin/dumpsd`. It does not need Go, Chrome or jq.

## CLI exit codes

| Code | Meaning |
|------|---------|
| 0 | OK |
| 1 | Usage or validation error |
| 2 | Blocked path (`DUMPS_BLOCKED_PATHS`) |
| 3 | Server unreachable. Over `DUMPS_TRANSPORT=https`: DNS, connect or TLS failed, or the connect or TLS time ran out, so nothing was sent |
| 4 | Remote failure. Over https: the server refused or failed, or the connection dropped after the upload started (state uncertain, check the listing). For `verify`: a check failed |
| 6 | `verify` only: no check failed, but an HTTP check was inconclusive because the origin is protected and no credential is configured. The instance was not fully checked, so this is not approval |
| 130 | Interrupted (Ctrl-C) during an https publish; temporary files are removed |

`dumps pull` exits 0 when everything done or skipped, 1 for a usage error, an unreadable `https` source or an id missing on the remote, 3 or 4 when the list of manifests cannot be read, and, per id, 3 when every failure was a lost connection and 4 for any other read or publish failure (the successful ones stay). `dumps verify` exits 0 when all four checks pass, 3 when ssh was lost (it wins over 4 and 6, even with an HTTP failure), 4 when a check failed (it wins over 6) and 6 when the only open items are inconclusive HTTP checks. `install-dumpsd` and `rollback-dumpsd` also exit 5 when the binary was swapped but its final `version` failed. `dumpsd apply` uses 5 (action applied, but home and listing were not regenerated; run `dumps regen`) and 6 (the dump does not exist). The CLI turns both into messages.
