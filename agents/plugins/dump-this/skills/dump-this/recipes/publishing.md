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
2. **Claude Artifact**, only when this harness is Claude and exposes an artifact tool.
3. **ChatGPT Sites**, only when this harness is ChatGPT or Codex and exposes the Sites tool.
4. **HTML file only**, without publishing.

Apply these limits before showing the options:

- `DUMP_THIS_PUBLISHER=native` means no dumps destination is offered. Offer the native publisher
  and the file. A dumps destination is used under this profile only if the user names it.
- In enterprise mode, offer only destinations that pass [`enterprise.md`](enterprise.md).
- Never invent a destination, and never offer a publisher this harness does not expose. The only
  native options are a Claude Artifact in Claude and ChatGPT Sites in ChatGPT or Codex. Any other
  connector or deploy tool is used only when the user names it.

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
  computer. A remote claude.ai session cannot use it: deliver the HTML file instead.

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
| `native` | Use the publisher native to the active, signed-in harness: Claude Artifacts in claude.ai, ChatGPT Sites when the Sites integration is available, or another publisher exposed by that harness. Never fall back to the dumps CLI. |
| `file` | Deliver the HTML in the approved local workspace; do not publish it. |
| unset or `auto` | Use a native publisher exposed in the current harness. Otherwise use a verified dumps CLI configuration. If neither is available, deliver the HTML file. |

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
- **Other publishers:** Use only a native tool or connector available in the current harness and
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
