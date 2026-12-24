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
  the page says where an image is missing. If you cannot ask, keep the HTML file, do not publish,
  and name the missing images.

Do not say that the publisher or a connector forbids images: pages accept `data:` URIs inside
the HTML. Never write, complete or repair base64 from memory, never invent an image
URL, and do not download a private or signed-in address to get the picture.

## Prepare each image

Use a tool, never by hand. Apply the camera orientation, resize, compress to WebP and remove
metadata, which can carry the location where a photo was taken. With Pillow, one image per run
(source, output, long side, quality):

```bash
python3 -c 'import sys
from PIL import Image, ImageOps
src = Image.open(sys.argv[1])
if getattr(src, "is_animated", False):
    print("animated: only the first frame is kept")
im = ImageOps.exif_transpose(src)
icc = im.info.get("icc_profile")
if im.mode not in ("RGB", "RGBA"):
    im, icc = im.convert("RGBA"), None
im.thumbnail((int(sys.argv[3]), int(sys.argv[3])))
im.save(sys.argv[2], "WEBP", quality=int(sys.argv[4]), icc_profile=icc, exif=b"", xmp=b"")
print(*im.size)' photo.jpg one.webp 1600 80
```

The last line printed is the width and height for the `<img>`. Transparency is kept; tell the
user if an animation was flattened. Pillow does not open HEIC, the usual iPhone format, without an
extra plugin: convert it first (`sips -s format jpeg` on macOS) or say that you cannot read it.
Another tool is fine if it does all of the above. If you cannot remove the metadata, say so
before publishing.

Write each image in a `<figure>` with `width`, `height`, an `alt` that describes what is visible
and a `<figcaption>`, escaping both texts for HTML. Take names, places and dates only from what
the user said. Style with `max-width: 100%; height: auto`.

## Embed by script, then measure

Write the page as `page.html`, with `src="PHOTO_1"`, `src="PHOTO_2"` and so on. The script reads
it and writes `index.html`, so the base64 never passes through your text and you can run it again
after compressing more:

```bash
python3 -c 'import base64, pathlib, sys
h = pathlib.Path("page.html").read_text(encoding="utf-8")
total = 0
for i, f in enumerate(sys.argv[1:], 1):
    key = f"\"PHOTO_{i}\""
    assert key in h, "missing in page.html: " + key
    data = base64.b64encode(pathlib.Path(f).read_bytes()).decode()
    total += len(data)
    h = h.replace(key, "\"data:image/webp;base64," + data + "\"")
assert "\"PHOTO_" not in h, "placeholder without an image"
pathlib.Path("index.html").write_text(h, encoding="utf-8")
print(total, "base64 characters,", len(h.encode("utf-8")), "bytes of HTML")' one.webp two.webp three.webp
```

Base64 adds about one third to each image.

## Budget by route

| Route | How the page travels | Budget |
|---|---|---|
| File only, or a self-hosted publisher your own tool reaches by CLI | The tool reads the file | Long side up to 1600 px, about 300 KB each. |
| A self-hosted publisher with a larger upload limit | The tool reads the file | Check its limit in its adapter; embed within it. |
| Claude Artifact, ChatGPT Sites or canvas | Depends on the harness | Like a file if the tool takes a path. If you write the content yourself, like a connector below. |
| A connector that takes the HTML as an argument | **You write the whole HTML as the tool argument** | The server limit is not the practical limit, see below. |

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
