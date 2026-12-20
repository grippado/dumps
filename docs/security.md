# Security

dumps is a self-hosted publisher for static HTML. Its artifact listener has no built-in login, so you decide whether to serve it publicly or restrict it at an upstream SSO/VPN layer. This page describes what it defends, what it does not, and what you must do yourself. To report a problem, see [../SECURITY.md](../SECURITY.md).

## Model

- **The artifact host serves only static `dumps/` files, with no built-in login.** Manifests (`dumps-meta/`), staging, `bin/` and the listing live outside the docroot. The Caddy example hides dotfiles and redirects `index.html` and `.html` URLs to clean ones. In local mode, `dumpsd --static` applies the same rules: dotfile segments return 404, `/_dumps` returns 404 on the dumps origin, and only `dumps/` is served there. The artifact origin is public unless an upstream SSO or VPN policy gates the whole host.
- **Owner-or-admin reads (opt-in, `--static --auth jwt --serve-dumps`).** `dumpsd` itself serves `dumps/` and identifies the caller on every read route: dumps, home, listing, thumbnails and shared assets. A dump is readable by its owner (the `owner` field of its manifest, the lowercased email of whoever first published it over HTTPS, inherited on republish) or by an admin. A manifest without `owner` (legacy, or published over SSH, which records no owner), malformed, with more than one object, or whose `id` differs from its file name is readable only by an admin. A denied read returns the same 404 as a missing id, with no `Last-Modified`, `ETag` or 304, and every read response is `Cache-Control: no-store`. 403 is only for failed authentication. Home and listing are rendered per request from the manifests the caller may see. Overwriting an existing id over HTTPS needs the owner or an admin; anyone else gets 404. Symlinks anywhere under `dumps/` are never followed. Not built yet (later slices): sharing with people or groups, groups in the principal, and editing who can read. Known limit: all dumps still share one origin, so the JavaScript of a dump an admin opens runs with the admin's session and can fetch every other dump. With the flag off, nothing changes.
  - Explicit ids reveal existence: publishing over an existing id you do not own returns 404 `{"error":"não encontrado"}`, while a free id succeeds, and the timing differs too. A publisher can also reserve a free id. Reading stays denied either way.
  - Migration: owner is recorded only while `--serve-dumps` or `--publish-only` is on. Dumps published before that, or over SSH, have no owner and are admin only. Republishing (HTTPS or SSH) over a dump that has an owner keeps it, even with the flag off, so turning the flag off and on again does not lose owners.
  - There is a small known window between the permission check and the file send: the `dumpsd` process itself can have an admin delete a dump and another publisher reuse the id in between. It is not closed in this slice.
  - An exact `GET /healthz` answers before authentication and shadows the root of a dump with id `healthz`; `/healthz/` and other paths still reach the dump.
  - Login rule unchanged: a token without `email_verified` passes, `email_verified: false` is rejected, and ownership depends on that email.
- **The admin host is behind a login.** The listing page and `/_dumps/api/*` should only be reachable through Cloudflare Access or Tailscale. `dumpsd` also verifies the identity itself (JWT or Tailscale header; `--auth jwt` also enforces a Workspace `hd` and the reader, publisher and admin roles), the `Origin` and the request shape. See [auth.md](auth.md).
- **`dumpsd serve` listens on loopback by default.** It refuses any other `--listen` or `--admin-listen` address. Nothing opens an inbound port on the internet; a tunnel does the exposure. The only way past this is `--listen-any`, an explicit opt-in for containers that is accepted only with an auth mode that verifies identity (`access` and `jwt`) and refused with `none` and `tailscale`, which trust any request from loopback. The recommended container pattern keeps the loopback bind and puts a proxy in the same pod. See [container.md](container.md).
- **`GET /healthz` is outside the auth gate.** It answers `200 ok` to anyone who reaches the listener, carries no version, dump or path, accepts only `GET` and never reads `--root`. It is a liveness signal only and says nothing about the volume.
- **One writer.** Home, listing and manifests are written only by `dumpsd`, under a file lock, using write-then-rename. Publishing uploads to staging and swaps in atomically with rollback.
- **Local mode has two origins.** The dumps are served on one port and the admin on another. The API accepts only the admin origin, so a dump's JavaScript cannot call it. See [local.md](local.md).

## Path and id rules

- Ids match `^[a-z0-9][a-z0-9-]{0,62}$`, checked in the CLI, in `dumpsd activate` and `dumpsd apply`, and in the API. This keeps ids from containing `/`, `..` or leading dots, and `_` (the folder of shared assets) cannot be an id.
- The CLI refuses sources in or containing `DUMPS_BLOCKED_PATHS` (exit 2). Use it for directories that must never be published, such as work or client folders. Each item expands `~` on its own.
- For folders, symlinks must resolve inside the folder and not into a blocked path. Content is copied with symlinks resolved, and `.git/` and `.DS_Store` are excluded. A loose file must be `.html` or `.htm`.
- `listing_dir` in `site.json` cannot be absolute, be `.`, or start with `..`. Its first component cannot be `dumps`, `dumps-meta`, `dumps-staging` or `bin` (compared without case), and cannot start with a dot.
- `DUMPS_ROOT` cannot contain a single quote. The values written into a service (the resolved root, listen address, URL, admin origin, Access team and AUD, and each Tailscale login) may only contain letters, digits and `: / . _ @ -`, because they pass through a shell.

## What an attacker can and cannot do

| Attacker | Can | Cannot |
|----------|-----|--------|
| Anyone who can reach an unprotected artifact host | Read published dumps and the home. Guess ids (random 10-character ids are not guessable in practice, but a link is not a secret once shared) | Read manifests, staging or the listing, call the admin API, write files |
| A page visited by an admin (CSRF) | Send a cross-site request to the admin host | Pass the `Origin` check or carry a valid Access token |
| Someone who reaches the admin API without a login | Nothing: `403` | Archive, rename or delete |
| Someone who forges a JWT | Nothing | Sign with the Cloudflare key. `alg: none` and `HS256` are rejected |
| A token from another Access app of the same team | Nothing | Pass the `aud` check |
| With `--auth jwt`: a valid token of another Google domain, an unverified email, or a token signed with the other algorithm | Nothing | Pass the `hd`, `email_verified` and `alg` checks |
| With `--auth jwt`: a user who passes `hd` but is not listed as publisher or admin | Authenticate as reader | Publish (`403`) or call the admin actions (`403`) |
| An expired token, or one from another team | Nothing | Pass the `exp` and `iss` checks |
| A logged-in user who is allowed by your policy (with `--auth jwt`, one listed as admin; a publisher can only publish) | Archive, unarchive, rename, delete any dump. With `serve --publish` on, also publish or replace any dump | Publish or change content while `--publish` is off (that needs ssh to the server), run commands |
| JavaScript inside a dump, in local mode | Read the other dumps on the dumps origin | Call the admin API (its `Origin` is not the admin origin, and the dumps listener has no API) |
| An ssh user with your key | Everything | |

Archived dumps are hidden from the home but are readable by anyone who can reach the artifact host and has the link. `--hidden` is for review, not privacy; the link is live as soon as the publish ends. Use an upstream SSO or VPN gate for internal material, and use `dumps rm` to take a dump offline.

## Publishing over HTTPS

`POST /_dumps/api/publish` lets a login publish without ssh, so it is **off by default**: the row above ("cannot publish") is true only while `serve --publish` is off. Turn it on only for logins you would trust with ssh to the server, because a publisher can replace any dump by id and write any HTML the dumps origin will serve.

| Threat | What stops it |
|--------|---------------|
| A dump's JavaScript calls the endpoint with the admin session | `serve` refuses to start with `--publish` when `--origin` has the same origin (scheme, host, port) as `--base-url`, and the exact `Origin` check applies as for every action. Put the admin on another hostname |
| The public listener exposes the endpoint | The endpoint exists only on the API and admin listeners, never on the public one |
| A path escapes the bundle (`../`, absolute paths, symlinks, hardlinks) | Extraction accepts only regular files and folders, rejects `..` and absolute names, creates files with `O_EXCL` inside a fresh per-request folder and never follows or creates links |
| A decompression bomb or a flood of entries | Caps on the compressed body, the decompressed bytes, the entry count and the total time, plus an idle timeout and at most four publishes at once |
| The bar is replaced by a publisher credential | The bar is never taken from the request. A publish uses the installed bar, and a stale `<id>.bar.tmp` is removed before the swap. A fresh instance without a bar answers `409` |
| The client forges `url`, `version`, `bytes`, `created`, `machine` or `publisher` | They are not accepted: unknown keys in `fields` are a `400`, and the server derives them |
| A publish is attributed to nobody | The identity the login mode returned is recorded as `publisher` in the manifest; an empty identity is refused with `403`. For Access service tokens the email claim is empty, so `service:<common_name>` is used |
| macOS `tar` adds `._*` AppleDouble files or `.DS_Store` | The server refuses them with a hint, and the CLI leaves them out (`COPYFILE_DISABLE=1`) |
| The Access session leaks | With `DUMPS_HTTPS_LOGIN=cloudflared` the token goes from `cloudflared` to a `0600` file in a temporary folder that is removed at the end. It is never printed or passed as an argument |
| The credential file leaks | It is only read by `curl`, through a path in `DUMPS_HTTPS_HEADERS_FILE`; the CLI refuses it unless its mode is `0600`, and the value never appears in the arguments or in `dumps config` |

Three limits to know. Without `--serve-dumps` or `--publish-only`, any identity the login mode accepts can overwrite any existing id, and `publisher` then names the last uploader. The only CSRF defense on this endpoint is the exact `Origin` check (plus the login), and the startup refusal compares only the `--origin` and `--base-url` strings, so it cannot detect two names that reach the same origin through a proxy. Service tokens are recorded as `service:<common_name>`, and a request with no identity is refused. `DUMPS_PUBLISH=on` keeps the flag when `install-dumpsd` rewrites the service; leave it off wherever publishing over ssh only is the policy.

A publisher is trusted with the content of the dump: the injected bar and footer are not a security boundary ([below](#third-party-html-shares-your-origin)). Per-user tokens and finer authorization belong to later work; this endpoint reuses the login mode and records who published.

### Publishing for a guest

`--publish-only` ([auth.md](auth.md#publish-only-instance)) removes the admin actions and the overwrite of other people's dumps. Guest pages run their JavaScript in an opaque origin, apart from your dumps:

- The response carries `Content-Security-Policy: sandbox allow-scripts ...` without `allow-same-origin`. Scripts, CDN libraries, forms, downloads and popups work, but the page cannot read cookies, storage or the HTML of other dumps, and cannot register a service worker. The server adds an in-memory `localStorage`, `sessionStorage` and `document.cookie` before the guest's code, so pages that use them run, but nothing survives a reload. IndexedDB is not available, and a `fetch` sends `Origin: null`.
- The header and the `text/html` type come from the same Caddy block, and the file on disk is `.txt`. Asking for `dumps-guest.txt` directly is a `404`, and a path that misses both blocks gets plain text, not a page. A proxy or CDN in front must keep the header and respect `Cache-Control: no-store`. If you serve `dumps/` with something other than `deploy/Caddyfile`, do not map `dumps-guest.txt` to HTML without the same header.
- The footer name comes from `--guest-authors`, never from the upload. The bar and footer are still part of the guest's document, so its CSS or JavaScript can move, hide or imitate them, and the page can navigate elsewhere, like any web page. Treat the footer as attribution, not as proof.
- A page goes live at once. A new dump sent through this instance stays off the home until an admin unarchives it (an ssh publish does not follow this rule), but that is not access control: anyone with the link can open it.
- Isolation starts with a binary that lists `guest-isolation` in `dumpsd capabilities`. Guest dumps published by an older `--publish-only` are plain `index.html` files with no isolation: have the guest publish them again, or remove them. To roll back, stop the publish-only process. Do not run it on an older binary.
- Only Caddy with the `@guest` block serves guest pages. With `dumpsd --static` or `--serve-dumps` the page is a `404`, and `--static` returns the raw file as plain text.
- `dumps pull` refuses a guest page, because it has no `index.html`.
- A guest can reserve any free id. Publishing over it by ssh keeps the guest as the owner, so the guest can replace that page later. Remove the dump first if you want the id back.
- The `404` on a taken id reveals that the id exists.
- With `--mcp-aud`, the guest's assistant can publish too ([auth.md](auth.md#publishing-over-mcp)). Text the assistant reads can try to make it publish something the guest did not ask for, and a published page is public at once. The tool is marked as a write that can overwrite, so clients can ask before each call; keep that confirmation on. It reaches only new ids and the guest's own pages.
- `/mcp` accepts a request with no `Origin`. The JSON content type and the refusal of any other `Origin` keep a third-party page from calling it with the guest's login.
- There is no quota per identity, only the `--publish-max-*` limits per upload.
- A guest cannot archive, rename or delete, not even their own dumps. A dump you archived stays archived when they publish it again. A dump you put on the home stays on the home, so a later upload by the guest shows there without another review.

## Third-party HTML shares your origin

Except for the guest pages above, every dump is served from the same origin, for example `https://dumps.example.com`. Scripts in one dump can read the cookies and `localStorage` of every other dump on that host (the home keeps the view preference in `localStorage`, for example), and can fetch their files. The injected bar also sets a small `dumps_tip` cookie there. A malicious dump can also pass as one of your pages (the bar and footer are injected HTML, not a security boundary), and a bad reputation can reach the whole domain.

The admin lives on another hostname and its API requires an exact `Origin`, so a malicious dump cannot trigger the admin by itself. Still, if the admin hostname is a subdomain of the same registrable domain as the dumps, cookies set on the parent domain can interfere.

Publish only HTML you wrote or trust. For content you do not trust (generated by others, from an unknown source), use a separate registrable domain, and a separate `dumps` instance with its own root. The same care applies to pages generated by an agent.

In local mode, the dumps and the admin are on different origins (different ports), and the API accepts only the admin origin. A dump's JavaScript cannot archive, rename or delete other dumps. Two things remain:

- Dumps still share the dumps origin with each other, as above.
- `--auth none` trusts any direct loopback request. It refuses requests that carry `X-Forwarded-For`, `Forwarded`, `Cf-Connecting-Ip`, `X-Real-Ip` or `Cf-Access-Jwt-Assertion`, but a local process that is not a browser can set `Origin` itself and call the API. Treat local mode as single-user.

## Trusted HTML in site.json

`tagline_html`, `host_card_html` and `footer_html` in `site.json` are inserted into the home as raw HTML ([configuration.md](configuration.md)). Treat `site.json` as code: only the server owner should be able to edit it.

## Secrets and files that must never be committed

- Tunnel credentials (`~/.cloudflared/<TUNNEL-UUID>.json`) and the `cert.pem` from `cloudflared tunnel login`.
- ssh private keys.
- Your real CLI config (`~/.config/dumps/config`) and any `site.json` with private text. The Access AUD tag is not a secret, since the JWT still needs a valid signature. It does identify your setup, together with the team domain and the admin hostnames, so keep the config private too.

Commit `examples/` only, with `example.com` hostnames.

## Privacy notes

- With `DUMPS_GA_ID` set, every dump and the home load `googletagmanager.com` and report page views and the `share` and `dumps_clean_mode` events. Leave it empty to disable it. The GA4 ID (`G-...`) appears in clear in the served HTML.
- Analytics start with Google Consent Mode set to denied: no analytics cookie is written until the visitor clicks Accept on a small banner (English or Portuguese, following the page language). The choice is stored in `localStorage` (`dumps-consent`) and the banner never shows again on that browser. Declining keeps cookies off; Google may still receive cookieless pings for modeling.
- Open Graph tags include the dump URL and, when present, the author names.
- The share buttons open WhatsApp and Telegram share links on click. Nothing is sent before that.

## Good practices

- Create the Access application before the DNS record of the admin.
- Never point the public hostname at the admin listener.
- Run `curl -i` against the admin host without a login and check that it does not return the listing.
- Reinstall `dumpsd` after you update the repository (`dumps install-dumpsd`). The CLI warns when the server version is behind.

## Reporting a vulnerability

Follow [../SECURITY.md](../SECURITY.md). Do not open a public issue for security problems.
