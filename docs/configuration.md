# Configuration

The CLI reads `DUMPS_*` keys from the environment and from a config file. `dumpsd` reads no file: it receives everything through flags.

## Where the CLI reads config

The CLI reads `$DUMPS_CONFIG`, which defaults to `${XDG_CONFIG_HOME:-$HOME/.config}/dumps/config`. Start from the example:

```bash
mkdir -p ~/.config/dumps
```

```bash
cp examples/config ~/.config/dumps/config
```

Rules:

- One `DUMPS_KEY=value` per line. Lines that do not match are ignored (comments, blank lines).
- Values may be wrapped in single or double quotes. `$HOME` and a leading `~/` are expanded.
- There are no trailing comments: everything after the `=` is the value.
- Environment wins. A key already set in the environment is not overridden by the file.
- `DUMPS_CONFIG` itself can only come from the environment.

Show the effective configuration:

```bash
cli/dumps config
```

## CLI keys

| Key | Default | Meaning |
|-----|---------|---------|
| `DUMPS_HOST` | `local` | `local` publishes on this machine. Anything else is an ssh host name (from `~/.ssh/config`) |
| `DUMPS_ROOT` | local: `${XDG_DATA_HOME:-~/.local/share}/dumps`; remote: the ssh home | Directory on the server that holds `dumps/`, `dumps-meta/`, `bin/`. Must not contain a single quote |
| `DUMPS_URL` | local: `http://localhost:8090`; remote: none, required | Artifact base URL, public by default or restricted by an upstream SSO/VPN policy; format `http(s)://host[:port]` with no path or trailing slash |
| `DUMPS_LIST_URL` | local: `http://localhost:<DUMPS_ADMIN_LISTEN port>/_dumps/`; remote: `$DUMPS_URL/_dumps/` | Where the private listing lives (informational, shown by `dumps config`). On a remote host the admin lives on another hostname, so set it |
| `DUMPS_AUTHORS` | empty | Default footer authors, `Name\|URL`, entries separated by `;`. `--author` on publish overrides it |
| `DUMPS_BLOCKED_PATHS` | empty | Colon-separated paths. Publishing anything inside them, or a folder that contains them, exits with code 2. Each item expands `~` on its own: `~` and `~/...` mean your home directory |
| `DUMPS_SITE` | empty | Path to a `site.json` pushed to the server on `install-dumpsd` (see below) |
| `DUMPS_SERVICE` | `none` | Admin service to install: `none`, `termux-runit`, `systemd-user` or `launchd` |
| `DUMPS_TARGET` | `linux/arm64` | `GOOS/GOARCH` of the remote server for `install-dumpsd`. Ignored in local mode (uses this machine) |
| `DUMPS_LISTEN` | `127.0.0.1:8090` | Address of `dumpsd serve`. Must be loopback (the CLI never passes `--listen-any`). In `serve-local` it is the dumps listener |
| `DUMPS_ADMIN_LISTEN` | `127.0.0.1:8091` | Admin listener of `dumps serve-local`. Must be loopback and on a different port than `DUMPS_LISTEN`. Not used by a service |
| `DUMPS_ADMIN_ORIGIN` | empty | Exact origin of the admin page (for example `https://admin.example.com`). Required to install a service, and it is the URL and `Origin` of the https publish. `serve-local` falls back to `http://localhost:<DUMPS_ADMIN_LISTEN port>` |
| `DUMPS_AUTH` | `access` | Login mode of the installed service: `access`, `tailscale` or `jwt`. See [auth.md](auth.md). `none` is refused for a service, and `serve-local` always uses `none` by itself |
| `DUMPS_ACCESS_TEAM` | empty | Cloudflare team domain (for example `yourteam.cloudflareaccess.com`). Required for `access` |
| `DUMPS_ACCESS_AUD` | empty | Application Audience (AUD) tag of the admin Access app. Required for `access` |
| `DUMPS_TAILSCALE_ALLOW` | empty | Space-separated logins allowed in `tailscale` mode. Empty allows any tailnet login |
| `DUMPS_JWT_ISSUER`, `DUMPS_JWT_AUDIENCE`, `DUMPS_JWT_JWKS_URL`, `DUMPS_HD` | empty | Required for `jwt`: `iss`, `aud`, the `https://` JWKS URL and the Google Workspace domain |
| `DUMPS_JWT_HEADER`, `DUMPS_JWT_ALG`, `DUMPS_JWT_GROUPS_CLAIM` | empty | Optional for `jwt`. Unset means the `dumpsd` default (`Authorization`, `RS256`, `groups`) |
| `DUMPS_ROLE_PUBLISHER`, `DUMPS_ROLE_ADMIN`, `DUMPS_JWT_ALLOW` | empty | Space-separated emails or `@group` for `jwt`, one `--role-publisher`, `--role-admin` or `--allow` flag per item. See [auth.md](auth.md) |
| `DUMPS_GA_ID` | empty | GA4 measurement ID (`G-XXXXXXX`). Empty disables analytics. Anything else is rejected. Starts with consent denied and shows an accept banner (see security.md) |
| `DUMPS_TRANSPORT` | `ssh` | `ssh` (also the local mode) or `https`. With `https`, `publish` sends the bundle to `DUMPS_ADMIN_ORIGIN` instead of using ssh. See [Publishing over HTTPS](#publishing-over-https) |
| `DUMPS_HTTPS_HEADERS_FILE` | empty | Path to a file with one HTTP header per line (for example the Cloudflare Access service token pair), sent with every https publish and, when set, with every HTTP request of `dumps verify`. Must be a regular file with mode `0600`. Required with `https` unless `DUMPS_HTTPS_LOGIN` is set. The value is a path: the secrets never go in the config, in the arguments or in the output of `dumps config` |
| `DUMPS_HTTPS_LOGIN` | empty | `cloudflared` makes an https `publish` use your own Cloudflare Access session instead of a headers file: the CLI asks `cloudflared access token` for it and sends it as `cf-access-token`. Log in first with `cloudflared access login --quiet <DUMPS_ADMIN_ORIGIN>`; with no valid session the CLI stops before sending anything. Cannot be combined with `DUMPS_HTTPS_HEADERS_FILE`, and `dumps verify` does not use it |
| `DUMPS_PUBLISH` | `off` | `on` adds `--publish` to the `dumpsd serve` command written by `install-dumpsd` and run by `serve-local`, so a service reinstall keeps the HTTPS publish endpoint. See [Publishing over HTTPS](#publishing-over-https). `install-dumpsd` and `rollback-dumpsd` read the value of the destination in use (`--to`): installing with `off` rewrites the unit without `--publish` and the endpoint answers `404` (the CLI warns when the installed unit still has the flag and prints `publish: on|off` at the end), `on` with `DUMPS_ADMIN_ORIGIN` on the same origin as `DUMPS_URL` is refused before anything is replaced, and `rollback-dumpsd` refuses to go back to a binary without `publish-https` while the unit has `--publish`. `serve-local` with `on` exposes the publish endpoint without a login on loopback (the CLI warns), and `DUMPS_SERVICE=none` ignores it |
| `DUMPS_MACHINE` | `hostname -s` | Name recorded in the manifest and shown in the listing |
| `DUMPS_CHROME` | auto-detect | Path to the Chrome or Chromium binary used for thumbnails |

The values that go into the service (the resolved root, `DUMPS_LISTEN`, `DUMPS_URL`, `DUMPS_ADMIN_ORIGIN`, `DUMPS_ACCESS_TEAM`, `DUMPS_ACCESS_AUD`, each login in `DUMPS_TAILSCALE_ALLOW` and every `jwt` key above) may only contain letters, digits and `: / . _ @ -`. Spaces, quotes and any other character make `install-dumpsd` stop. `DUMPS_JWT_HEADER`, `DUMPS_JWT_ALG` and `DUMPS_HD` have a stricter rule, and the `jwt` lists also accept `+`: see the table in [auth.md](auth.md). `DUMPS_LISTEN` must start with `127.0.0.1:` or `localhost:`, the same rule `dumpsd` applies, so `install-dumpsd` refuses anything else before the service is written (`[::1]` is refused too, because `[` is outside the allowed characters).

### Publishing over HTTPS

```text
DUMPS_TRANSPORT=https
DUMPS_URL=https://dumps.example.com
DUMPS_ADMIN_ORIGIN=https://admin.example.com
DUMPS_HTTPS_HEADERS_FILE=~/.config/dumps/access-token.headers
```

`dumps publish` builds a `tar.gz` of the content (the same validation, `DUMPS_BLOCKED_PATHS`, symlink checks, thumbnail, title and authors as over ssh; `.DS_Store`, `.git` and `._*` are left out) and posts it with `curl` to `$DUMPS_ADMIN_ORIGIN/_dumps/api/publish`, sending `Origin: $DUMPS_ADMIN_ORIGIN` and the headers of the file. `DUMPS_ADMIN_ORIGIN` must be the exact `--origin` of the server, and must be `https://` (plain `http://` is accepted only for `localhost` and `127.0.0.1`); `curl` runs with `-q`, `--proto` restricted to that scheme and `--max-redirs 0`, so a redirect is an error and a `.curlrc` is ignored. `-H @file` needs curl 7.55 or newer. The server needs `dumpsd serve --publish` ([serve](#serve)). The CLI needs `curl`, `jq`, `tar` and Chrome for the thumbnail, but not `ssh` or `rsync`.

Only `publish`, `config`, `dest` and `install-agent` work on this transport. Every other verb (`list`, `archive`, `unarchive`, `edit`, `thumb`, `rm`, `regen`, `pull`, `verify`, `install-dumpsd`, `rollback-dumpsd`, `serve-local`) exits 1 with a message instead of reaching for ssh. A destination file can set `DUMPS_TRANSPORT=https` and does not need `DUMPS_HOST`.

The headers file must have mode `0600` and hold only `Name: value` lines (LF line endings, no control characters). `Host`, `Origin`, `Content-Type`, `Content-Length`, `Transfer-Encoding` and `Expect` are refused; the CLI reports the line number and never prints a line.

Exit codes: 0 published, 1 validation or a local failure (including `curl` failing to read the bundle or the headers file), 2 blocked path, 3 server unreachable (DNS, connect, connect timeout, TLS: nothing was sent), 4 refusal or failure by the server or a connection that dropped after the upload started (the state is then uncertain and the message points to the listing), 130 interrupted (Ctrl-C, the temporary files are removed). The upload is capped at 900 seconds (`--max-time`). The HTTP answers the CLI handles:

| Status | Meaning in the message |
|--------|------------------------|
| 200 | Published. The URL must start with `DUMPS_URL/` |
| 401, 403 | Credential or `Origin` refused |
| 404 | Without `--id`: `--publish` is not on at that address. With `--id`: either that, or the id is not available to this credential. The server answers both the same way, so the message names both |
| 408 | The upload was too slow or hit the total time |
| 409 | The instance has no bar yet |
| 413 | Over the size limits |
| 415 | An old `dumpsd` without the endpoint |
| 503 | Four publishes already running |
| 3xx | Redirect, usually the Access login: the credential did not pass |
| other 4xx | Refused, nothing changed |
| 5xx and others | State uncertain, check the listing |

`DUMPS_GA_ID` is ignored on this transport (the CLI warns): the GA4 snippet lives in the bar already installed on the server, and the home and listing re-rendered by an HTTPS publish keep loading it from there.

A fresh instance has no `dumps/_/dumps-bar.js` and the endpoint never accepts one over HTTP, because the bar runs inside every dump. Install it once with an ssh publish (`dumps publish` over ssh writes it; `install-dumpsd` does not). A destination that only has the https transport cannot install it, so keep a second, ssh destination for the same instance. Shipping it in the container image is tracked separately.

The CLI needs `bash`, `curl`, `jq`, `rsync`, `python3` and `ssh` (for remote hosts). `go` is needed for `install-dumpsd`.

### CLI commands

```text
dumps publish <file.html|folder> [--id <id>] [--title <text>] [--author "Name|URL"]... [--no-bar] [--no-footer] [--hidden] [--source cli|agent]
dumps list
dumps archive <id>
dumps unarchive <id>
dumps edit <id> --title <text>
dumps thumb <id>... | <id> --image <jpg> | --missing
dumps rm <id>
dumps regen
dumps pull <id>... --from <destination> [--dry] [--force]
dumps pull --all --from <destination> [--dry] [--force]
dumps install-dumpsd
dumps serve-local
dumps config
dumps verify
dumps install-agent [claude|codex|all]
dumps dest list | add <name> ... | rm <name>
```

| Command | What it does |
|---------|--------------|
| `publish` | Publishes a file or folder. Needs `prepare` and `activate` in the server binary |
| `list` | Lists the dumps by update date |
| `archive`, `unarchive` | Takes a dump off the home without taking it offline, or puts it back |
| `edit` | Changes the title on the home and in the listing. The bar inside the HTML changes only on the next publish |
| `thumb` | Copies the content of a published dump, screenshots the copy on your machine and stores the result as its thumbnail, with no republish. `--image` uses your own 16:10 JPEG, `--missing` does every dump without a thumbnail or with only the generic cover. It also updates the link preview tags that dumps added to the pages. Content, dates, owner and home state do not change. Needs `apply-thumb` in the server binary. See [Thumbnails](local.md#thumbnails) |
| `rm` | Deletes the content, manifest and thumbnail |
| `regen` | Rebuilds home and listing from the manifests |
| `pull` | Brings dumps that exist only on a remote destination into the local dumps, keeping id, title and archived state. See [Pull](#pull) |
| `install-dumpsd` | Runs the Go tests, builds `dumpsd` for the target, installs it to `$DUMPS_ROOT/bin/dumpsd` (the previous one stays if the new one does not run), keeps a copy of the replaced binary as `$DUMPS_ROOT/bin/dumpsd.<version>` (only the last one), pushes `DUMPS_SITE` if set, and installs or updates the service. With `DUMPS_AUTH=jwt` and a service, it exits 4 before swapping if the new binary lacks `auth-jwt` |
| `rollback-dumpsd` | Puts back the copy kept by `install-dumpsd` and restarts the service (with `DUMPS_SERVICE=none` there is nothing to restart). It only restarts: it does not rewrite the unit or plist. The binary it replaces is kept the same way, so running it again goes forward. Refuses (exit 4) to go back to a binary without `auth-jwt` while the installed unit uses `--auth jwt`. Exits 4 if there is no copy yet or if there is more than one `bin/dumpsd.*` (keep only the one to restore), and 5 if the binary was swapped but its final `version` failed. Prints the active version at the end. |
| `serve-local` | Serves the dumps on `DUMPS_LISTEN` and the admin on `DUMPS_ADMIN_LISTEN`. Only with `DUMPS_HOST=local`. See [local.md](local.md) |
| `config` | Prints the effective configuration: config file, host, root, URLs, service, target, auth, listeners, admin origin, site, blocked paths, authors, machine and GA |
| `verify` | Checks a running instance and exits non-zero if any check fails. See [Verify an instance](#verify-an-instance) |
| `dest` | Registers named publishing destinations. See [Destinations](#destinations) |
| `install-agent` | Symlinks the `dump-this` skill and the `/dump-this` command for Claude Code, Codex or both (default `all`). See [agent.md](agent.md) When the checkout has no `agents/` folder, it downloads the pinned `dump-this` tag from `grippado/dump-this`, checks the commit against the pinned SHA (exit 4 if it differs, nothing is linked) and keeps the verified copy in `~/.cache/dumps/dump-this/<sha>`. It refuses to create a dangling symlink. |

Notes on `publish`:

- `--hidden` publishes already archived: the link works, but the dump stays off the home.
- `--source` takes `cli` or `agent` and is stored as `source` in the manifest. Without it, a republish keeps the previous source, and a new dump gets `cli`.
- `--title` defaults to the HTML `<title>`, then to the file name. A title set with `--title` or `edit` is kept on later publishes.
- Ids match `^[a-z0-9][a-z0-9-]{0,62}$`.

Exit codes are in [architecture.md](architecture.md#cli-exit-codes).

### Pull

```text
dumps pull <id>... --from <destination> [--dry] [--force] [--to <local destination>]
dumps pull --all --from <destination> [--dry] [--force] [--to <local destination>]
```

A one-time import from a remote destination into the local dumps, so the local instance is the source again (this is not a two-way sync). It brings the published HTML, the title, the id and the state (archived or not). Dumps that were published as a single file stay a single file, a folder dump keeps its other files, and a dump archived on the remote arrives archived.

- `--from <destination>` is required and names a registered destination ([Destinations](#destinations)) that is read over ssh (or a second local root). `--to` chooses the local destination that receives the dumps, and without it the default configuration is used. The receiving side must have `DUMPS_HOST=local`, and cannot be the same instance as `--from` (same URL, or the same local root).
- `--all` brings every dump that exists on the remote and is missing locally. It cannot be mixed with ids, and `--force` is refused with it (list the ids to overwrite). A remote manifest whose id does not match `^[a-z0-9][a-z0-9-]{0,62}$` is warned about and skipped, and a manifest that is not an object with a text `id` makes the verb exit 4 before anything is written.
- `--dry` only prints the receiving instance (`destino local: <root> <url>`) and what would happen (`trazer`, `sobrescrever` or `pular` per id, with the state and the title) and writes nothing.
- Without `--force`, an id that already exists locally is skipped and the output says so, with exit 0. Running the same pull twice changes nothing the second time. With `--force` the local dump is replaced by the remote one, including its archived state, **without a backup**: the local content, title and state are gone afterwards, so run `--dry` first to see the plan. The remote title wins even when the local title was locked (it stays locked after the pull).
- An id that does not exist on the remote exits 1 before anything is written.

How it works: the CLI reads the manifests and the content folder of each dump from the source, runs `dumpsd unprepare` on a temporary copy to remove the bar, footer and Open Graph tags that the remote server injected (the remote disk only holds the injected file, there is no raw copy), and then publishes that copy with `dumps publish --id <id>` into the local instance. So the local `dumpsd` stays the only writer, the bar and the Open Graph tags are built again for the local URL, and the thumbnail is made again. A republish with `--force` of an archived dump unarchives it locally when the remote is active.

Titles, authors and ids from the remote are stripped of terminal control characters before they are printed or passed on, and a title or author that is exactly `--to`, `--to=x` or `-to` gets a leading space so it is not read as the destination flag. The copy of the content is made without symlinks and its permissions are normalised to 0755 for folders and 0644 for files. The ssh calls that read the source add `ServerAliveInterval=15` and `ServerAliveCountMax=4`. After `unprepare`, a dump whose HTML still has an injected `<dumps-bar` or `<dumps-footer` element (the ones that carry a `dump-url`), the injected `<script src="/_/dumps-bar.js?v=..." defer>` tag, the remote thumbnail URL or the remote `og:url` fails (usually the manifest URL does not match the HTML) and is not published. A dump that only mentions those names in its own content (text, scripts, comments) is brought normally.

Limits:

- It needs ssh (or a local root) to read the source. A source with `DUMPS_TRANSPORT=https` is refused with exit 1: the HTTPS endpoint only accepts a publish and exposes no way to read a manifest or the raw content, and reading the served page would bring the injected bar. The verb is also refused when the destination in use is itself `https`.
- The local `dumpsd` must have the `unprepare` capability (run `dumps install-dumpsd` once); `--dry` warns when it is missing. `unprepare` exists for the temporary copy of the pull, not to clean up dumps that are already published.
- The title is passed to the local publish when it was set by hand on the remote or differs from the `<title>` of the HTML, and in that case it is locked locally like any title set with `--title`.
- `created` and `machine` are the local ones, not the remote ones. If the remote dump has no authors, the local default (`DUMPS_AUTHORS`) applies.
- A failure on one id does not stop the others: it is counted, the rest go on, and the summary line says how many failed. Exit codes: 0 done (or nothing to do), 1 usage or validation (including an id missing on the remote), 3 when every failure was a lost connection, 4 for any other read or publish failure (the ones that worked stay), and 3 or 4 when the manifest list itself cannot be read.

### Verify an instance

`dumps verify [--to <name>]` is a gate for a promotion script. It runs four checks against the destination and prints one line per check: `ok` on stdout, and `falhou` or `inconclusiva` on stderr. `inconclusiva` means the HTTP check could not run because the origin is protected (see below); it is not a failed dump:

| Check | Passes when |
|-------|-------------|
| `versão` | the installed binary: `bin/dumpsd version` on the server (over ssh, or in `$DUMPS_ROOT` for a local host) equals the version of this repo, the same one `install-dumpsd` stamps |
| `home` | `$DUMPS_URL/` answers 200 |
| `manifesto` | `$DUMPS_URL/manifest.webmanifest` answers 200 with `application/manifest+json` and a JSON object body |
| `barra` | `$DUMPS_URL/_/dumps-bar.js` has the same content as the bar this CLI builds from `web/dumps-bar.js` (plus the GA4 snippet when `DUMPS_GA_ID` is set), compared by the same 10-character hash that becomes `?v=` |

It runs every check, then exits:

| Exit | Meaning |
|------|---------|
| 0 | all four checks passed |
| 3 | the server could not be reached over ssh. It wins over 4 and 6, even when an HTTP check also failed |
| 4 | at least one check failed, including a protected origin that refused a configured credential. It wins over 6 |
| 6 | no check failed, but one or more HTTP checks were `inconclusiva`: the instance was NOT fully checked and is not approved. A promotion script records this as `partial` |

A problem in the local setup (no `curl` or `jq`, an invalid `DUMPS_GA_ID`, a credential file with the wrong mode or format) exits 1 before any check runs.

Behind Cloudflare Access, a VPN or `DUMPS_AUTH=jwt`, the origin can answer `home`, `manifesto` and `barra` with a login redirect or 401 or 403. `verify` recognises that with a heuristic, not a proof: a 3xx whose `Location` points to a different host than `DUMPS_URL`, a 401, or a 403 that carries a `WWW-Authenticate` or a `cf-access-*` response header. A relative or same-host redirect (for example http to https on the same host), a 3xx without `Location` and a plain 403 are real failures (exit 4). Without a credential configured, a recognised answer is reported as `inconclusiva` (exit 6, "the origin seems protected by login (heuristic): it could not be verified over HTTP") instead of a failure: the `versão` check over ssh still counts, and the HTTP checks did not run. To run them, set `DUMPS_HTTPS_HEADERS_FILE` (environment or config) to the same kind of file the https transport uses: a regular file with mode `0600` and one `Name: value` header per line. In `verify` the file is read only on the ssh transport, because `verify` refuses `DUMPS_TRANSPORT=https` (exit 1). For a destination that is https-only, `verify` does not run: check the instance through an ssh destination of the same instance. `verify` sends the file with every HTTP request, prints one line `credencial: enviada para <host> (arquivo <path>)` before the requests (with `(difere do host do admin)` appended when the host differs from the one of `DUMPS_ADMIN_ORIGIN`), never prints its content and never takes it from the arguments. It is only sent to `https://` or to `http://localhost` and `http://127.0.0.1`, to the host of `DUMPS_URL`. That host can differ from `DUMPS_ADMIN_ORIGIN`, for which the credential was made, so use only destinations whose config you trust, as with `publish`. With a credential configured, a recognised answer is a real failure (exit 4), because the credential may be wrong or expired.

Limits:

- The HTTP checks run from the machine that runs the CLI, never follow redirects and send a credential only when `DUMPS_HTTPS_HEADERS_FILE` is set. Without one, a destination behind a login (Access, Tailscale, SSO, `jwt`) leaves `home`, `manifesto` and `barra` `inconclusiva` and the exit is 6, not 0.
- The HTTP checks of `verify` run `curl -q`, so your `~/.curlrc` (a `cacert` for a corporate CA, a `proxy`) does not apply to them. Behind such a proxy or CA they can fail with no response (`000`) on a healthy instance.
- The bar is only written on a publish. On a new instance, or after `install-dumpsd` with a new bar, `barra` fails (404 or a different hash) until the next `dumps publish`. Dump pages published earlier keep their old `?v=`: they are not inspected, so they never fail the check.
- `versão` reads the installed binary, not the running process: a service that was not restarted still passes it, because nothing exposes the version the running process serves. `home`, `manifesto` and `barra` show that something answers at `$DUMPS_URL` with the expected content, not that `dumpsd` itself is running: a web server in front can serve those files with the service stopped.
- When the repo has no version to compare (a checkout with no git history for `server/`, such as a tarball), `versão` passes with a note that nothing was compared: it then only proves that a `bin/dumpsd` that answers `version` is installed.
- With a dirty `server/`, the version is `<hash of the last commit in server/>-dirty.<checksum of the dirty content>`, so `versão` passes only when the installed binary was built from the same dirty content.

## Destinations

A destination is a name for a CLI config, so one machine can publish to more than one dumps server.
The `dump-this` skill offers every registered destination when it asks where to publish.

```bash
dumps dest add team --config /path/to/team.conf
dumps dest add home --url https://dumps.example.com --host local --root /path/to/dumps
dumps dest list
dumps publish page.html --to team --title "Weekly report"
dumps dest rm home
```

`dest add --config` links an existing config file, which must set `DUMPS_HOST` and `DUMPS_URL`.
`dest add --url` writes a new one and requires `--host` (an ssh host or `local`). A `local`
destination, from either form, also needs an absolute root, so two names never share a store by
accident. The URL has no path.
Entries live in `$XDG_CONFIG_HOME/dumps/destinations/<name>.conf` (default `~/.config`). Names use
lowercase letters, digits, dots and hyphens; `artifact`, `auto`, `chatgpt`, `claude`, `dumps`, `file`, `native` and `sites` are reserved.
`dest list` prints name, URL and host, separated by tabs. `dest rm` only forgets the name.

`--to <name>` works with any command except `dest`, before or after it. The destination file is authoritative:
`DUMPS_HOST`, `DUMPS_ROOT`, `DUMPS_URL`, `DUMPS_LIST_URL`, `DUMPS_SITE`, `DUMPS_GA_ID`, the service,
listen, admin and auth keys from the environment are ignored. `DUMPS_AUTHORS` and `DUMPS_MACHINE`
from the environment still win, and authors fall back to the default config when the destination
sets none. `DUMPS_BLOCKED_PATHS` is the union of the environment, the default
config and the destination. An unknown name is an error; the CLI never falls back to another server.

## site.json

`site.json` customizes the home page. Point `DUMPS_SITE` at it and run `dumps install-dumpsd`. The file is stored as `dumps-meta/.site.json` and the home is re-rendered. To change the texts later, edit the file and run `install-dumpsd` again: `dumps regen` does not push it. See `examples/site.json`.

The file must be a JSON object. Unknown fields are rejected. All fields are optional.

| Field | Default | Meaning |
|-------|---------|---------|
| `title` | host of `DUMPS_URL` | Page title and brand |
| `description` | `Artifacts published with dumps.` | Meta description |
| `tagline_html` | `description`, HTML-escaped | Tagline under the title (raw HTML) |
| `host_card_html` | empty | Optional block near the bottom of the home (raw HTML) |
| `footer_html` | empty | Appended to the footer of the home, after the host link (raw HTML) |
| `featured` | empty | Highlighted links at the top of the home: `[{ "id": "...", "label": "...", "note": "..." }]` |
| `listing_dir` | `admin` | Directory under the root where the private listing is written |

How `featured` works:

- Each listed id that has a dump becomes one link block at the top of the home, with the label, the dump title and the optional note. The lookup covers every manifest, archived dumps included.
- `label` defaults to `Em destaque`. `note` is optional. Both are HTML-escaped.
- An id with no matching dump is ignored. An id that is not a valid dump id makes the whole file invalid.

How `listing_dir` is validated:

- It must be a relative path inside the root. It cannot be absolute, be `.`, or start with `..`.
- Its first component, compared without case, cannot be `dumps`, `dumps-meta`, `dumps-staging` or `bin`, and cannot start with a dot.
- Keep it outside the public docroot. If you change it, change the `root` of the admin block in the Caddyfile too.

How the file is pushed: `install-dumpsd` checks that it is a JSON object, uploads it and renders. If `dumpsd` refuses it (unknown field, invalid `listing_dir`, invalid `featured` id), the previous `site.json` stays in place, or none if there was none, and the CLI exits 4 with `site.json recusado pelo dumpsd; o anterior foi mantido`.

Warning: `tagline_html`, `host_card_html` and `footer_html` are inserted into the home as raw, trusted HTML. They are not sanitized. Only put content you wrote.

## dumpsd

`dumpsd` is installed at `$DUMPS_ROOT/bin/dumpsd`. Usage errors exit 1 and failures exit 4.

`render`, `apply`, `serve` and `activate` accept `--root <dir>`. Without it, `dumpsd` uses the current directory only if it contains `dumps-meta/`. Otherwise it fails, and asks you to run it inside the root or to pass `--root`. `prepare` works on the folder given in `--dir` and has no `--root`.

### version and capabilities

```bash
bin/dumpsd version
```

```bash
bin/dumpsd capabilities
```

`capabilities` prints `render serve apply prepare activate unprepare publish-https auth-jwt container-listener dump-owner-read publish-only guest-isolation mcp-publish apply-thumb`. The CLI uses it to detect an outdated server binary: `dumps publish` requires `prepare` and `activate`, and `dumps pull` also requires `unprepare`. Both exit 4 with a hint to run `dumps install-dumpsd` when one is missing.

### render

```text
dumpsd render --base-url <url> [--ga] [--no-lock] [--root <dir>]
```

Rebuilds `dumps/index.html` and the listing from the manifests, under the lock.

- `--base-url`: required.
- `--ga`: load `dumps-bar.js` on the home so GA4 also covers it. Also on automatically when the installed bar already contains the GA4 snippet.
- `--no-lock`: skip the lock. For callers that already hold it. Do not use it day to day.

### prepare

```text
dumpsd prepare --dir <folder> [--manifest <file>]
```

Reads a JSON spec from stdin (up to 64 KiB) and injects bar, footer and Open Graph tags into every HTML file of `--dir`. With `--manifest`, it also stores the total size in the manifest. All spec fields are required, unknown fields are rejected: `title`, `url`, `version`, `authors` (a JSON array encoded as a string), `bar`, `footer`, `og_image`, `og_authors`. The CLI builds this for you.

### activate

```text
dumpsd activate --base-url <url> [--ga] [--root <dir>] <id>
```

Activates a staged publish. Under the lock, it backs up the current content, manifest, bar and thumbnail, swaps `dumps-staging/<id>` into `dumps/<id>`, moves manifest, bar and thumbnail into place and re-renders home and listing. If any step fails, it restores the backups and exits 4. It needs `dumps-staging/<id>` and the temporary manifest `dumps-meta/.<id>.json.tmp`, otherwise it fails with `staging incompleto`.

The CLI calls it over ssh (or locally), so the server needs no `flock` command: the lock is taken by `dumpsd` itself, and this works on macOS. See [architecture.md](architecture.md#publish-flow).

### unprepare

```text
dumpsd unprepare --dir <folder> --url <dump url>
```

Undoes `prepare` on every HTML file of `--dir`: it removes the `<dumps-bar>` and `<dumps-footer>` tags with their script tag, and the run of Open Graph and Twitter card tags that `prepare` put right after `<head>`. `--url` must be `http(s)://host/path/` with the final slash, and `--dir` cannot be a symlink. It only touches what carries `--url` (the dump URL stored in the manifest) and the exact shape `prepare` writes, so tags written by the author stay. The injected run is recognised tag by tag, by value: the fixed values `prepare` writes (type, site name, locale, thumbnail URL under the same origin, card), the title repeated in `og:title`, `twitter:title` and `og:image:alt`, and the description repeated in `og:description` and `twitter:description`. A run is removed when it has the dump `og:url`, or (when the author set their own `og:url`) the `og:type`, `og:site_name` and `og:locale` that `prepare` writes. An author tag glued right after the run stays unless its value is exactly the one `prepare` would have written. UTF-16 files are skipped. It is the step `dumps pull` uses to get the HTML back as it was before the publish, because the server keeps only the injected file.

### apply

```text
dumpsd apply --base-url <url> [--root <dir>] <archive|unarchive|title|thumb|delete> <id>
```

Runs an admin action from the shell. `title` reads the new title from stdin. Besides 0, 1 and 4, it exits 5 when the change was applied but home and listing were not regenerated (run `dumps regen`), and 6 when the dump does not exist. `delete` also removes an orphaned folder with no manifest.

### serve

```text
dumpsd serve --base-url <url> --origin <url> [--listen <addr> [--listen-any]] [--admin-listen <addr>] [--root <dir>] [--auth access|tailscale|jwt|none] [--team <host>] [--aud <tag>] [--allow <login|email|@group>]... [--jwt-issuer <url>] [--jwt-audience <aud>] [--jwt-jwks-url <https-url>] [--hd <domain>] [--jwt-header <name>] [--jwt-alg RS256|ES256] [--jwt-groups-claim <claim>] [--role-publisher <email|@group>]... [--role-admin <email|@group>]... [--static [--serve-dumps]]
```

Runs the admin HTTP API.

| Flag | Default | Meaning |
|------|---------|---------|
| `--base-url` | required | Public URL |
| `--origin` | required | Exact origin accepted on the `POST`s: the origin of the admin page |
| `--listen` | `127.0.0.1:8090` | Must start with `127.0.0.1:`, `localhost:` or `[::1]:`, unless `--listen-any` is set |
| `--listen-any` | off | Allows a non-loopback `--listen` and `--admin-listen` (for example `0.0.0.0:8090`). Accepted only when `--auth` verifies identity (`access` and `jwt`); with `none` or `tailscale` it is refused at startup, even on a loopback address. See [container.md](container.md) |
| `--admin-listen` | empty | Admin listener, loopback only unless `--listen-any` is set. Required with `--static`, on a different port than `--listen` |
| `--root` | current directory with `dumps-meta/` | Root of the dumps |
| `--auth` | `access` | `access` requires `--team` and `--aud`. `tailscale` takes optional repeated `--allow`. `jwt` verifies an OIDC or IAP token and needs the `--jwt-*` flags and `--hd`. `none` is for local mode. See [auth.md](auth.md) |
| `--team` | empty | Access team host (required with `access`) |
| `--aud` | empty | Access application AUD (required with `access`) |
| `--allow` | empty | Login allowed with `tailscale`. With `jwt`, an email or `@group` allowed to read. Repeat the flag for several |
| `--jwt-issuer` | empty | Exact `iss` of the token (required with `jwt`) |
| `--jwt-audience` | empty | Value the token's `aud` must contain (required with `jwt`) |
| `--jwt-jwks-url` | empty | `https://` URL of the public keys (required with `jwt`) |
| `--hd` | empty | Google Workspace domain the `hd` claim must equal (required with `jwt`) |
| `--jwt-header` | `Authorization` | Header with the token. `Authorization` takes `Bearer <token>`, another name takes the bare token |
| `--jwt-alg` | `RS256` | `RS256` or `ES256`, one only |
| `--jwt-groups-claim` | `groups` | Claim read for `@group` entries |
| `--role-publisher` | empty | Email or `@group` allowed to publish with `jwt`. Repeat the flag for several |
| `--role-admin` | empty | Email or `@group` allowed to use the admin API (and publish) with `jwt`. Repeat the flag for several |
| `--static` | off | Serve the public site and the admin from this process. Only with `--auth none`, or with `--auth jwt` plus `--serve-dumps`, and with `--admin-listen`. `--auth none` is what `dumps serve-local` uses |
| `--serve-dumps` | off | Owner-or-admin reads: both listeners identify the caller on every read and `dumps/` is served only to the owner of each dump or an admin. Requires `--static` and `--auth jwt`; `access`, `tailscale` and `none` are refused. Records `owner` in the manifest on HTTPS publish. See [security.md](security.md) |

Without `--static`, one listener serves the API under `/_dumps/api/*` and `/healthz`, and every other path returns 404. In production the proxy serves the files.

With `--static`, there are two listeners. `--listen` serves only `dumps/`, and `--admin-listen` serves the listing at `/_dumps/` and the API. The API accepts only the admin origin.

`GET /healthz` answers `ok` without authentication. It sits before the auth gate, accepts only `GET`, returns no version and never touches `--root`, so it is safe for container liveness probes. It does not show that the volume is mounted, and in `--static` it shadows a dump with id `healthz`. `--admin-listen` without `--static` is validated but ignored.

#### Publishing over HTTPS

`POST /_dumps/api/publish` is off unless `serve` starts with `--publish`. It is served by the API listener (and by the admin listener with `--static`), never by the public one. The checks run in the same order as the other actions (login, `POST`, exact `Origin`), then the endpoint takes its own limits instead of the 4 KiB JSON body.

| Flag | Default | Meaning |
|------|---------|---------|
| `--publish` | off | Enable the endpoint. Refused at startup when `--origin` has the same origin as `--base-url` (it compares the two strings, scheme, host and port; it cannot see that two names reach the same place through a proxy). `DUMPS_PUBLISH=on` in the CLI config adds it to the service |
| `--publish-only` | off | This process answers only `POST /_dumps/api/publish` (and `/healthz`, and `/mcp` with `--mcp-aud`), treats every identity as a publisher and lets each one replace only its own dumps. A new dump is archived, so it stays off the home until an admin unarchives it. The page runs in an isolated origin. Requires `--guest-authors`, `--publish` and an `--auth` with an identity (`access`, `tailscale` or `jwt`), and is refused with `--static`. No CLI key writes it. See [auth.md](auth.md#publish-only-instance) |
| `--guest-authors` | empty | JSON file from identity to footer name. Required with `--publish-only` and refused without it. See [auth.md](auth.md#publish-only-instance) |
| `--mcp-aud` | empty | AUD of the Access application that protects `/mcp`. Turns on publishing over MCP in this process. Requires `--publish-only` and `--auth access`, and must differ from `--aud`. The HTML of one call is capped at 2 MiB, and its body at about 5 MiB or at `--publish-max-bytes` if that is lower. See [auth.md](auth.md#publishing-over-mcp) |
| `--publish-max-bytes` | 67108864 (64 MiB) | Limit of the whole upload body (compressed). Over it: `413` |
| `--publish-max-unpacked` | 268435456 (256 MiB) | Limit of the decompressed bytes. Over it: `413` |
| `--publish-max-files` | 5000 | Limit of files and folders in the bundle. Over it: `413` |
| `--publish-timeout` | 5m | Total time of one publish. A client that sends nothing for 30 seconds is cut as well (`408`) |

The request is `multipart/form-data` with these parts, each at most once:

- `fields`: JSON, unknown keys are refused. `title` (required), `kind` (`dir` or `file`, required), `source_name` (required), `id`, `title_explicit`, `authors` (up to 20 `{name, url}`, `url` optional and `http(s)`), `bar`, `footer`, `hidden`, `source` (`cli` or `agent`).
- `content`: the `tar.gz`. It must have a regular `index.html` at the root. Only regular files and folders are accepted: symlinks, hardlinks, devices, fifos, absolute paths, `..`, and entries named `.DS_Store`, `.git` or starting with `._` are refused with `400`. Modes are normalised to `0644` and `0755`. For `kind` `file` the bundle must hold only `index.html`.
- `thumb`: optional JPEG, up to 2 MiB. Without it, a dump that already has a thumbnail keeps it and a new one gets a generic cover.

The server never takes `version`, `url`, `bytes`, `created`, `updated`, `machine` or `publisher` from the request (sending them is a `400`). It derives them, plus the id when `id` is absent (10 characters of `a-z2-7`), and merges `created`, `archived`, `title_locked` and `source` from the previous manifest the same way `dumps publish` does. With `--publish-only`, a dump with no previous manifest is archived whatever `hidden` says. The bar version is the hash of the bar file already installed. `machine` is `https`. `publisher` is the identity the login mode returned: the email of the Access token, `service:<common_name>` for a service token, or the Tailscale login. A request with no usable identity is refused with `403`.

The answer is `{"ok":true,"id":"...","url":"...","bytes":N}`. `409` means the instance has no bar yet. 

Statuses: `200` published, `400` bad bundle or fields, `403` login, identity or `Origin` refused, `404` `--publish` is off, or the id exists and is not yours (`--serve-dumps`, `--publish-only`), `405` not a `POST`, `408` upload too slow or over the total time, `409` no bar installed yet, `413` over a size limit, `415` not `multipart/form-data`, `500` server failure (also when the response writer cannot apply per-request deadlines, in which case nothing is published), `503` with `Retry-After: 5` when four publishes are already running.

The bundle is extracted outside the lock into a per-request folder, and the swap into `dumps/<id>` runs under one lock acquisition, so two uploads of the same id serialise and the last one wins as a whole. The HTTPS publish stages under its own names (`dumps-staging/.pub-<id>` and its `.tmp` files), so it never touches the staging of an ssh publish of the same id.

Without `--serve-dumps` or `--publish-only`, any identity the login mode accepts can overwrite any existing id: there is no per-dump ownership, and `publisher` becomes whoever uploaded last.

## Makefile

| Target | What it does |
|--------|--------------|
| `make test` | `go test -race ./...` in `server/` |
| `make lint` | gofmt, `go vet` and shellcheck |
| `make build` | Builds `dumpsd` for this machine into `bin/` |
| `make check` | `lint` and `test`, the same as CI |
