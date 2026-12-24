# Adapter: dumps connector

Detect: the harness exposes a tool named `publish_page`; the first paragraph below says how to
recognize a dumps one. This adapter is never selected by `DUMP_THIS_PUBLISHER`, only when the user picks or names it.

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
  [`images.md`](../recipes/images.md): you write the whole argument yourself, so the practical size
  is far below 2 MiB. If it does not fit, compress the images or reduce the page, or use the CLI
  when the machine has it. Never swap a photo the user provided for a drawing.
- Pages run under the same limits as [HTTPS and guest destinations](dumps-cli.md#https-and-guest-destinations):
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
