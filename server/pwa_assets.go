package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed pwa
var pwaAssets embed.FS

func ensurePWAAssets(root string) error {
	entries, err := pwaAssets.ReadDir("pwa")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		data, err := pwaAssets.ReadFile("pwa/" + name)
		if err != nil {
			return fmt.Errorf("ler asset %s: %w", name, err)
		}
		dir := filepath.Join(root, "dumps", "_")
		if name == "manifest.webmanifest" {
			dir = filepath.Join(root, "dumps")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("criar diretório de assets PWA: %w", err)
		}
		if err := writeAtomic(filepath.Join(dir, name), data); err != nil {
			return fmt.Errorf("gravar asset PWA %s: %w", name, err)
		}
	}
	return nil
}
