package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func withoutSchemaBlock(t *testing.T, schema, block string) string {
	t.Helper()
	updated := strings.Replace(schema, block, "", 1)
	if updated == schema {
		t.Fatalf("schema block not found: %q", block)
	}
	return updated
}

// TestOpenMigratesExistingCoverTable preserves cover data while adding settings once.
func TestOpenMigratesExistingCoverTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	database, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	legacySchema := string(schema)
	legacySchema = withoutSchemaBlock(t, legacySchema, "    style             TEXT     NOT NULL    DEFAULT 'default' CHECK (\n        style IN ('default', 'photo-reveal')\n    ),\n")
	legacySchema = withoutSchemaBlock(t, legacySchema, "    title_font        TEXT     NOT NULL    DEFAULT 'go-bold' CHECK (\n        title_font IN ('go-bold', 'go-medium', 'go-regular', 'go-mono')\n    ),\n")
	legacySchema = withoutSchemaBlock(t, legacySchema, "    title_y_ratio     REAL     NOT NULL    DEFAULT 0.68      CHECK (\n        title_y_ratio BETWEEN 0 AND 1\n    ),\n")
	legacySchema = withoutSchemaBlock(t, legacySchema, "    fade_start_ratio  REAL     NOT NULL    DEFAULT 0.42      CHECK (\n        fade_start_ratio BETWEEN -1 AND 1\n    ),\n")
	legacySchema = withoutSchemaBlock(t, legacySchema, "    fade_length_ratio REAL     NOT NULL    DEFAULT 0.40      CHECK (\n        fade_length_ratio > 0\n        AND fade_length_ratio <= 1\n    ),\n")
	legacySchema = withoutSchemaBlock(t, legacySchema, "    title_size_pt     REAL     NOT NULL    DEFAULT 64        CHECK (\n        title_size_pt BETWEEN 24 AND 240\n    ),\n")
	if _, err := database.Exec(legacySchema + `
		INSERT INTO projects(id,name,book_format_id) VALUES(7,'Legacy',1);
		INSERT INTO book_covers(project_id,title,spine_width_mm) VALUES(7,'Legacy title',12);`); err != nil {
		t.Fatal(err)
	}
	database.Close()

	for range 2 {
		database, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var title, style, titleFont string
		var titleY, fadeStart, fadeLength, titleSize float64
		if err := database.QueryRow(`SELECT title,style,title_font,title_y_ratio,fade_start_ratio,fade_length_ratio,title_size_pt FROM book_covers WHERE project_id=7`).Scan(&title, &style, &titleFont, &titleY, &fadeStart, &fadeLength, &titleSize); err != nil {
			t.Fatal(err)
		}
		if title != "Legacy title" || style != "default" || titleFont != "go-bold" || titleY != 0.68 || fadeStart != 0.42 || fadeLength != 0.40 || titleSize != 64 {
			t.Fatalf("migrated cover=(%q,%q,%q,%v,%v,%v,%v)", title, style, titleFont, titleY, fadeStart, fadeLength, titleSize)
		}
		if _, err := database.Exec(`UPDATE book_covers SET style='unknown' WHERE project_id=7`); err == nil {
			t.Fatal("migrated style column accepted an unknown style")
		}
		if _, err := database.Exec(`UPDATE book_covers SET title_font='comic' WHERE project_id=7`); err == nil {
			t.Fatal("migrated font column accepted an unknown font")
		}
		if _, err := database.Exec(`UPDATE book_covers SET title_y_ratio=2 WHERE project_id=7`); err == nil {
			t.Fatal("migrated title position accepted an out-of-range value")
		}
		if _, err := database.Exec(`UPDATE book_covers SET title_size_pt=241 WHERE project_id=7`); err == nil {
			t.Fatal("migrated title size accepted an out-of-range value")
		}
		database.Close()
	}
}

// TestOpenUpdatesExistingCoverConstraints verifies new slider ranges and preserves saved covers.
func TestOpenUpdatesExistingCoverConstraints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	database, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	legacySchema := strings.NewReplacer(
		"title_size_pt BETWEEN 24 AND 240", "title_size_pt BETWEEN 24 AND 96",
		"fade_start_ratio BETWEEN -1 AND 1", "fade_start_ratio BETWEEN 0 AND 1",
	).Replace(string(schema))
	if _, err := database.Exec(legacySchema + `
		INSERT INTO projects(id,name,book_format_id) VALUES(7,'Legacy',1);
		INSERT INTO book_covers(project_id,title,style,title_size_pt) VALUES(7,'Legacy title','photo-reveal',96);`); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	for _, savedSize := range []float64{96, 240} {
		database, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var title, style string
		var size float64
		if err := database.QueryRow(`SELECT title,style,title_size_pt FROM book_covers WHERE project_id=7`).Scan(&title, &style, &size); err != nil {
			t.Fatal(err)
		}
		if title != "Legacy title" || style != "photo-reveal" || size != savedSize {
			t.Fatalf("saved cover: %q, %q, %g pt; want Legacy title, photo-reveal, %g pt", title, style, size, savedSize)
		}
		if _, err := database.Exec(`UPDATE book_covers SET title_size_pt=240,fade_start_ratio=-0.35 WHERE project_id=7`); err != nil {
			t.Fatal(err)
		}
		if err := database.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
