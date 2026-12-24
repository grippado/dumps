# Adapter: dumps CLI

Optional publisher for people who run their own [dumps](https://github.com/grippado/dumps) server.
Nothing in `dump-this` requires it. Offer it only when the `dumps` command exists on this machine.

Detect: `command -v dumps` succeeds. List the registered destinations with `dumps dest list`
(one line per destination: name, URL and SSH host). With no registered destination, the verified
default of `dumps config` is the only option. A CLI that does not know `dest` has only the default.

## Offer it

One option per `dumps dest list` line, labeled with the name and showing the URL. If the list is
empty and `dumps config` points to a verified destination, offer that one, labeled with its URL.

## Deliver

When the user picked a registered destination, pass `--to <name>` to every `dumps` command for that
page, starting with `dumps config --to <name>` to confirm the URL. `--to` ignores `DUMPS_HOST`,
`DUMPS_URL` and related environment variables, so another profile cannot redirect the publish. If a
command fails for that destination, report it. Never retry on another one.

When `dumps config` verifies the intended `DUMPS_URL`, save the page to a temporary folder and
publish it hidden, marked as made by an agent:

```bash
dumps publish <folder-or-file> --title "<title>" --hidden --source agent
```

The link works right away but the dump stays off the public home page; the owner reviews it and
clicks **Publicar** in the admin to put it on the home. Drop `--hidden` only when the user
explicitly asks for the home page. `--id <slug>` gives a readable, stable URL; republishing the same
id updates it.

## Report

Include the follow-ups: `dumps unarchive <id>` or the Publicar button to show it on the home,
`dumps edit <id> --title "..."` to rename, `dumps rm <id>` to delete. If a registered destination
was used, every one of these commands must carry `--to <name>`. For an https destination
(`transport https` in `dumps config`), leave them out and read the section below.

## HTTPS and guest destinations

`dumps config --to <name>` shows `transport https` for a destination without ssh. Publish to it
with the same `dumps publish ... --to <name>` command, with these differences:

- Only `publish`, `config` and `dest` work. Do not suggest `unarchive`, `edit`, `rm` or `list`
  with `--to <name>`: the server owner does those.
- With `https_login cloudflared` the CLI uses the person's own Cloudflare Access session. If it
  says there is no valid session, show the user the exact `cloudflared access login --quiet <url>`
  command it printed and publish again after they log in. Never print, read or store the token.
- That destination usually belongs to someone else and treats the user as a guest. Send one
  `index.html` up to 16 MiB, with images and other local files embedded. JavaScript, CDN
  libraries, forms and downloads work. `localStorage`, `sessionStorage` and cookies last only
  until the page reloads, and IndexedDB and service workers do not work, so keep state that must
  survive in the URL hash or in the page itself.
- The server sets the footer name. `--author` and `--no-footer` have no effect.
- This needs the dumps CLI on the machine where the agent runs, such as Claude Code on the user's
  computer. A remote claude.ai session cannot use it: use the [dumps connector](dumps-connector.md)
  if the session has one, or deliver the HTML file.

## Register destinations

Whoever installs dumps chooses the options. Each destination is a name for a CLI config:

```bash
dumps dest add team --config /path/to/team.conf
dumps dest add home --url https://dumps.example.com --host local --root /path/to/dumps
dumps dest list
dumps dest rm home
```

Registering is the user's setup step. Do not add, change or remove destinations on your own.
