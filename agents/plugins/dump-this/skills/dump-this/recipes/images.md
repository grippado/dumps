# Images the user provided

Read this when the user attached or pointed to photos, screenshots or other images for the page.
Those images are content: keep them. Never replace one with a drawing, an SVG or a stock image,
and never drop one without saying so.

## First: do you have the bytes?

Seeing an image in the chat is not having the file. You have the bytes only when a tool in this
environment can read it: a path on disk, or an upload that code execution can open. Check with the
tool, one image at a time.

- **You have them:** embed them as below.
- **You do not:** say exactly that, naming which images: "I can see them, but this environment does
  not give me the image files, so I cannot put them in the page." Offer what works: attach them
  again as files where code can read them, run the request in a harness with file access, or send
  an HTML file that already contains them. Publishing without them needs the user's agreement, and
  the page says where an image is missing.

Do not say that the publisher or the connector forbids images: `publish_page` accepts `data:`
URIs inside the HTML. Never write, complete or repair base64 from memory, never invent an image
URL, and do not download a private or signed-in address to get the picture.

## Prepare each image

Use a tool, never by hand. Apply the camera orientation, resize, compress to WebP or JPEG, and
remove metadata, which can carry the location where a photo was taken. With Pillow:

```bash
python3 -c 'import sys; from PIL import Image, ImageOps; im = ImageOps.exif_transpose(Image.open(sys.argv[1])).convert("RGB"); im.thumbnail((int(sys.argv[3]), int(sys.argv[3]))); im.save(sys.argv[2], "WEBP", quality=int(sys.argv[4]))' photo.jpg photo.webp 1600 80
```

Without Pillow, `magick photo.jpg -auto-orient -resize "1600x1600>" -strip -quality 80 photo.webp`
does the same. `cwebp -q 80 -resize 1600 0` also removes metadata, but it ignores the camera
orientation, so check the result. If you cannot remove the metadata, say so before publishing.

Write each image in a `<figure>` with `width`, `height`, an `alt` that describes what is visible
and a `<figcaption>`. Take names, places and dates only from what the user said. Style with
`max-width: 100%; height: auto`.

## Embed by script, then measure

Keep a placeholder such as `src="PHOTO_1"` in the HTML and let a script swap in the data URI, so
the base64 never passes through your text. Then measure the whole file in UTF-8 bytes:

```bash
python3 -c 'import base64, pathlib, sys; p = pathlib.Path("index.html"); h = p.read_text(encoding="utf-8"); [h := h.replace(f"\"PHOTO_{i}\"", "\"data:image/webp;base64," + base64.b64encode(pathlib.Path(f).read_bytes()).decode() + "\"") for i, f in enumerate(sys.argv[1:], 1)]; p.write_text(h, encoding="utf-8"); print(len(h.encode("utf-8")), "bytes")' one.webp two.webp three.webp
wc -c index.html
```

Base64 adds about one third to each image. Check that no placeholder is left.

## Budget by route

| Route | How the page travels | Budget |
|---|---|---|
| File only, or `dumps publish` of your own destination | The tool reads the file | Long side up to 1600 px, about 300 KB each. A folder with relative files also works here. |
| `dumps publish` to a guest or HTTPS destination | The tool reads the file | One `index.html` up to 16 MiB with the images embedded. |
| Dumps connector (`publish_page`) | **You write the whole HTML as the tool argument** | Server limit 2 MiB. Practical limit much lower, see below. |

Over the connector, a file on disk does not reach the server by itself: unless this harness can
pass a file's content to a tool argument, you have to copy every base64 character into the call.
That costs output tokens, a long call can be cut off and one wrong character breaks the image.

- Start with at most 40,000 characters of base64 for the whole page, all images together. For
  three photos that is about 9 KB each: start at a long side of 600 px and quality 40, measure,
  and lower one of the two if it is still over. This is a cautious starting point, not a measured
  limit of any client.
- Copy only base64 that a tool printed from the user's file, complete. Truncated output means you
  do not have it.
- If the images need more quality or do not fit, say so and offer the CLI or the HTML file.
- There is no upload in parts: each call sends the whole page, and a call with the same `id`
  replaces it.
- After publishing, ask the user to open the link and check every image.
