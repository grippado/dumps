# Promote a version

A new `dumpsd` reaches your real instances in three steps, always in this order: local, then an intermediate host, then the phone. A step starts only when the previous one passed, and the phone also needs the owner's explicit ok. Every step ends with a recorded result. Nothing here is automated: you run each command and write down what happened.

The hosts are described in [hosts/linux.md](hosts/linux.md), [hosts/macos.md](hosts/macos.md) and [hosts/android-termux.md](hosts/android-termux.md). The commands used here are described in [configuration.md](configuration.md). In this page, `dumps` is `cli/dumps` from the checkout you are promoting.

## Rules

- The version comes from git. On a commit with the exact tag `vX.Y.Z` the version is `X.Y.Z`. On any other commit it is the hash of the last commit that touched `server/`. With uncommitted changes in `server/` it is `<hash>-dirty.<checksum>`.
- Step 1 may run on an untagged candidate commit. Steps 2 and 3 run only from a checkout of the release tag. Record the step as `failed` for a build outside the tag and for any version that is not `X.Y.Z`, with or without `-dirty`: nothing in the CLI enforces this, so it is your check.
- Creating the tag is the owner's decision. This page describes the rule and never runs it.
- Check the build before steps 2 and 3. The first command must print the tag and the second must print nothing, for any path: the bar comes from `web/` and the CLI from `cli/`, not only from `server/`.

```bash
git describe --tags --exact-match HEAD
```

```bash
git status --porcelain
```

- Name each real instance with a registered destination (`dumps dest add`, see [Destinations](configuration.md#destinations)) and pass `--to <destination>` to every command in steps 2 and 3. Without `--to`, the command uses your default config, which may be a real instance.
- `./page.html` in this page is any small HTML file you create for the check, for example one with a heading. The check dump is published with `--hidden`, so it never appears on a home, and it is removed at the end of each step.
- To roll back, see [Going back](#going-back).

## Record the results

Copy this table and fill it in as you go. Use `passed`, `failed` or `not tested`, with the version and the date.

| Step | Result | Version | Date |
|------|--------|---------|------|
| 1. Local, isolated instance | | | |
| 2. Intermediate host | | | |
| Owner's ok for the phone | | | |
| 3. Phone | | | |

If a step fails, stop, record `failed` with the failing command and exit code, and mark the later steps `not tested`.

## Step 1: local, isolated instance

The goal is an instance that shares nothing with a real one: its own root, ports, config and data, with the admin opened through `localhost`. Pick an empty directory and call it `<dir>`. Choose two free ports; the examples use 18990 and 18991. Run every command in a shell with no `DUMPS_*` variable exported except the `DUMPS_CONFIG` set below, so nothing from the environment overrides the config.

1. Create the root.

```bash
mkdir -p <dir>/root
```

2. Write `<dir>/config` with these lines.

```text
DUMPS_HOST=local
DUMPS_ROOT=<dir>/root
DUMPS_URL=http://localhost:18990
DUMPS_LISTEN=127.0.0.1:18990
DUMPS_ADMIN_LISTEN=127.0.0.1:18991
DUMPS_SERVICE=none
```

3. Point the CLI at it and check the effective configuration. The root, URL and listeners must be the ones above, `host` must be `local` and `service` must be `none`: that is what keeps `install-dumpsd` from touching a real service. Repeat the export and this check in every terminal you use.

```bash
export DUMPS_CONFIG=<dir>/config
```

```bash
dumps config
```

4. Build and install `dumpsd` into the isolated root. It runs the Go tests first. It prints the installed version.

```bash
dumps install-dumpsd
```

5. Publish a page. This also writes the bar, which `verify` compares.

```bash
dumps publish ./page.html --id promotion-check
```

6. In a second terminal with the same `DUMPS_CONFIG`, serve it. Leave it running.

```bash
dumps serve-local
```

7. Back in the first terminal, verify. It must print four `ok` lines and exit 0.

```bash
dumps verify
```

8. Open `http://localhost:18990/promotion-check/` and `http://localhost:18991/_dumps/` in a browser. Use `localhost`, not `127.0.0.1`: the admin compares the `Origin` header as exact text. Archive and unarchive the page from the admin.

9. Optional rehearsal of the return. Stop `serve-local`, check out the previous release tag, run `dumps install-dumpsd`, check out the candidate again, run `dumps install-dumpsd` once more, then follow [Going back](#going-back) and finish with `dumps rollback-dumpsd`.

10. Stop `serve-local` with Ctrl-C and confirm the ports are free. Delete `<dir>` when you no longer need it.

Result: `passed` when steps 3 to 8 behave as written. Record `failed` with the first command that did not.

## Step 2: intermediate host

This is the always-on host you trust before the phone. Check out the release tag, confirm the build as in [Rules](#rules), and run everything with `--to <destination>`.

1. Install the new binary. It tests, builds for the destination, replaces `bin/dumpsd`, keeps the replaced binary as `bin/dumpsd.<version>` (when the installed one answers `version` and differs from the new one) and updates the service.

```bash
dumps install-dumpsd --to <destination>
```

2. If this is an upgrade from v1.1.0, do the manual steps in [Updating from v1.1.0 to v1.2.x](#updating-from-v110-to-v12x) now.

3. Verify. Here only `barra` may fail, because the new bar is not written yet. Any other failed check ends the step.

```bash
dumps verify --to <destination>
```

4. Publish once, so the new bar is written, then verify again. `barra` fails on a new instance, or after an install with a new bar, until this publish. Dump pages published earlier keep the old bar: it only reaches them on a later publish of each one.

```bash
dumps publish ./page.html --id promotion-check --hidden --to <destination>
```

```bash
dumps verify --to <destination>
```

5. Open the home, `promotion-check` and the admin of the destination in a browser.

6. Remove the check dump.

```bash
dumps rm promotion-check --to <destination>
```

Result: `passed` when the second `verify` exits 0 and the browser check works. Exit 3 means the host could not be reached over ssh, 4 means a check failed, and 6 means `home`, `manifesto` or `barra` could not run because the origin is protected: record `partial` with the exit code, then set `DUMPS_HTTPS_HEADERS_FILE` and run again, or do those checks in the browser and say so. Exit 6 comes from a heuristic (a login redirect to another host, a 401, or a 403 with a gate header), and `verify` reads the credential file only on the ssh transport: for an https-only destination it does not run, so verify through an ssh destination of the same instance.

`verify` has limits. The `versão` check reads the installed binary, not the process that answers over HTTP, so a service that was not restarted still passes it. The HTTP checks run from your machine and send a credential only when `DUMPS_HTTPS_HEADERS_FILE` is set, so a destination behind a login leaves them inconclusive (exit 6). `verify` never prints that credential. A repo with no version to compare still passes `versão`, without comparing anything. See [Verify an instance](configuration.md#verify-an-instance).

## The owner's ok for the phone

Before step 3 the owner of the instance writes an explicit ok in the results table: who, when and which version. Without it, step 3 stays `not tested`. A passed step 2 is not an ok.

## Step 3: phone

Same commands as step 2, with the phone destination. The service is `termux-runit`.

1. Install.

```bash
dumps install-dumpsd --to <destination>
```

2. Do the manual steps for an upgrade from v1.1.0 if they apply, in the phone's Caddyfile. Caddy runs there as a runit service, so reload it as described in [Updating from v1.1.0 to v1.2.x](#updating-from-v110-to-v12x).

3. Verify, publish once and verify again, as in step 2. The first `verify` may fail only on `barra`.

```bash
dumps verify --to <destination>
```

```bash
dumps publish ./page.html --id promotion-check --hidden --to <destination>
```

```bash
dumps verify --to <destination>
```

4. Open the home on the phone's public URL in a browser.

5. Remove the check dump.

```bash
dumps rm promotion-check --to <destination>
```

Result: `passed` when the second `verify` exits 0.

## Updating from v1.1.0 to v1.2.x

Installing the binary does not change the Caddyfile you already run. A server that serves `/manifest.webmanifest` through Caddy needs two lines that were added to `deploy/Caddyfile` after v1.1.0. Do this on each host that runs Caddy, after `install-dumpsd`.

1. Copy these two lines from `deploy/Caddyfile` into the public site block of the Caddyfile in use, next to its `root` line.

```text
@manifest path /manifest.webmanifest
header @manifest Content-Type application/manifest+json
```

2. Reload Caddy. On a systemd host:

```bash
sudo systemctl reload caddy
```

   On the phone, where Caddy is a runit service (use the name it was registered with; `SVDIR=$PREFIX/var/service sv status` lists the services):

```bash
SVDIR=$PREFIX/var/service sv restart caddy
```

   On a Mac, where Caddy runs from `caddy run` or your own launchd agent, reload it with the Caddyfile in use, or restart the process:

```bash
caddy reload --config <Caddyfile>
```

3. Rebuild the home, the PWA manifest and the icons.

```bash
dumps regen --to <destination>
```

4. Verify. `manifesto` must pass.

```bash
dumps verify --to <destination>
```

The bar is a separate step. The new bar is written only on a `dumps publish`, so `barra` fails until the next one, and every page published before keeps the bar it had. Republish a page to give it the new bar.

## Going back

`install-dumpsd` keeps the binary it replaced as `bin/dumpsd.<version>` in the root, and only the last one. `rollback-dumpsd` puts that copy back.

```bash
dumps rollback-dumpsd --to <destination>
```

What to expect:

- It only restarts the service. It does not rewrite the unit or the plist, so a change that `install-dumpsd` made to them stays. With `DUMPS_SERVICE=none` there is nothing to restart.
- The binary it replaces is kept the same way, so running it again goes forward.
- It exits 4 when there is no copy yet, which happens before the first `install-dumpsd` that replaced a binary or when the installed binary did not answer `version`, or when there is more than one `bin/dumpsd.*` in the root (keep only the one to restore).
- It exits 5 when the binary was swapped but its final `version` failed. Check `bin/dumpsd` and the service.
- A second `install-dumpsd` replaces the copy, so roll back before installing again.
- It does not undo the bar written by a publish, so `barra` can fail after a rollback until you publish from the older checkout.
- If a later release changes the flags the service runs with, the older binary may not start under the newer unit.

To verify a rollback, check out the tag of the version you went back to and run `dumps verify --to <destination>`. From a newer checkout, `versão` reports the mismatch, which is correct. Releases up to v1.2.0 have no `verify` and no `rollback-dumpsd`: for those, rely on the version that `rollback-dumpsd` prints at the end and open the home by hand.

## Exit codes

| Code | Meaning in this runbook |
|------|-------------------------|
| 0 | The command worked |
| 1 | Usage or local setup problem |
| 3 | The host could not be reached over ssh |
| 4 | A remote step or a `verify` check failed |
| 6 | `verify` only: nothing failed, but an HTTP check was inconclusive because the origin is protected and no credential is configured. Record `partial`, not `passed` |
| 5 | `install-dumpsd` or `rollback-dumpsd` swapped the binary, but its final `version` failed. Inspect `bin/dumpsd` and the service; after `install-dumpsd`, `dumps rollback-dumpsd` goes back |

The full table is in [architecture.md](architecture.md#cli-exit-codes).
