package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStaticServesPWAAssets(t *testing.T) {
	s, root := localServer(t)
	if err := ensurePWAAssets(root); err != nil {
		t.Fatal(err)
	}
	entries, err := pwaAssets.ReadDir("pwa")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		url, dir := "/_/"+entry.Name(), filepath.Join(root, "dumps", "_")
		if entry.Name() == "manifest.webmanifest" {
			url, dir = "/"+entry.Name(), filepath.Join(root, "dumps")
		}
		if _, err := os.Stat(filepath.Join(dir, entry.Name())); err != nil {
			t.Fatal(err)
		}
		if w := get(s, url, "127.0.0.1:1234"); w.Code != 200 {
			t.Errorf("%s: %d", url, w.Code)
		}
	}
	w := get(s, "/manifest.webmanifest", "127.0.0.1:1234")
	if got := w.Header().Get("Content-Type"); got != "application/manifest+json" {
		t.Errorf("Content-Type do manifest: %q", got)
	}
}
