package main

import (
	"bytes"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

var (
	chromeBarRe  = regexp.MustCompile(`<dumps-bar\b` + attrPat + `></dumps-bar>`)
	chromeFootRe = regexp.MustCompile(`<dumps-footer\b` + attrPat + `></dumps-footer>`)
	chromeJSRe   = regexp.MustCompile(`^<script src="/_/dumps-bar\.js\?v=[A-Za-z0-9._-]*" defer></script>`)
	ogInjectedRe = regexp.MustCompile(`^<meta (?:property|name)="((?:og|twitter):[a-z_:]+)" content="([^"<>]*)">`)
)

var injectedOGOrder = map[string]int{
	"og:type": 0, "og:site_name": 1, "og:title": 2, "og:description": 3, "og:url": 4, "og:locale": 5,
	"og:image": 6, "og:image:width": 7, "og:image:height": 8, "og:image:alt": 9,
	"twitter:card": 10, "twitter:title": 11, "twitter:description": 12,
}

type span struct{ from, to int }

func cutSpans(data []byte, spans []span) []byte {
	if len(spans) == 0 {
		return data
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].from < spans[j].from })
	var out []byte
	pos := 0
	for _, s := range spans {
		if s.from > pos {
			out = append(out, data[pos:s.from]...)
		}
		if s.to > pos {
			pos = s.to
		}
	}
	return append(out, data[pos:]...)
}

func chromeSpans(data, view []byte, pageURL string) []span {
	var spans []span
	want := []byte(pyEsc(pageURL))
	for _, re := range []*regexp.Regexp{chromeBarRe, chromeFootRe} {
		for _, m := range re.FindAllIndex(view, -1) {
			if !bytes.Contains(data[m[0]:m[1]], want) {
				continue
			}
			end := m[1]
			if js := chromeJSRe.FindIndex(data[end:]); js != nil {
				end += js[1]
			}
			spans = append(spans, span{m[0], end})
		}
	}
	return spans
}

func schemeHost(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func validDumpURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" &&
		strings.HasSuffix(u.Path, "/") && u.RawQuery == "" && u.Fragment == ""
}

func ogRunSpan(data, view []byte, pageURL string) (span, bool) {
	at, ok := firstEnd(view, ogHeadRe)
	if !ok {
		at, ok = firstEnd(view, ogHTMLRe, doctypeRe)
	}
	if !ok {
		at = 0
		if bytes.HasPrefix(data, bomUTF8) {
			at = 3
		}
	}
	end := len(view)
	if loc := headEndRe.FindIndex(view); loc != nil {
		end = loc[0]
	}
	found := metas(data, view, end)
	first := func(k string) string {
		for _, d := range found {
			if d.key() == k {
				return d["content"]
			}
		}
		return ""
	}
	site := pyEsc(hostOf(pageURL))
	own := pyEsc(pageURL)
	thumb := pyEsc(schemeHost(pageURL) + "/_/thumbs/" + path.Base(strings.TrimSuffix(pageURL, "/")) + ".jpg")
	authorDesc := cleanText(first("description"))
	run := map[string]string{}
	accept := func(key, val string) bool {
		title := run["og:title"]
		if _, has := run["og:title"]; !has {
			title = pyEsc(cleanText(first("og:title")))
		}
		switch key {
		case "og:type":
			return val == "website"
		case "og:site_name":
			return val == site
		case "og:locale":
			return val == "pt_BR"
		case "og:url":
			return strings.HasPrefix(val, own)
		case "og:image":
			return strings.HasPrefix(val, thumb)
		case "og:image:width":
			return val == "640"
		case "og:image:height":
			return val == "400"
		case "og:image:alt", "twitter:title":
			return title != "" && val == title
		case "twitter:card":
			return val == "summary" || val == "summary_large_image"
		case "twitter:description":
			if d, has := run["og:description"]; has {
				return val == d
			}
			if authorDesc != "" {
				return val == pyEsc(authorDesc)
			}
			return strings.HasPrefix(val, "Publicado ") && strings.HasSuffix(val, " em "+site)
		}
		return true
	}
	pos := at
	last := -1
	image := span{-1, -1}
	for {
		m := ogInjectedRe.FindSubmatchIndex(data[pos:])
		if m == nil {
			break
		}
		key := string(data[pos+m[2] : pos+m[3]])
		val := string(data[pos+m[4] : pos+m[5]])
		idx, known := injectedOGOrder[key]
		if !known || idx <= last || !accept(key, val) {
			break
		}
		run[key] = val
		if strings.HasPrefix(key, "og:image") {
			if image.from < 0 {
				image.from = pos + m[0]
			}
			image.to = pos + m[1]
		}
		last = idx
		pos += m[1]
	}
	_, hasURL := run["og:url"]
	_, hasType := run["og:type"]
	_, hasSite := run["og:site_name"]
	_, hasLocale := run["og:locale"]
	mirrors := func(twitter, og string) bool {
		t, ok := run[twitter]
		o, has := run[og]
		return ok && has && t == o
	}
	if hasURL || hasType && hasSite && hasLocale || mirrors("twitter:title", "og:title") || mirrors("twitter:description", "og:description") {
		return span{at, pos}, true
	}
	if _, hasImage := run["og:image"]; hasImage {
		return image, true
	}
	return span{}, false
}

func unprepareDir(root, pageURL string) error {
	return htmlFiles(root, func(path string) error {
		data, ok, err := readHTML(path)
		if err != nil || !ok {
			return err
		}
		out := cutSpans(data, chromeSpans(data, mask(data), pageURL))
		if s, found := ogRunSpan(out, mask(out), pageURL); found {
			out = cutSpans(out, []span{s})
		}
		if bytes.Equal(out, data) {
			return nil
		}
		return writeHTML(path, out)
	})
}

func unprepareCmd(args []string) int {
	fs := flag.NewFlagSet("unprepare", flag.ContinueOnError)
	dir := fs.String("dir", "", "")
	pageURL := fs.String("url", "", "")
	if err := fs.Parse(args); err != nil || *dir == "" || *pageURL == "" || fs.NArg() != 0 {
		usage()
		return 1
	}
	if !validDumpURL(*pageURL) {
		fmt.Fprintln(os.Stderr, "erro: --url precisa ser http(s)://host/caminho/ com barra final:", *pageURL)
		return 1
	}
	if st, err := os.Lstat(*dir); err != nil || !st.IsDir() {
		fmt.Fprintln(os.Stderr, "erro: pasta inexistente ou symlink:", *dir)
		return 1
	}
	if err := unprepareDir(*dir, *pageURL); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		return 4
	}
	return 0
}
