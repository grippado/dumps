# Choose a publisher

`dump-this` creates portable HTML. It can deliver that HTML to a publisher the current harness
actually exposes; it does not assume every harness can log in to every service. Each publisher is an
adapter in [`../publishers/`](../publishers/). Read an adapter only when you offer or use it.

## Adapters

| Adapter | Offer it only when |
|---|---|
| [`file.md`](../publishers/file.md) | Always. It is the fallback. |
| [`claude-artifact.md`](../publishers/claude-artifact.md) | The harness is Claude and exposes an artifact tool. |
| [`chatgpt-sites.md`](../publishers/chatgpt-sites.md) | The harness is ChatGPT or Codex and exposes the Sites tool. |
| [`dumps-cli.md`](../publishers/dumps-cli.md) | A `dumps` command exists on this machine (optional self-hosted server). |
| [`dumps-connector.md`](../publishers/dumps-connector.md) | The harness exposes a dumps `publish_page` tool. Only when the user picks or names it. |

A self-hosted adapter that ships its own enterprise rules lists them in its own folder entry, such as
[`dumps-enterprise.md`](../publishers/dumps-enterprise.md).

Never invent a destination, and never offer a publisher this harness does not expose. A connector or
deploy tool that is not listed above is used only when the user names it, and only after you check
that it is authorized for the active account.

## Ask where to publish

After the page is built and before anything leaves the machine, ask the user where it should go.
Skip the question only when:

- the request names exactly one available and allowed destination: "publish as a Claude Artifact",
  "publish on Sites", "just the file", or the registered name of an adapter destination. A name that
  is unknown, only similar, or that matches several options does not count: ask. "Make an artifact"
  only asks for the page;
- the profile sets `DUMP_THIS_PUBLISHER=file`;
- the user already chose a destination for this same page in this conversation;
- the run cannot ask (headless, scheduled or any non-interactive run). Then follow
  [Select the route](#select-the-route) without asking.

Offer only what works here and now, one option per available destination, and always the HTML file
last. In enterprise mode, offer only destinations that pass [`enterprise.md`](enterprise.md).

Use the harness's own question control when it has one. If it cannot show every option, or there is
none, print a numbered list in the chat and wait for the answer. List first, and say so, the option
that matches the profile (see below). If nothing matches, keep the order of the table and recommend
nothing. Do not publish until the user answers; silence or an unclear answer is not a choice.

## Select the route

When there is no question to ask, or to decide which option to list first, resolve the route like
this.

Use an explicitly requested publisher when it is available and allowed by the content's access
policy. If the request names a publisher or destination that is unknown, unavailable or not allowed
and there is no question to ask, do not publish: keep the HTML and say so. Read
`DUMP_THIS_PUBLISHER` from the active harness profile only when the request names none:

| Value | Route |
|---|---|
| `native` | The publisher native to the active, signed-in harness: Claude Artifacts in Claude, ChatGPT Sites when available, or another publisher that harness exposes. No self-hosted adapter and no connector, ever. |
| `file` | Deliver the HTML in the approved local workspace; do not publish it. |
| `dumps` | The `dumps-cli` adapter, after verifying its configured destination is the intended one. |
| an adapter name | That adapter, after its own checks. Not the connector. |
| unset or `auto` | A native publisher exposed in the current harness. Otherwise a verified self-hosted adapter. If neither is available, the HTML file. |

The dumps connector is never part of this resolution, under any value: it needs the user to pick or
name it.

The account profile may choose a default route. The public skill does not infer an account from a
username, host name or subscription label. It uses only the active profile and authenticated session.
Do not switch accounts or request credentials.

If the selected publisher is missing or does not expose a publish operation, keep the result as HTML
or a native preview and say that it is not published yet. Never silently route to a different
publisher because it is available.

## Deliver and report

The destination the user chose wins. Follow its adapter. Then send one short message: what was made
(type, style level and title), which publisher and which account audience were used, and where it is
(URL, artifact or path). A preview is not a publication.
