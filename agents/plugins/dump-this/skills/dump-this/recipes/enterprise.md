# Enterprise delivery mode

Enterprise is a delivery and audience overlay, not a page type or style level. Use it alongside the
specialist recipe and style dial when an organization wants `dump-this` to create artifacts for an
internal audience.

Publisher choice follows the active account profile. A work profile may use native Claude Artifacts
or ChatGPT Sites when that publisher is available and its workspace boundary matches the intended
audience. A self-hosted publisher is allowed only through an adapter that can confirm the
organization-owned origin and its access protection. See [`publishing.md`](publishing.md) for the
route rules.

## Keep the organization boundary

- Use only company material the requester is authorized to use and the intended audience is allowed
  to read. Include only the internal or customer details needed for the page and follow the
  organization's privacy policy. Keep secrets, passwords, tokens, private keys and session cookies
  out of the HTML, links, filenames, metadata and source code.
- Do not send internal material to a personal host, a consumer account, a public Site, or an
  unapproved third-party artifact service as a fallback.
- Do not ask the user to paste credentials into chat. Authentication and network access must already
  be provisioned for the agent's machine or harness.
- Keep third-party requests out of internal pages by default: use system or locally hosted fonts,
  inline assets, and no analytics unless the organization approves them.

## Resolve the destination before publishing

Never infer the target from the company name, the repository or a previous personal setup.

- **Native route.** Use only the active, authenticated work account and verify its audience controls
  before delivery. Claude for Work (Team and Enterprise) keeps shared Artifacts within the
  organization. ChatGPT Sites can be shared with a workspace audience; a new Site is private by
  default, and Enterprise public publishing requires workspace permission. Do not make a Site public
  unless the user explicitly asks and the workspace permits it. If the harness cannot confirm the
  account or audience, keep the HTML local and ask.
- **Self-hosted route.** Offer a registered destination only when its adapter confirms that the origin
  is organization-owned and that the organization's SSO or VPN policy protects the whole origin. If
  the profile is missing, the domain is ambiguous or the access protection is unknown, do not
  publish: keep the HTML in the approved workspace and ask for the approved destination.
- **Anything else.** Leave every other destination out of the list, including any connector that
  publishes pages open to anyone with the link: the skill cannot confirm who can open them.

## Respect the access boundary

A hidden or unlisted page is not access control. Anyone who can reach the host and knows the link can
read it. Sensitive company artifacts need SSO or VPN enforcement in front of the whole origin.
Verify the organization applied that policy before publishing, and say in the report that the link
requires the company's network or login only when that is true.

Pages that share a browser origin can read each other. Publish only trusted HTML and restrict who can
publish. Groups that should not share a trust boundary need separate origins.

## Publish and report

After the user answered where to publish (or already named an allowed destination, as described in
[`publishing.md`](publishing.md)), publish for review and check that the returned URL uses the
approved organization origin. Do not widen the audience of an internal page unless the destination
has the same access boundary.

In browser-only harnesses, use an organization-native publisher only when its account and sharing
boundary are verified. If neither a verified native publisher nor an approved self-hosted adapter is
available, keep the HTML in the approved workspace and ask for an allowed destination. Never fall
back to a personal host or an unapproved hosted artifact.
