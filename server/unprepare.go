package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
)

var (
	chromeBarRe  = regexp.MustCompile(`<dumps-bar\b` + attrPat + `></dumps-bar>`)
	chromeFootRe = regexp.MustCompile(`<dumps-footer\b` + attrPat + `></dumps-footer>`)
	chromeJSRe   = regexp.MustCompile(`^<script src="/_/dumps-bar\.js\?v=[A-Za-z0-9._-]*" defer></script>`)
	ogInjectedRe = regexp.MustCompile(`^<meta (?:property|name)="((?:og|twitter):[a-z_:]+)" content="[^"<>]*">`)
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
		out = append(out, data[pos:s.from]...)
		pos = s.to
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
	pos := at
	last := -1
	ownURL := false
	for {
		m := ogInjectedRe.FindSubmatchIndex(data[pos:])
		if m == nil {
			break
		}
		key := string(data[pos+m[2] : pos+m[3]])
		idx, known := injectedOGOrder[key]
		if !known || idx <= last {
			break
		}
		if key == "og:url" && bytes.Contains(data[pos:pos+m[1]], []byte(pyEsc(pageURL))) {
			ownURL = true
		}
		last = idx
		pos += m[1]
	}
	if !ownURL {
		return span{}, false
	}
	return span{at, pos}, true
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
	if st, err := os.Stat(*dir); err != nil || !st.IsDir() {
		fmt.Fprintln(os.Stderr, "erro: pasta inexistente:", *dir)
		return 1
	}
	if err := unprepareDir(*dir, *pageURL); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		return 4
	}
	return 0
}
