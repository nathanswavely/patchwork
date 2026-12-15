// Command export writes a Patchwork instance's portable data to a directory
// of JSON files (the seamrip mechanism). See internal/seamrip for the export
// scope. Import the result with cmd/import.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/seamrip"
)

func main() {
	dbPath := flag.String("db", "data/patchwork.db", "path to patchwork database")
	outDir := flag.String("out", "./export", "output directory")
	flag.Parse()

	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		log.Fatalf("migrations fs: %v", err)
	}

	// Read-only: an exporter is a read tool, and database.Open's startup
	// checkpoint-then-migrate is right for a server that owns the file, not
	// for a tool that was only asked to look at it (GH issue #246 — a
	// source checkout newer than the running instance's image silently
	// migrated a live instance's on-disk schema during export). Requires
	// the -wal and -shm sidecars to be present and readable alongside the
	// database file; see docs/DEPLOYMENT.md.
	db, err := database.OpenReadOnly(*dbPath, migrations)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Printf("close database: %v", err)
		}
	}()

	if err := os.MkdirAll(*outDir, 0700); err != nil {
		log.Fatalf("create output dir: %v", err)
	}

	var totalSize int64
	var fileCount int

	if err := writeFile(*outDir, "instance.json", map[string]interface{}{
		"name":    "Patchwork Export",
		"version": "dev",
		"kind":    seamrip.KindFull,
	}, &totalSize, &fileCount); err != nil {
		log.Fatalf("export: %v", err)
	}

	err = seamrip.Export(db, func(t seamrip.Table, items []map[string]any) error {
		fmt.Printf("  %-32s %d records\n", t.File, len(items))
		return writeFile(*outDir, t.File, items, &totalSize, &fileCount)
	})
	if err != nil {
		log.Fatalf("export: %v", err)
	}

	if err := os.WriteFile(filepath.Join(*outDir, "README.txt"), []byte(seamrip.ReadmeText), 0600); err != nil {
		log.Fatalf("write README.txt: %v", err)
	}
	fileCount++

	fmt.Printf("\nExport complete:\n")
	fmt.Printf("  Files:      %d\n", fileCount)
	fmt.Printf("  Total size: %s\n", formatBytes(totalSize))
	fmt.Printf("  Output dir: %s\n", *outDir)
}

func writeFile(dir, name string, data interface{}, totalSize *int64, fileCount *int) error {
	path := filepath.Join(dir, name)
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", name, err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	*totalSize += int64(len(b))
	*fileCount++
	return nil
}

func formatBytes(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(b)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(b)/(1024*1024))
}
