package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type ogTag struct {
	key, val string
	at       span
}

func generatedRun(data []byte, pos int) []ogTag {
	var run []ogTag
	last := -1
	for {
		m := ogInjectedRe.FindSubmatchIndex(data[pos:])
		if m == nil {
			return run
		}
		key := string(data[pos+m[2] : pos+m[3]])
		idx, known := injectedOGOrder[key]
		if !known || idx <= last {
			return run
		}
		run = append(run, ogTag{key, string(data[pos+m[4] : pos+m[5]]), span{pos, pos + m[1]}})
		last = idx
		pos += m[1]
	}
}

func runAnchor(data, view []byte, guest bool) (int, bool) {
	if guest {
		i := bytes.Index(data, []byte("</script>"))
		if i < 0 {
			return 0, false
		}
		i += len("</script>")
		js := chromeJSRe.FindIndex(data[i:])
		if js == nil {
			return 0, false
		}
		return i + js[1], true
	}
	if at, ok := firstEnd(view, ogHeadRe); ok {
		return at, true
	}
	if at, ok := firstEnd(view, ogHTMLRe, doctypeRe); ok {
		return at, true
	}
	if bytes.HasPrefix(data, bomUTF8) {
		return 3, true
	}
	return 0, true
}

type shareImage struct {
	pageURL, imageURL, path, title string
	width, height                  int
}

func headMetas(data, view []byte) []metaTag {
	end := len(view)
	if loc := headEndRe.FindIndex(view); loc != nil {
		end = loc[0]
	}
	return metas(data, view, end)
}

func declaresOGImage(data []byte) bool {
	for _, d := range headMetas(data, mask(data)) {
		if d.key() == "og:image" {
			return true
		}
	}
	return false
}

func retagImage(data []byte, guest bool, im shareImage) []byte {
	view := mask(data)
	anchor, ok := runAnchor(data, view, guest)
	if !ok {
		return data
	}
	run := generatedRun(data, anchor)
	first := map[string]ogTag{}
	for _, t := range run {
		first[t.key] = t
	}
	mirrors := func(twitter, og string) bool {
		t, ok := first[twitter]
		o, has := first[og]
		return ok && has && t.val == o.val
	}
	site := first["og:site_name"].val
	dumpsRun := guest || site != "" && site == pyEsc(hostOf(im.pageURL)) ||
		strings.HasPrefix(first["og:url"].val, pyEsc(im.pageURL)) ||
		first["og:type"].val == "website" && first["og:locale"].val == "pt_BR" ||
		mirrors("twitter:title", "og:title") || mirrors("twitter:description", "og:description")

	ownImage := strings.Contains(first["og:image"].val, pyEsc(im.path))
	found := headMetas(data, view)
	images, cards := 0, 0
	var authorTitle string
	authorTwitterText := false
	for _, d := range found {
		switch d.key() {
		case "og:image":
			images++
		case "twitter:card":
			cards++
		case "twitter:title", "twitter:description":
			authorTwitterText = true
		case "og:title":
			if authorTitle == "" {
				authorTitle = cleanText(d["content"])
			}
		}
	}
	if !ownImage && images > 0 {
		return data
	}

	title := first["og:title"].val
	if title == "" && authorTitle != "" {
		title = pyEsc(authorTitle)
	}
	if title == "" {
		title = pyEsc(im.title)
	}
	meta := func(kind, key, val string) string {
		return `<meta ` + kind + `="` + key + `" content="` + val + `">`
	}
	group := meta("property", "og:image", pyEsc(im.imageURL))
	if im.width > 0 && im.height > 0 {
		group += meta("property", "og:image:width", strconv.Itoa(im.width)) + meta("property", "og:image:height", strconv.Itoa(im.height))
	}
	group += meta("property", "og:image:alt", title)
	large := meta("name", "twitter:card", "summary_large_image")

	var cuts []span
	insertAt := -1
	for _, t := range run {
		if strings.HasPrefix(t.key, "og:image") && ownImage {
			cuts = append(cuts, t.at)
			if insertAt < 0 {
				insertAt = t.at.from
			}
		}
	}
	card, hasCard := first["twitter:card"]
	_, runTitle := first["twitter:title"]
	_, runDesc := first["twitter:description"]
	rewriteCard := hasCard && dumpsRun && (guest || mirrors("twitter:title", "og:title") || mirrors("twitter:description", "og:description") ||
		!runTitle && !runDesc && authorTwitterText)
	if insertAt < 0 {
		insertAt = anchor
		if dumpsRun && len(run) > 0 {
			insertAt = run[len(run)-1].at.to
			for _, t := range run {
				if injectedOGOrder[t.key] > injectedOGOrder["og:image:alt"] {
					insertAt = t.at.from
					break
				}
			}
		}
	}
	type edit struct {
		at   span
		text string
	}
	var edits []edit
	for i, c := range cuts {
		text := ""
		if i == 0 {
			text = group
		}
		edits = append(edits, edit{c, text})
	}
	if len(cuts) == 0 {
		edits = append(edits, edit{span{insertAt, insertAt}, group})
	}
	if rewriteCard {
		edits = append(edits, edit{card.at, large})
	} else if cards == 0 {
		at := edits[len(edits)-1].at.to
		if dumpsRun {
			for _, t := range run {
				if injectedOGOrder[t.key] > injectedOGOrder["twitter:card"] {
					at = t.at.from
					break
				}
				at = max(at, t.at.to)
			}
		}
		edits = append(edits, edit{span{at, at}, large})
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].at.from < edits[j].at.from })
	var out []byte
	pos := 0
	for _, e := range edits {
		out = append(out, data[pos:e.at.from]...)
		out = append(out, e.text...)
		pos = e.at.to
	}
	return append(out, data[pos:]...)
}

type rewritten struct {
	path string
	old  []byte
	mode os.FileMode
}

func restorePages(pages []rewritten) error {
	var first error
	for _, p := range pages {
		if err := replaceKeepingMode(p.path, p.old, p.mode); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func replaceKeepingMode(path string, data []byte, mode os.FileMode) error {
	if err := writeAtomic(path, data); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func retagDump(dir string, im shareImage) ([]rewritten, error) {
	var done []rewritten
	apply := func(path string, guest bool, page string) error {
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() {
			return err
		}
		data, ok, err := readHTML(path)
		if err != nil || !ok {
			return err
		}
		one := im
		one.pageURL = page
		if !guest {
			one.width, one.height = 640, 400
		}
		out := retagImage(data, guest, one)
		if bytes.Equal(out, data) {
			return nil
		}
		if err := replaceKeepingMode(path, out, st.Mode().Perm()); err != nil {
			return err
		}
		done = append(done, rewritten{path, data, st.Mode().Perm()})
		return nil
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return nil, nil
	}
	err := htmlFiles(dir, func(path string) error {
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		return apply(path, false, pageURL(im.pageURL, rel))
	})
	if err == nil {
		guest := filepath.Join(dir, guestFile)
		if exists(guest) {
			err = apply(guest, true, im.pageURL)
		}
	}
	if err != nil {
		if rerr := restorePages(done); rerr != nil {
			return nil, fmt.Errorf("%w; e as páginas não voltaram: %v", err, rerr)
		}
		return nil, err
	}
	return done, nil
}
