// Package db provides SQLite connectivity and schema setup.
package db

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var schemaFS embed.FS

// Open connects to SQLite and applies the schema.
func Open(path string) (*sql.DB, error) {
	dsn := path
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	dsn += separator + "_foreign_keys=on&_busy_timeout=5000&_journal_mode=WAL"

	database, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	database.SetMaxOpenConns(1)

	if err := database.Ping(); err != nil {
		database.Close()
		return nil, err
	}

	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		database.Close()
		return nil, err
	}
	if _, err := database.Exec(string(schema)); err != nil {
		database.Close()
		return nil, fmt.Errorf("apply database schema: %w", err)
	}
	if err := ensureCoverColumns(database); err != nil {
		database.Close()
		return nil, fmt.Errorf("migrate cover columns: %w", err)
	}

	if err := updateCoverConstraints(database, string(schema)); err != nil {
		database.Close()
		return nil, fmt.Errorf("migrate cover constraints: %w", err)
	}

	return database, nil
}

// ensureCoverColumns adds cover settings introduced after the table was created.
func ensureCoverColumns(database *sql.DB) error {
	rows, err := database.Query(`PRAGMA table_info(book_covers)`)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var columnID, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&columnID, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		existing[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	columns := []struct {
		name       string
		definition string
	}{
		{"style", "TEXT NOT NULL DEFAULT 'default' CHECK (style IN ('default', 'photo-reveal'))"},
		{"title_font", "TEXT NOT NULL DEFAULT 'go-bold' CHECK (title_font IN ('go-bold', 'go-medium', 'go-regular', 'go-mono'))"},
		{"title_y_ratio", "REAL NOT NULL DEFAULT 0.68 CHECK (title_y_ratio BETWEEN 0 AND 1)"},
		{"fade_start_ratio", "REAL NOT NULL DEFAULT 0.42 CHECK (fade_start_ratio BETWEEN -1 AND 1)"},
		{"fade_length_ratio", "REAL NOT NULL DEFAULT 0.40 CHECK (fade_length_ratio > 0 AND fade_length_ratio <= 1)"},
		{"title_size_pt", "REAL NOT NULL DEFAULT 64 CHECK (title_size_pt BETWEEN 24 AND 240)"},
	}
	for _, column := range columns {
		if existing[column.name] {
			continue
		}
		if _, err := database.Exec(`ALTER TABLE book_covers ADD COLUMN ` + column.name + ` ` + column.definition); err != nil {
			return err
		}
	}
	return nil
}

// updateCoverConstraints replaces old CHECK constraints without changing stored cover settings.
func updateCoverConstraints(database *sql.DB, schema string) (resultErr error) {
	var definition string
	if err := database.QueryRow(`SELECT sql FROM sqlite_schema WHERE type='table' AND name='book_covers'`).Scan(&definition); err != nil {
		return err
	}
	if !strings.Contains(definition, "title_size_pt BETWEEN 24 AND 96") && !strings.Contains(definition, "fade_start_ratio BETWEEN 0 AND 1") {
		return nil
	}
	const tableStart = "CREATE TABLE IF NOT EXISTS book_covers ("
	_, rest, foundStart := strings.Cut(schema, tableStart)
	body, _, foundEnd := strings.Cut(rest, ";")
	if !foundStart || !foundEnd {
		return errors.New("book_covers definition not found in schema")
	}
	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	// No tables reference book_covers. Copy by name because older columns were appended in place.
	const columns = `project_id,photo_id,title,style,title_font,spine_width_mm,title_y_ratio,fade_start_ratio,fade_length_ratio,title_size_pt,updated`
	for _, statement := range []string{
		`CREATE TABLE book_covers_new (` + body,
		`INSERT INTO book_covers_new (` + columns + `) SELECT ` + columns + ` FROM book_covers`,
		`DROP TABLE book_covers`,
		`ALTER TABLE book_covers_new RENAME TO book_covers`,
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}
