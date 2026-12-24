# Admin authentication

Published dumps are static and have no built-in login. A deployment can serve them publicly or restrict the entire artifact host with an upstream SSO or VPN policy. `DUMPS_AUTH` applies only to the admin API: `dumpsd serve` checks every request under `/_dumps/api/` with one of four modes, chosen with `--auth` (or `DUMPS_AUTH` in the CLI config). The default is `access`.

The listing page is static HTML. Its protection is the login in front of the admin host (Access, Tailscale), not `dumpsd`. The public host has no API. `dumpsd serve` only listens on loopback and refuses to start on any other address.

For an installed service, `DUMPS_AUTH` is `access`, `tailscale` or `jwt`. The CLI refuses `DUMPS_AUTH=none` for a service.

The identity check runs first. A failure returns `403 acesso negado`, and the reason is written to the log.

## access (Cloudflare Access)

Config: `DUMPS_AUTH=access`, `DUMPS_ACCESS_TEAM`, `DUMPS_ACCESS_AUD`, `DUMPS_ADMIN_ORIGIN`. Guide: [exposure/cloudflare.md](exposure/cloudflare.md).

`dumpsd` reads the `Cf-Access-Jwt-Assertion` header and verifies it itself, so a request that did not pass through Access cannot forge it. It fails closed on any problem.

What is checked:

- The token is present and at most 16 KiB, with three dot-separated parts.
- The header algorithm is `RS256`. Anything else (including `none` and `HS256`) is rejected.
- The signature verifies against the RSA key with the token's `kid`.
- `iss` equals `https://<team>` exactly.
- `aud` contains the configured AUD tag (a string or a list).
- `exp` is present and not past, `nbf` (if present) is not in the future, both with 60 seconds of clock leeway.

The signing keys come from `https://<team>/cdn-cgi/access/certs` and are cached:

- Keys are refreshed after one hour, with at least a minute between attempts (10 seconds before the first successful fetch).
- If a refresh fails, the cached keys keep working, up to 24 hours after the last successful fetch. After that every request is denied.
- An unknown `kid` is denied.

The `email` claim (or `common_name`, for service tokens that have no email) labels log lines and is recorded as `publisher` in the manifest of a dump published over HTTPS. It is not an authorization check: who may log in is decided by your Access policy. See [exposure/cloudflare.md](exposure/cloudflare.md).

## tailscale

Config: `DUMPS_AUTH=tailscale`, and optionally `DUMPS_TAILSCALE_ALLOW` (logins separated by spaces, one `--allow` flag each).

Uses the identity that `tailscale serve` adds in the `Tailscale-User-Login` header.

- The TCP peer must be loopback. Anything else is denied.
- The header must be present and not empty.
- With one or more `--allow <login>` (`DUMPS_TAILSCALE_ALLOW`), the login must be in the list (case-insensitive). With none, any login that reaches the listener is accepted.

This mode trusts a plain header. It is safe only when `tailscale serve` is the only way to reach the admin listener. `dumpsd` accepts the header from any loopback connection, so do not put any other proxy or tunnel in front of it that could pass a client-supplied `Tailscale-User-Login` through, and never reach it through Funnel or a public hostname. See [exposure/alternatives.md](exposure/alternatives.md).

## jwt (OIDC or IAP token, Google Workspace)

Config: `DUMPS_AUTH=jwt` with the keys below, which `install-dumpsd` writes into the service as the `dumpsd serve` flags in the table. You can also run `dumpsd serve --auth jwt` yourself (a unit file, a container). It binds to loopback by default; `--listen-any` is accepted with this mode for a container, see [container.md](container.md). The CLI never passes `--listen-any` to a service it installs.

| Key | Flag | Required |
|-----|------|----------|
| `DUMPS_JWT_ISSUER` | `--jwt-issuer` | yes |
| `DUMPS_JWT_AUDIENCE` | `--jwt-audience` | yes |
| `DUMPS_JWT_JWKS_URL` | `--jwt-jwks-url` | yes, must be `https://` |
| `DUMPS_HD` | `--hd` | yes, a domain without `@` |
| `DUMPS_JWT_HEADER` | `--jwt-header` | no, letters, digits and `-` |
| `DUMPS_JWT_ALG` | `--jwt-alg` | no, `RS256` or `ES256` |
| `DUMPS_JWT_GROUPS_CLAIM` | `--jwt-groups-claim` | no |
| `DUMPS_ROLE_PUBLISHER` | `--role-publisher`, one per item | no |
| `DUMPS_ROLE_ADMIN` | `--role-admin`, one per item | no |
| `DUMPS_JWT_ALLOW` | `--allow`, one per item | no |

The last three are space-separated lists, and each item must be an email or `@group` (the same rule `dumpsd` applies). These three accept `+` (`ada+dumps@example.com`) on top of the usual characters; `%`, `$`, `&` and `<` stay refused. `+` is safe in the systemd unit, the launchd plist and the runit script the CLI writes. A missing required key, a non-`https` JWKS URL, an invalid list item or a value with a character outside `A-Z a-z 0-9 : / . _ @ -` makes `install-dumpsd` exit 1 before anything is replaced, instead of leaving a service that restarts in a loop. Optional keys that are not set add no flag, so the `dumpsd` defaults apply.

Because the unit needs a `dumpsd` that knows `--auth jwt`, `install-dumpsd` checks that the new binary lists `auth-jwt` in `dumpsd capabilities` before swapping it (exit 4 otherwise), and `rollback-dumpsd` refuses to go back to a binary without `auth-jwt` while the installed unit uses `--auth jwt`.

```text
dumpsd serve --base-url <url> --origin <url> --auth jwt \
  --jwt-issuer <issuer> --jwt-audience <aud> --jwt-jwks-url <https url> --hd <domain> \
  [--jwt-header <name>] [--jwt-alg RS256|ES256] [--jwt-groups-claim <claim>] \
  [--role-publisher <email|@group>]... [--role-admin <email|@group>]... [--allow <email|@group>]...
```

| Flag | Default | Meaning |
|------|---------|---------|
| `--jwt-issuer` | required | Exact `iss` of the token |
| `--jwt-audience` | required | The token's `aud` (a string or a list) must contain this value |
| `--jwt-jwks-url` | required | Where the public keys are fetched. It must be `https://`, and a redirect to anything but `https` is refused |
| `--hd` | required | Google Workspace domain. The `hd` claim must be present and equal to it. Domains are case-insensitive: both the flag value and the claim are lowercased before comparing, and an empty value is refused at startup |
| `--jwt-header` | `Authorization` | Header that carries the token. `Authorization` takes `Bearer <token>`. Any other name (for example `X-Goog-Iap-Jwt-Assertion`) takes the bare token |
| `--jwt-alg` | `RS256` | The only accepted algorithm: `RS256` or `ES256`. One value, so a token that names the other one is rejected |
| `--jwt-groups-claim` | `groups` | Claim read for `@group` entries. A string or a list of strings |

The checks are the same fail-closed ones as `access` (same code): token present, at most 16 KiB, three parts, the single configured algorithm (`none` and `HS256` are rejected), signature against the key with the token's `kid` (an RSA key for `RS256`, a P-256 key for `ES256`; a key of the other type in the key set is ignored), `iss`, `aud`, mandatory `exp` and optional `nbf` with 60 seconds of leeway. The key cache is the same: refresh after one hour, at least a minute between attempts, cached keys usable up to 24 hours after the last good fetch, unknown `kid` denied. On top of that, `jwt` adds:

- `hd` must be present and equal to `--hd`.
- `email_verified`, when present, must be `true` (the boolean or the string `"true"`). Absent is accepted, since IAP tokens do not carry it.
- The `email` claim must be present. It is lowercased and is the identity logged and recorded as `publisher` in the manifest.

A token without the `hd` claim (an account outside Google Workspace, including some IAP tokens) is refused. With no `--allow`, every account of the `hd` domain can read.

Typical values, NOT VERIFIED against the providers and to be confirmed in Google's documentation before you rely on them (this includes IAP signing with `ES256`, its `iss`, JWKS URL and `aud` format, and the claim that IAP tokens carry no `email_verified`). Google sign-in: issuer `https://accounts.google.com`, JWKS `https://www.googleapis.com/oauth2/v3/certs`, `RS256`. Identity-Aware Proxy: issuer `https://cloud.google.com/iap`, JWKS `https://www.gstatic.com/iap/verify/public_key-jwk`, `ES256`, header `X-Goog-Iap-Jwt-Assertion`, audience `/projects/<number>/apps/<id>` (or the backend service form shown in the IAP settings).

### Roles

`jwt` is the only mode with roles. There are three, each one including the one before it:

| Role | Who | What it can do |
|------|-----|----------------|
| reader | Anyone who passes the checks above. With `--allow`, only the listed people and groups | Authenticate. The API calls themselves need a higher role |
| publisher | Listed in `--role-publisher` (or admin) | `POST /_dumps/api/publish` |
| admin | Listed in `--role-admin` | `archive`, `unarchive`, `title`, `delete`, and also publish |

Each flag is repeatable, and each value is either an email (`ada@example.com`, compared in lowercase) or `@<group>`, which matches when the group claim (`--jwt-groups-claim`) contains `<group>` (compared in lowercase). A value that is neither is refused at startup. An email in `--allow` or in a role list does not need to be in the `--hd` domain, but the token still has to be.

- Default: everyone who passes `hd` reads, nobody publishes, nobody administers. Publishing and the admin API are open only to who you list.
- `--allow` narrows readers. A publisher or an admin does not need to be in it.
- The role is checked after the login, the method and the `Origin`. A person without the role gets `403` and the log says which role was missing. The `404` for an unknown action and the `415` of the publish endpoint come only after the role check.
- `--jwt-issuer`, `--jwt-audience`, `--jwt-jwks-url`, `--hd`, `--jwt-header`, `--jwt-alg`, `--jwt-groups-claim`, `--role-publisher` and `--role-admin` are refused whenever they are passed with any other `--auth`, so a role list is never silently ignored.

The other modes do not have roles: every identity they accept is both admin and publisher, as before. The exception is `--publish-only`, below.

### Publish-only instance

`dumpsd serve --publish --publish-only` is for letting someone publish without making them an admin. Run it as a second process on the same `--root`, with its own port, its own hostname in `--origin` and its own login (for `access`, a separate Access application, so a separate `--aud`). Your main process stays as it is.

```text
dumpsd serve --listen 127.0.0.1:8092 --base-url <dumps url> --origin <publish url> \
  --auth access --team <host> --aud <aud of the publish application> --publish --publish-only \
  --guest-authors <root>/guest-authors.json
```

- Only `POST /_dumps/api/publish` and `GET /healthz` exist, plus `/mcp` when `--mcp-aud` is set ([below](#publishing-over-mcp)). Every other path answers `404` before the login, including `archive`, `unarchive`, `title` and `delete`.
- Every identity is a publisher, never an admin, whatever the login mode says. With `jwt`, the publisher role is still required.
- A new dump records the identity as `owner`. Publishing over an existing id works only for its owner; anyone else, or a dump with no owner, gets the same `404` and nothing changes.
- A new dump starts off the home, with or without `--hidden`: the server archives it. An admin puts it on the home with `dumps unarchive <id>` or from the listing of the main process. Publishing again keeps the state the dump has, so a dump already on the home stays there, unless the guest passes `--hidden`. Off the home is not private: anyone with the link can open the dump.
- `--guest-authors` is required. It is a JSON object from identity to the name shown in the footer, for example `{"ana@example.com": "Ana Souza"}`, read at startup. An identity that is not in the file gets `403`. The `authors`, `bar` and `footer` of the upload are ignored, and the identity itself never goes into the page. Keep the file outside `dumps/`, with mode `0600`.
- The guest sends one self-contained `index.html` in UTF-8, up to 16 MiB. The server stores it as `dumps/<id>/dumps-guest.txt`, with the bar and footer, and never as `.html`. Only the `@guest` block of `deploy/Caddyfile` serves that file as a page, and the same block sets `Content-Security-Policy: sandbox`. Copy the block into your Caddyfile before you start this process; without it the page is a `404`. See [security.md](security.md#publishing-for-a-guest).
- A service token is the identity `service:<common_name>`. Replacing the token changes the identity, and the new one does not own the old dumps.

With Cloudflare Access, prefer the guest's own account over a service token: an Access application for the publish hostname with one Allow policy for that person's email. The guest runs `cloudflared access login --quiet <publish url>` once per session and sets `DUMPS_HTTPS_LOGIN=cloudflared` ([configuration.md](configuration.md#publishing-over-https)). The public dumps hostname needs no login. This needs a machine with the CLI, `cloudflared` and a browser, such as Claude Code on the guest's computer. A remote session on claude.ai does not have them; use MCP there.

### Publishing over MCP

With `--mcp-aud`, the publish-only process also answers `/mcp`, a remote [MCP](https://modelcontextprotocol.io) server with one tool, `publish_page`. The guest adds `https://<publish host>/mcp` as a connector in their assistant, signs in through Cloudflare Access, and publishes from there. It needs no CLI and no `cloudflared` on the guest's side.

```text
dumpsd serve ... --auth access --team <host> --aud <aud of the publish application> \
  --mcp-aud <aud of the /mcp application> --publish --publish-only --guest-authors <root>/guest-authors.json
```

- `/mcp` has its own Access application, with Managed OAuth ([setup](exposure/cloudflare.md#option-publish-over-mcp)). `dumpsd` checks each path against its own AUD only, so a login for the API is refused on `/mcp` and the other way round. It does not start if the two are equal.
- `--mcp-aud` needs `--publish-only` and `--auth access`. The other login modes are refused.
- `publish_page` takes `title`, `html`, an optional `id` and an optional `thumbnail_jpeg_base64`. Any other argument is an error. The rules of this section apply unchanged: the author name comes from `--guest-authors`, the owner is the identity of the login, a new page starts off the home, and an `id` works only when it is free or already yours. `title` replaces the title of the page, as `--title` does in the CLI.
- The same identity owns its pages on both paths, so a page published with the CLI can be updated over MCP.
- `thumbnail_jpeg_base64` is the cover for the home card and the link preview: a 16:10 JPEG in base64, from 320x200 to 1920x1200, up to 512 KiB. 640x400 under 40 KB is enough. The server decodes it, re-encodes it without metadata and never opens the page to make one. An invalid image refuses the whole call and nothing changes. Without the argument, a new page gets a generic cover drawn by the server (none if the HTML declares its own `og:image`) and an update keeps the one it has.
- A client that still shows the old tool, without that argument, can declare the cover in the `<head>` of the HTML: `<meta name="dumps-thumbnail" content="data:image/jpeg;base64,...">`. The same checks apply, the argument wins over the tag, and only a `data:` URI is accepted: the server never fetches an address. The tag counts toward the 2 MiB of HTML and stays in the page.
- For a page with only the generic cover, the server owner can add a real one with [`dumps thumb <id>`](local.md#thumbnails).
- There is no tool to list, read, archive or delete.
- The assistant writes the whole HTML as the argument of the call, so its own output limit usually comes first. The server accepts up to 2 MiB of HTML here, against 16 MiB with the CLI. For a large page, use the CLI.
- The checks run in this order: login (`403`), `POST` (`405`), `Origin` (`403`), name in `--guest-authors` (`403`), `Content-Type: application/json` (`415`), size (`413`). `Origin` may be absent here, because assistants call from a server; when present, it must equal `--origin`.

## none

Config: there is no key to set for a service. `dumps serve-local` starts `dumpsd` with `--auth none` by itself and does not read `DUMPS_AUTH`.

`none` accepts only direct loopback connections and sets no identity (`local` in the logs). It also refuses, with the same `403`, any request that carries one of these headers, which proxies and tunnels add:

- `X-Forwarded-For`
- `Forwarded`
- `Cf-Connecting-Ip`
- `X-Real-Ip`
- `Cf-Access-Jwt-Assertion`

The CLI refuses `DUMPS_AUTH=none` for an installed service. There is one use for this mode: local mode, where only you reach the port.

Do not put `none` behind a proxy or tunnel. The header check catches proxies that add those headers, but a proxy on the same machine that adds none of them still connects from loopback and would pass. On a shared machine, any local user can call the API directly.

`--static` (serving the site from `dumpsd` itself) is allowed with `--auth none`, or with `--auth jwt` together with `--serve-dumps`; `access` and `tailscale` are refused because only `jwt` carries a verified email and roles. It requires `--admin-listen` on a different loopback port. With `--auth none`, the admin listener also serves the listing page without a login. With `--auth jwt --serve-dumps`, both listeners require a valid token and the listing shows only the dumps the caller may read. In both cases only the admin listener has the API. See [local.md](local.md).

## Checks that apply in every mode

After authentication, in this order:

1. Method must be `POST` (otherwise `405`, with `Allow: POST`).
2. The `Origin` header must equal `--origin` (`DUMPS_ADMIN_ORIGIN`) exactly, character by character: scheme, host and port (otherwise `403`). In local mode the origin is `DUMPS_ADMIN_ORIGIN` or `http://localhost:<port of DUMPS_ADMIN_LISTEN>`, so open the admin through `localhost`, not `127.0.0.1`. This blocks cross-site requests from a browser that is logged in. A request with no `Origin` is rejected.
3. `Content-Type` must be `application/json` (otherwise `415`).
4. The body is at most 4 KiB and must be a JSON object with only the fields `id` and `title`. Unknown fields are rejected (`400`).
5. `id` must match `^[a-z0-9][a-z0-9-]{0,62}$` (otherwise `400`).
6. Actions are `archive`, `unarchive`, `title` and `delete`. Others return `404`.
7. For `title`, the value is trimmed and collapsed to single spaces, must be valid UTF-8 without control or invisible format characters, and must be 1 to 200 characters (otherwise `400`).

The `Origin` check and the JSON content type keep a third-party page from firing actions with your login (CSRF). A plain form `POST` does not pass.

Responses are sent with `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.

## Fronting with something else

The `jwt` mode covers a proxy or provider that sends a signed OIDC or IAP token for a Google Workspace domain. There is no built-in mode for other identity-aware proxies such as oauth2-proxy or basic auth. Using one in front of the admin host does not make `dumpsd` verify it, and `--auth none` is not a safe way to combine them (see above). This is not supported natively yet. Use `access`, `tailscale` or `jwt`, or manage dumps from the CLI over ssh (`dumps archive`, `edit`, `rm`), which needs no admin host.

A safe way to add another provider is a mode in `dumpsd` that validates the identity inside the binary, as `jwt` does.
