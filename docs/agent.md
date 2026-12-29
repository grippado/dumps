# dump-this: a dump made by a specialist, in your favorite harness

`dump-this` is a skill that turns a request, a file or the current conversation into one polished,
self-contained HTML page. Before writing, it picks the specialist the job needs and follows that
specialist's recipe:

| Type | Specialist | What you get |
|---|---|---|
| report | senior analyst | TL;DR first, findings with evidence and confidence, recommendations |
| story | magazine editor | hero with key numbers, cast, real timeline, turning points |
| slides | presentation coach | one idea per slide, keyboard and swipe, notes, prints to PDF |
| dashboard | data visualization specialist | KPI tiles, the right chart per question in inline SVG, raw data |
| doc | technical writer | table of contents, steps with copy buttons, reference tables |
| comparison | decision advisor | verdict first, weighted criteria, option cards |
| changelog | release manager | grouped changes, breaking changes with migration |
| landing | product marketer | benefit headline, proof, features, call to action |

Every page also follows a shared base: light and dark themes, readable on a phone, accessible,
answer first, and real data only (it never invents numbers, dates or quotes).

**The skill asks where to publish.** Before delivering, it offers your registered dumps
destinations ([`dumps dest add`](configuration.md#destinations)), the
[dumps connector](#publishing-with-the-dumps-connector) when the harness has one, a Claude Artifact when running in
Claude, ChatGPT Sites when running in ChatGPT or Codex, and the HTML file alone (with no registered
destination, it offers the verified default dumps config). It does not ask
when your request already names the destination, when you already chose one for the same page, when
the profile is `file` or when the run is not interactive. With the `native` profile it offers no dumps destination.

**The profile sets the recommendation and the non-interactive route.** Set `DUMP_THIS_PUBLISHER` to `dumps`, `native`,
`file` or `auto`:

| Value | Delivery |
|---|---|
| `dumps` | Verify `dumps config`, publish through that configured server and return its URL. |
| `native` | Use the publisher exposed by the signed-in harness: Claude Artifacts, ChatGPT Sites, or another connected publisher, except the dumps connector. Never fall back to the dumps CLI. |
| `file` | Keep the HTML in the approved local workspace. |
| `auto` | Prefer the current harness's native publisher, then a verified dumps CLI, then an HTML file. |

A personal machine profile with CLI access can select its configured dumps server. A hosted work
profile can select the native publisher in the active Claude or ChatGPT account/workspace when
that harness exposes it. The skill never changes accounts or silently crosses from a native route
to a personal host. If the active harness cannot publish,
it leaves the HTML ready and reports that it was not published.

The plugin package lives in [`agents/plugins/dump-this`](../agents/plugins/dump-this), with the
skill in `skills/dump-this/` and its recipes alongside it. The old `agents/skills/dump-this` path
remains as a compatibility link for the dumps CLI.

For the account and sharing limits of native publishers, see
[`recipes/publishing.md`](../agents/plugins/dump-this/skills/dump-this/recipes/publishing.md).

## The style dial: from conservative to master innovation

dump-this is opinionated. It refuses the default artifact look (a centered gradient hero, three
identical cards, emoji icons, shadows on everything) and decides how far to push from your own
words:

| Level | Say it like | What changes |
|---|---|---|
| 1 classic | "conservative", "for the board", "sóbrio" | strict grid, near-black on white, one restrained accent, no motion |
| 2 refined | "clean", "minimal", "elegante" | modern grotesk, hairlines instead of shadows, one perfect detail |
| 3 bold (default) | nothing, or "ousado" | display type, oversized headlines, asymmetric editorial layout, a signature element made from the content |
| 4 avant-garde | "go wild", "experimental", "master innovation", "inovação máxima" | a strong concept first (newspaper front page, instrument panel, Swiss poster), generative SVG from the data, scroll-driven storytelling |

You can also name an art direction in prose ("like a Swiss poster", "Japanese magazine",
"terminal aesthetic"). Content and accessibility never move with the dial: contrast, keyboard,
reduced motion and phone layouts hold at every level. Every page ends with a one-line colophon
that names the level and the concept.

```text
Make a conservative report for the board about Q3 costs.
Make slides for the meetup and give them a Swiss poster look.
Make a dashboard of the release; go wild.
```

See one example per type and level at
[grippado.github.io/dumps/examples](https://grippado.github.io/dumps/examples/).

## Style packs

A Style Pack v1 adds reusable design tokens, voice, examples and presentation rules to the built-in
style dial. Each pack keeps all four dial levels and declares the content formats it supports. The
[Field Notes preview](https://grippado.github.io/dump-this/style-packs/) applies one landing-page pack at
all four levels. See the [pack format and validator](style-packs.md) to create a contribution.

## dump-this has its own repository

The `dump-this` skill is now maintained as a standalone project at
[grippado/dump-this](https://github.com/grippado/dump-this), with its own site at
<https://grippado.github.io/dump-this/>. It works without a dumps server, an account or telemetry. Install it
from there:

```bash
claude plugin marketplace add grippado/dump-this
claude plugin install dump-this@dump-this
```

```bash
codex plugin marketplace add grippado/dump-this
codex plugin add dump-this@dump-this
```

What stays the same:

- `dump-this@dumps` keeps working. It is pinned to a tag of the standalone repository, so existing installs update as before.
- `dumps install-agent` keeps working and fetches the pinned skill when `agents/` is not present.
- The dumps CLI and the connector stay optional publishers. The skill still asks before it publishes anywhere, and the enterprise rules do not change.
- Authorship and the MIT license are unchanged, and the ZIP, `.txt` and schema URLs keep being served.

These paths stay for at least 2 releases and 60 days, whichever is longer, and removal needs its own approval. Do not keep `dump-this@dump-this` and `dump-this@dumps` enabled at the same time.

## Claude Code

**Recommended install, through the plugin.** The marketplace fetches the skill from the repository
and keeps the installation connected to its catalog:

```bash
claude plugin marketplace add grippado/dumps
claude plugin install dump-this@dumps
```

In a new session, invoke `/dump-this:dump-this a report of what changed in this PR` or ask for the
artifact in plain words. Update with `claude plugin update dump-this@dumps`; the Cangaço profile
enables automatic marketplace updates.

**With the dumps CLI (to also publish to your own domain).** Clone the repo once and put only the
CLI on your PATH; the plugin already provides the skill:

```bash
git clone https://github.com/grippado/dumps
```

```bash
cd dumps
```

```bash
ln -s "$PWD/cli/dumps" ~/.local/bin/dumps
```

`dumps install-agent` links the skill and the `/dump-this` command for Claude Code and Codex. If this checkout has no `agents/` folder, it downloads the pinned `dump-this` tag from `grippado/dump-this`, verifies the commit and keeps it under `~/.cache/dumps/dump-this/`. The skill now lives in that repository; `dump-this@dumps` keeps working.

## Codex

Install from the marketplace so Codex can refresh the skill from the repository:

```bash
codex plugin marketplace add grippado/dumps
codex plugin add dump-this@dumps
```

Then ask for the artifact in plain words ("dump this as a dashboard"). To update, run
`codex plugin marketplace upgrade dumps`.

To publish a skill update, edit the package at `agents/plugins/dump-this/skills/dump-this/`, bump
`version` in `agents/plugins/dump-this/plugin.json` and in the `SKILL.md` frontmatter, and publish the repository change. CI fails when they differ. The
dump-this page itself now lives in the standalone repository, and `site/skill/index.html` only
redirects there. Claude Code
tracks the Git source because its plugin manifest omits a fixed version. The ZIP is regenerated by
the Pages workflow only for claude.ai.

**With the dumps CLI:** from the cloned repo folder (see Claude Code above), put `cli/dumps` on your
PATH with `ln -s "$PWD/cli/dumps" ~/.local/bin/dumps`.

## claude.ai (Skills)

Start at the [install section of the dump-this page](https://grippado.github.io/dump-this/#install): it leads to the listing in the Anthropic
plugin directory. That directory build does not publish to a dumps server. The manual alternative
below is the build from this repository, for those who publish from claude.ai through the
[dumps connector](../agents/plugins/dump-this/skills/dump-this/publishers/dumps-connector.md). Keep only one of the two.

1. Download [dump-this.zip](https://grippado.github.io/dumps/dump-this.zip) (built from this
   repo on every release of the landing page). The version is in the `SKILL.md` frontmatter. To
   update, upload the new zip again: claude.ai does not refresh it by itself.
2. Upload the zip in claude.ai, following [Anthropic's help on skills](https://support.claude.com/en/articles/12512180-use-skills-in-claude): the menu has moved
   between versions of the interface. Skills and code execution must be enabled for your account or
   organization.
3. In a chat, ask "dump this as a dashboard" or attach a file and ask for a report.

Claude builds the page as an HTML Artifact in the signed-in account. Sharing follows that
account's controls; Claude for Work Artifacts stay within the organization. The output follows
the same specialist recipes as in Claude Code.

## ChatGPT (custom GPT or Project)

ChatGPT does not load skill folders, so use the compact instructions instead:

1. Copy [dump-this-chatgpt.txt](https://grippado.github.io/dumps/dump-this-chatgpt.txt)
   (source: [`agents/chatgpt/instructions.md`](../agents/chatgpt/instructions.md)).
2. Paste it as the instructions of a custom GPT, or of a Project, so every chat in it uses them.
3. Ask for a dump. Use ChatGPT Sites in the active workspace when available and selected; otherwise
   ChatGPT delivers the HTML in canvas, where you can preview it.

The compact version carries the same specialists and rules, condensed to fit the instruction
limits.

## Publishing with dumps

When you choose a dumps destination (or, without a question, the profile selects
`DUMP_THIS_PUBLISHER=dumps`) and the `dumps` command verifies the
intended server, the skill publishes for you:

```bash
dumps publish <page> --title "<title>" --hidden --source agent
```

- The link works right away, but the dump stays off the public home page.
- In the admin listing the dump shows a "do agente" badge and a highlighted **Publicar** button:
  review the page, click it, and it goes to the home. From the terminal:
  `dumps unarchive <id>`.
- Ask for "on the home" or "public" to skip the review step.
- Republishing with the same `--id` updates the page in place.

## Publishing with the dumps connector

With no CLI, for example on a phone, the skill can publish through the
[MCP connector of a dumps server](auth.md#publishing-over-mcp). Add the connector to your assistant
with the URL the server owner gave you and sign in. The skill then offers it as a destination.

- The skill uses the connector only when you choose or name it. For internal material it delivers the
  HTML file instead, unless you confirm the content can be public.
- Anyone with the link can open the page. A new page stays off the home until the server owner lists it.
- One page is one HTML file of up to 2 MiB.
- When the assistant can produce the image, the skill sends a cover for the home and the link preview. Otherwise the server draws a generic cover, and the server owner can replace it with `dumps thumb <id>`.
- Ask to update the page and the skill sends the new version with the same id. The previous content is
  lost.
- The server owner lists, renames and deletes pages.

The connector works without the skill too. The skill adds the specialist recipes and these rules.

## Enterprise and internal publishing

For an organization's internal `dumps.<org-domain>` service, use the enterprise delivery overlay in
[`recipes/enterprise.md`](../agents/plugins/dump-this/skills/dump-this/recipes/enterprise.md) and the
[enterprise setup guide](enterprise.md). It uses an organization-managed CLI profile and server;
`--hidden` is not access control. The guide covers corporate SSO or VPN protection for the full
artifact host, admin authentication and distributing the skill. Browser-only harnesses need an
approved connector before they can publish to a private service; the skill does not use the dumps
connector for that.

## Tips for better dumps

- Name the type when you know it: "dump this as a comparison".
- Give it the data: attach the CSV, paste the notes, point to the file.
- Ask for a stable link: "use the id launch-deck".
- Iterate: "make the KPI row compare with last month" and republish with the same id.
