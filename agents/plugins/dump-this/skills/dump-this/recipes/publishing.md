# Choose a publisher

`dump-this` creates portable HTML. It can deliver that HTML to a publisher the current harness
actually exposes; it does not assume every harness can log in to every service.

## Ask where to publish

After the page is built and before anything leaves the machine, ask the user where it should go.
Skip the question only when:

- the request names exactly one available and allowed destination: a registered name (`--to team`,
  "publish it to team"), "publish as a Claude Artifact", "publish on Sites" or "just the file". A
  name that is unknown, only similar, or that matches several options ("publish it to dumps" with
  two destinations) does not count: ask. "Make an artifact" only asks for the page;
- the profile sets `DUMP_THIS_PUBLISHER=file`;
- the user already chose a destination for this same page in this conversation;
- the run cannot ask (headless, scheduled or any non-interactive run). Then follow
  [Select the route](#select-the-route) without asking.

Offer only what works here and now:

1. **Registered dumps destinations.** Run `dumps dest list`: one line per destination with name,
   URL and SSH host. Offer one option per line, labeled with the name and showing the URL. If the
   list is empty and the default `dumps config` points to a verified destination, offer that one,
   labeled with its URL. With no CLI, offer no dumps destination. With a CLI that does not know
   `dest`, the default is the only dumps option.
2. **Dumps connector**, only when the harness exposes a dumps `publish_page` tool. See
   [Dumps connector](#dumps-connector) for how to recognize and label it.
3. **Claude Artifact**, only when this harness is Claude and exposes an artifact tool.
4. **ChatGPT Sites**, only when this harness is ChatGPT or Codex and exposes the Sites tool.
5. **HTML file only**, without publishing.

Apply these limits before showing the options:

- `DUMP_THIS_PUBLISHER=native` means no dumps destination is offered, the dumps connector
  included. Offer the native publisher and the file. A dumps destination is used under this
  profile only if the user names it.
- In enterprise mode, offer only destinations that pass [`enterprise.md`](enterprise.md).
- Never invent a destination, and never offer a publisher this harness does not expose. The only
  native options are a Claude Artifact in Claude and ChatGPT Sites in ChatGPT or Codex. Any
  connector or deploy tool other than the dumps connector is used only when the user names it.

Use the harness's own question control when it has one. If it cannot show every option, or there
is none, print a numbered list in the chat and wait for the answer. List first, and say so, the option that matches the
profile: for `native`, the native publisher; for `dumps`, the destination whose URL equals the one
in `dumps config`. If nothing matches, keep the order above and recommend nothing. Do not publish until the user answers; silence or an unclear answer is
not a choice.

When the user picks a registered destination, pass `--to <name>` to every `dumps` command for that
page, starting with `dumps config --to <name>` to confirm the URL. `--to` ignores `DUMPS_HOST`,
`DUMPS_URL` and related environment variables, so another profile cannot redirect the publish. If
a command fails for that destination, report it. Never retry on another one.

### HTTPS and guest destinations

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
  computer. A remote claude.ai session cannot use it: use the [dumps connector](#dumps-connector)
  if the session has one, or deliver the HTML file.

### Dumps connector

A dumps server can offer a remote MCP connector, so the user can publish from a chat with no CLI,
including on a phone. The harness then exposes a tool named `publish_page` that takes `title`,
`html`, an optional `id` and, on newer servers, an optional `thumbnail_jpeg_base64`, and whose description says it publishes one HTML page and returns its
public link. The name alone proves nothing: another vendor can expose a tool called
`publish_page`. Offer it only when the connector's name, its server or the user identifies it as a
dumps server, and the arguments match. In doubt, leave it out and do not call it. Label the option
with the connector's name and say that anyone with the link can open the page.

- Call it only after the user picks it or names it. A run that cannot ask uses it only when the
  request names it and the content can be public. Otherwise follow the route without it.
- Never use it for internal or company material, even when the user names the connector: its pages
  open for anyone with the link. Do not call the tool. Deliver the HTML file, say why, and publish
  only if the user then answers that this content can be public.
- Send the complete page in `html`, never a shortened version, up to 2 MiB in one file. Images
  travel inside it as `data:` URIs. When the user provided images, follow
  [`images.md`](images.md): you write the whole argument yourself, so the practical size is far
  below 2 MiB. If it does not fit, compress the images or reduce the page, or use the CLI when the
  machine has it. Never swap a photo the user provided for a drawing.
- Pages run under the same limits as [HTTPS and guest destinations](#https-and-guest-destinations):
  JavaScript works, storage does not survive a reload, and the server sets the footer name.
- **Cover.** The home card and the link preview show a 16:10 JPEG. Send one when this harness has a
  tool that writes a real image file: a screenshot of the rendered page at 1280x800 reduced to
  640x400, or a cover drawn for the theme of the page. Keep it under 40 KB. Encode the file with a
  tool and pass its exact output in `thumbnail_jpeg_base64`, only when the tool lists that
  argument. Never write or complete base64 yourself, never pass a URL, and never reuse an image of
  another page. When you cannot make or pass the file, publish without a cover and say so: the
  server owner can add it later.
- If the tool does not list `thumbnail_jpeg_base64` and the user confirms that the server is dumps
  1.5.0 or newer, the same image can go in the `<head>` as
  `<meta name="dumps-thumbnail" content="data:image/jpeg;base64,...">`. An older server ignores it.
- An update without a cover keeps the one the page has, so send a new one when the top of the page
  changed. An error that starts with `thumbnail:` means nothing was published: fix the image, or
  ask before publishing without it.
- Leave `id` out for a new page, unless the user asked for a specific one. Keep the `id` the tool
  returns. To update that page, send the whole new version with the same `id`: it replaces the
  page, and the previous content is lost. Never guess an `id`.
- If the tool returns an error, show it. After an error on a call with `id`, do not try another `id`
  or drop it without asking: the page may belong to someone else. If the call ends without a clear answer, the page may be
  live: say so and ask before calling again, because a call without `id` creates another page.
- Report the URL the tool returned. A new page stays off the home, and an update leaves it
  listed or unlisted as it was. The server owner lists, renames
  or deletes pages, so do not suggest `dumps` commands.
- If the connector asks for a login, the user completes it in the harness. Never ask for a code or
  token in the chat.

### Register destinations

Whoever installs dumps chooses the options. Each destination is a name for a CLI config:

```bash
dumps dest add team --config /path/to/team.conf
dumps dest add home --url https://dumps.example.com --host local --root /path/to/dumps
dumps dest list
dumps dest rm home
```

Registering is the user's setup step. Do not add, change or remove destinations on your own.

## Select the route

When there is no question to ask, or to decide which option to list first, resolve the route
like this.

Use an explicitly requested publisher when it is available and allowed by the content's access
policy. If the request names a publisher or destination that is unknown, unavailable or not allowed
and there is no question to ask, do not publish: keep the HTML and say so. Read
`DUMP_THIS_PUBLISHER` from the active harness profile only when the request names none:

| Value | Route |
|---|---|
| `dumps` | Use the configured `dumps` CLI after checking `dumps config` and confirming the returned `DUMPS_URL` is the intended destination. |
| `native` | Use the publisher native to the active, signed-in harness: Claude Artifacts in claude.ai, ChatGPT Sites when the Sites integration is available, or another publisher exposed by that harness. The dumps connector does not count as native. Never fall back to the dumps CLI. |
| `file` | Deliver the HTML in the approved local workspace; do not publish it. |
| unset or `auto` | Use a native publisher exposed in the current harness. Otherwise use a verified dumps CLI configuration. If neither is available, deliver the HTML file. |

The [dumps connector](#dumps-connector) is never part of this resolution, under any value: it needs
the user to pick or name it.

The account profile may choose a default route. For example, a personal profile can set
`DUMP_THIS_PUBLISHER=dumps`, while a work profile can set `DUMP_THIS_PUBLISHER=native`. The public
skill does not infer an account from a username, host name, or subscription label. It uses only
the active profile and authenticated session. Do not switch accounts or request credentials.

If the selected publisher is missing or does not expose a publish operation, keep the result as
HTML or a native preview and say that it is not published yet. Never silently route to a different
publisher because it is available.

## Register artifacts in Violeet

After a successful `dumps publish`, use the URL returned by the CLI. When `violeet-link` is
available in the current run, register it with `violeet-link artifact "<title>" "<published URL>"`
so the artifact appears in that Violeet session's links. If the helper is unavailable or rejects
the link, report the successful publication separately and do not claim that Violeet registered it.

## Native publisher behavior

- **Claude Artifacts:** In claude.ai, create the page as a native Artifact. Use the active Claude
  account. If sharing is controlled by a UI action the harness does not expose, leave the artifact
  ready for review and direct the user to Claude's Share or Publish controls. Claude for Work
  (Team and Enterprise) artifacts are shared inside the organization and are not public.
- **ChatGPT Sites:** When the active ChatGPT harness exposes Sites, create and deploy the page in
  the current account or workspace. A new Site is private by default. Keep its audience private
  unless the user requested a wider audience and the active account permits it. In Enterprise,
  public publishing is off by default and requires workspace permission.
- **Other publishers:** The dumps connector has [its own rules](#dumps-connector) and is not a
  native publisher. Use only a native tool or connector available in the current harness and
  authorized for the current account. If no such integration is exposed, return the portable HTML.

Native publisher URLs belong to the account or workspace that is active when the tool runs. Report
the URL and audience the platform confirms; do not describe a preview as published.

For internal material, also follow [`enterprise.md`](enterprise.md). A publisher being native to
Claude or ChatGPT is not enough by itself: confirm the active organization account and ensure the
platform's audience matches the intended readers.

Platform references:

- [Claude Artifacts: publishing and sharing](https://support.claude.com/en/articles/9547008-discover-publish-customize-and-share-artifacts)
- [Creating and using ChatGPT Sites](https://help.openai.com/en/articles/20001339-creating-and-using-chatgpt-sites)
- [Managing ChatGPT Sites for a workspace](https://help.openai.com/en/articles/20001338-managing-chatgpt-sites-for-your-workspace)
