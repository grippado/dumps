# Adapter: dumps for an organization

Extra rules when [`dumps-cli.md`](dumps-cli.md) delivers internal company material, on top of
[`../recipes/enterprise.md`](../recipes/enterprise.md). They apply to an organization's own
`dumps.<org-domain>` service.

## Resolve the internal destination

The CLI publishes through SSH and rsync using its active `DUMPS_HOST`; `DUMPS_URL` is the link it
prints for readers. This is not an HTTP upload API. The CLI must be installed and the agent must run
in an environment that can reach the approved server.

1. Run `dumps config` and check that `host` and `url` point to the organization's provisioned service.
   If IT provided a dedicated config file, use it explicitly for both commands:
   `DUMPS_CONFIG=/path/to/org/dumps.conf dumps config` and
   `DUMPS_CONFIG=/path/to/org/dumps.conf dumps publish ...`.
2. Confirm that the configured `DUMPS_URL` is the exact organization-owned artifact origin and that
   the organization's SSO or VPN policy protects that entire origin.
3. If the company profile is missing, the domain is ambiguous, or access protection is unknown, do not
   publish to a dumps host. Keep the HTML in the approved local workspace and ask for the approved
   internal destination or its managed CLI profile.

When the skill asks where to publish, offer a registered destination only if
`dumps config --to <name>` passes these checks. Leave out the dumps connector (`publish_page`).

Keep `DUMPS_GA_ID` empty unless the organization approved its data flow.

## Respect the access boundary

Published files are static and public by default. `--hidden` keeps a dump off the home page; it does
not add authentication. Sensitive company artifacts require SSO or VPN enforcement in front of the
whole `DUMPS_URL` origin, including its home and every dump.

Dumps share one browser origin. JavaScript in one dump can read other dumps on that host, so SSO or
VPN does not isolate teams from each other. Use separate dumps instances and artifact origins for
groups that should not share this trust boundary.

The admin host is a separate origin. `DUMPS_AUTH=access` and `DUMPS_AUTH=tailscale` protect the admin
API when configured as documented; they do not protect the artifact host. Other identity providers
are not natively verified by `dumpsd`. Do not combine an unsupported admin proxy with
`DUMPS_AUTH=none`. If the organization cannot use a supported admin mode, manage the service over SSH
and keep the admin origin unexposed. See the project's
[auth guide](https://github.com/grippado/dumps/blob/main/docs/auth.md),
[Cloudflare guide](https://github.com/grippado/dumps/blob/main/docs/exposure/cloudflare.md) and
[alternatives](https://github.com/grippado/dumps/blob/main/docs/exposure/alternatives.md).

## Publish and report

After the destination and audience are confirmed, and after the user answered where to publish,
publish for review. Add `--to <name>` when a registered destination was chosen:

```bash
dumps publish <page> --title "<title>" --hidden --source agent [--to <name>]
```

Check that the returned URL uses the approved organization origin. Say that the link requires the
company's network or login, and that hidden means absent from the home page only. Do not unarchive an
internal dump unless the organization's home has the same access boundary.
