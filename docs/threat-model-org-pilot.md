# Threat model: organization pilot on Kubernetes

**Status:** proposal. Nothing here is implemented. This page is the short threat model that comes before the preparation work, so each change can point at a decision instead of an opinion.

It covers one deployment shape: a single organization runs dumps on its own Kubernetes platform, readers and publishers sign in with the organization's Google Workspace accounts, and `dump-this` publishes to the internal instance by default. It builds on [security.md](security.md), [auth.md](auth.md), [enterprise.md](enterprise.md) and the [roadmap proposal](enterprise-roadmap.md). Organization hostnames, tenants, group names and policies stay in private configuration, never in this repository.

## What changes from today

| Today | In the pilot |
|-------|--------------|
| Publish is ssh and rsync into a host | A pod has no ssh. Publishing needs an authenticated HTTPS path |
| `dumpsd` checks identity with Cloudflare Access, Tailscale or, since slice 2, a signed OIDC or IAP token (`--auth jwt`, with `hd` and roles) | Identity comes from the platform ingress and Google Workspace |
| `dumpsd serve` refuses any non-loopback `--listen` unless `--listen-any` is set, and that flag is accepted only with an identity-verifying auth mode | An ingress and kubelet probes cannot reach a pod's loopback, which the sidecar pattern or `--listen-any` solves ([container.md](container.md)) |
| State is a directory with `flock` | A persistent volume, one writer |
| Readers are public unless an upstream gate exists | Every route, readers included, must sit behind the gate |
| The proxy serves the files and `dumpsd serve` answers only `/_dumps/api/*` and `/healthz` | A pod needs a process that serves `dumps/` too. `--static` exists and, with `--auth jwt --serve-dumps`, serves `dumps/` with owner-or-admin reads (slice 1 of the per-dump access work); without that flag it is allowed only with `--auth none`. Section 7 proposes that the enterprise build serves the artifacts itself, which departs from [security.md](security.md) and [architecture.md](architecture.md); those pages must be updated when it lands |

## Assets

1. The published HTML, which may be internal material.
2. The right to publish, overwrite and delete dumps.
3. The identity of who published what.
4. The integrity of home, listing and manifests (one writer, atomic swaps).

## Threats and decisions per surface

### 1. Reading dumps and the home

| Threat | Mitigation | Decision |
|--------|------------|----------|
| A route reaches `dumpsd` without passing the gate (second ingress, `NodePort`, a `Service` exposed by mistake) | One ingress rule covers the whole artifact host. A `NetworkPolicy` lets only the ingress controller reach the pod. Test with an unauthenticated `curl` against every host and expect a redirect to login or `401` | Required |
| A Google account outside the organization signs in | The gate restricts by the verified hosted domain (`hd`) claim, never by email suffix | Required |
| `--hidden` is read as privacy | Keep the existing rule: `--hidden` is not a boundary. The gate is | Document |
| Readers of one team read another team's dumps | Not solved by SSO: all dumps share one origin ([security.md](security.md)). With `--serve-dumps` only the owner and admins can read a dump, so a reader on another team no longer sees it; sharing and groups do not exist yet. One instance per trust group otherwise | Mitigated with `--serve-dumps`; otherwise accept for the pilot, one trust group. Section 7 (per-dump access on every read) supersedes this row once it exists |

### 2. Admin API (`/_dumps/api/*`)

| Threat | Mitigation | Decision |
|--------|------------|----------|
| Any pod in the cluster calls the API and sets `Origin` itself | `NetworkPolicy` so only the ingress reaches the pod, plus `dumpsd` verifying the caller itself, not trusting the network | Required |
| `dumpsd` only verifies a signed token in the Cloudflare Access mode, so behind another gate it would verify nothing | New auth mode that verifies a signed OIDC or IAP style JWT: signature, `iss`, `aud`, `exp`, `nbf`, and `hd` for Workspace. Fail closed, as the Access mode does | Required, new mode |
| Any signed-in employee can archive or delete any dump | Separate roles: reader, publisher, admin. Authorization from a group or an allowlist, because a successful Google login is not authorization | Required |

### 3. Publish path without ssh

| Threat | Mitigation | Decision |
|--------|------------|----------|
| A shell into the pod or `kubectl cp` becomes the publish route | Do not use them. Add a publish endpoint on `dumpsd` that takes a bundle over HTTPS and runs the same `prepare` and `activate` code | Required |
| Long-lived shared credential leaks from agent configuration | Prefer a short-lived token tied to the user's Google identity. A service credential only for automation, scoped to publishing, rotated, never in a repository | Required |
| Oversized or malformed bundle, path traversal | Reuse the id rules of `activate` and rebuild in `dumpsd` the folder checks that live only in the bash CLI today (symlinks resolving inside the folder, blocked paths, `.git` and `.DS_Store` exclusions), because a bundle endpoint bypasses the CLI. Add a size cap and a request timeout. Reject anything outside the id folder | Required |
| Nobody knows who published | Record the authenticated publisher in the manifest and log each publish and delete | Required |
| A publisher overwrites someone else's dump | Decide ownership: only the original publisher or an admin may republish an id | Open |

### 4. The dump's own HTML (untrusted)

| Threat | Mitigation | Decision |
|--------|------------|----------|
| A dump's JavaScript runs with the reader's gate session on the same origin, so it can fetch other dumps | Accepted today for trusted authors ([security.md](security.md)). Publish only HTML you wrote or trust | Accept, document |
| The same script calls the publish or admin API with that session | Serve the API on a different origin from the dumps, as local mode already does. Authenticate it with a bearer token, not a cookie, and keep the exact `Origin` check | Required |
| Third-party requests and analytics from a dump or the bar | Keep `DUMPS_GA_ID` empty and review external fonts and scripts in the organization's own policy | Required |

### 5. Storage and runtime

| Threat | Mitigation | Decision |
|--------|------------|----------|
| Two replicas, or an overlapping rolling update, run two writers on one volume | One replica, `Recreate` update strategy, `ReadWriteOnce` volume. `flock` protects one node, not a shared network filesystem | Required |
| Loss of the volume | Scheduled volume snapshots and a restore test. Out of scope: S3 backend | Required |
| Loopback-only bind blocks the ingress and probes | Choose one: a sidecar proxy in the pod that listens on the pod IP and forwards to loopback (every request then arrives as loopback, so the `none` and `tailscale` modes would accept anything the sidecar forwards: it is only valid with an identity-verifying auth mode), or an explicit opt-in flag for a non-loopback bind that is only valid with an identity-verifying auth mode | Decided: the sidecar is the recommended pattern and `--listen-any` is the opt-in, both described in [container.md](container.md) |
| The container image carries more than needed | Build from a tagged release, pin by digest, run as non-root with a read-only root filesystem, writable only on the volume. `dumpsd` is stdlib only and `CGO_ENABLED=0` | Required |

### 6. The `dump-this` agent

| Threat | Mitigation | Decision |
|--------|------------|----------|
| Internal material goes to a public or personal destination | The enterprise profile defaults to the internal instance. The fallbacks (the signed-in Claude account, ChatGPT Sites in Codex) are used only when their audience is verified as private to the organization, as [enterprise.md](enterprise.md) already says | Required |
| The agent publishes with a personal account on a corporate machine | The skill uses the account already signed in and never switches accounts | Keep |
| Destination, token or policy committed to a repository | Keep them in a private managed configuration or plugin overlay | Required |

### 7. Accounts, per-dump access and usage data

| Threat | Mitigation | Decision |
|--------|------------|----------|
| A dump is readable by someone it was not shared with | In the enterprise build `dumpsd` serves the artifacts itself and checks the caller against the dump's access list on every read. The list lives in the manifest. A new dump is private to its owner and can be opened to named people, Google Workspace groups or the whole organization | Decided |
| A gateway rule outside the repo drifts from the real access list | Do not enforce per dump at the gateway: the gateway only proves identity, `dumpsd` decides | Decided |
| Per-user sharing defaults, roles, MCP tokens and the audit log need storage that files do not give | A storage interface with two implementations: SQLite with a pure Go driver on the volume for the pilot, and PostgreSQL later. SQL stays portable and migrations are versioned. The database is part of the enterprise build only (build tag), so the core `dumpsd` stays standard library only and `CGO_ENABLED=0`. The driver adds a `require` and `go.sum`, so the enterprise build is a separate module or CONTRIBUTING gets an explicit exception | Decided |
| A stolen MCP or API token | Store only a hash, short lifetime, bound to the Google identity, revocable, scoped to publish and list the caller's own dumps | Required |
| Usage data becomes surveillance of employees | One server-side event stream with no content: action, actor, dump id, source, harness, size, result. Reports are aggregate by default. Only the dump's owner sees who read it. Only admins see identity, and only for privileged actions in the audit log. Define retention before the pilot | Decided |

## Preparation work this derives

Items 1 to 6 come from the surfaces above and 7 to 10 from the access, storage and usage decisions. Each item is one vertical slice, in an order that unblocks the next.

1. **Publish over HTTPS.** A `dumpsd` endpoint that accepts a bundle and a CLI transport that uses it, end to end on a local instance, with size cap, timeout and the publisher recorded in the manifest.
2. **Identity-verifying auth mode (done: `--auth jwt`).** A mode that verifies a signed OIDC or IAP style JWT, including `hd`, with an allowlist or group for roles. Used by the admin API and the publish endpoint.
3. **Container-ready listener.** Resolve the loopback question (sidecar or opt-in flag) and ship the image with probes on `/healthz`. Done: [container.md](container.md).
4. **Kubernetes packaging.** Manifests for one replica, `Recreate`, a `ReadWriteOnce` volume, a `NetworkPolicy`, snapshots, and the values the platform needs, with the organization's values kept private. Done: [kubernetes.md](kubernetes.md).
5. **`verify` behind a login (done).** `dumps verify` authenticates its HTTP checks with `DUMPS_HTTPS_HEADERS_FILE`, and reports a protected origin without a credential as inconclusive (exit 6) instead of failed. The credential goes to the host of `DUMPS_URL`, which can differ from the admin origin it was made for, so only use destination configs you trust, as with `publish`. See [configuration.md](configuration.md#verify-an-instance).
6. **Enterprise profile for `dump-this`.** Default to the internal destination with the verified-audience fallbacks, shipped as a private overlay.
7. **Per-dump access on every read.** Make `dumpsd` serve the artifacts in the enterprise build and verify the caller against the manifest access list on each read.
8. **Storage interface and account settings.** The interface, the SQLite implementation, migrations and the account screen with the default sharing.
9. **Usage events and admin views.** The event stream, retention, and the aggregate views in the admin panel.
10. **ACL matrix eval.** A test matrix of user, role, visibility and action against the expected result, run in CI with the new auth mode.

## Open decisions

- Who approves the pilot in the organization.
- Who may publish: everyone in the domain or a group (the access categories decide, but the default role is open).
- Who may overwrite an existing id.
- Sidecar or opt-in bind for the listener.
- Whether one trust group per instance is enough until per-dump access lands.

## Not covered

Bringing up the infrastructure, an S3 backend, native Google sign-in inside `dumpsd` (the roadmap proposal), and any change to the code. Those follow this page.
