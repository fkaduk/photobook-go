// Package printing contains book production formats.
package printing

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

var ErrNoRecord = errors.New("printing: no matching record found")

type BookFormat struct {
	ID              int
	Slug            string
	Name            string
	WidthMM         float64
	HeightMM        float64
	Parameters      FormatParameters
	PresetProvider  string
	PresetSelection json.RawMessage
}

// ResolvedParameters returns persisted parameters or legacy defaults for in-memory formats.
func (format BookFormat) ResolvedParameters() FormatParameters {
	if format.Parameters.Version == 0 {
		return DefaultFormatParameters(format.WidthMM, format.HeightMM)
	}
	return format.Parameters
}

type BookFormats struct {
	DB *sql.DB
}

// Get returns the book format with the given ID.
func (f *BookFormats) Get(formatID int) (BookFormat, error) {
	format, err := scanBookFormat(f.DB.QueryRow(`
		SELECT f.id, f.slug, f.name, f.width_mm, f.height_mm,
		       p.parameters, p.preset_provider, p.preset_selection
		FROM book_formats AS f
		LEFT JOIN book_format_parameters AS p ON p.book_format_id = f.id
		WHERE f.id = ?`, formatID))
	if errors.Is(err, sql.ErrNoRows) {
		return BookFormat{}, ErrNoRecord
	}
	return format, err
}

// ListForSetup returns the default first and offers the retired format only to projects already using it.
func (f *BookFormats) ListForSetup(currentFormatID int) ([]BookFormat, error) {
	rows, err := f.DB.Query(`
		SELECT f.id, f.slug, f.name, f.width_mm, f.height_mm,
		       p.parameters, p.preset_provider, p.preset_selection
		FROM book_formats AS f
		LEFT JOIN book_format_parameters AS p ON p.book_format_id = f.id
		WHERE f.slug <> 'square-21' OR f.id = ?
		ORDER BY (f.slug = ?) DESC, f.id`, currentFormatID, CEWEXLSlug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	formats := []BookFormat{}
	for rows.Next() {
		format, err := scanBookFormat(rows)
		if err != nil {
			return nil, err
		}
		formats = append(formats, format)
	}
	return formats, rows.Err()
}

// Create validates and persists a reusable custom book format.
func (f *BookFormats) Create(format BookFormat) (formatID int, resultErr error) {
	format.Name = strings.TrimSpace(format.Name)
	if format.Name == "" {
		return 0, errors.New("printing: format name is required")
	}
	if err := format.Parameters.Validate(); err != nil {
		return 0, fmt.Errorf("printing: invalid format parameters: %w", err)
	}
	if (format.PresetProvider == "") != (len(format.PresetSelection) == 0) {
		return 0, errors.New("printing: preset provider and selection must both be present")
	}
	encodedParameters, err := json.Marshal(format.Parameters)
	if err != nil {
		return 0, fmt.Errorf("printing: encode format parameters: %w", err)
	}

	tx, err := f.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, tx.Rollback())
		}
	}()
	format.Slug, err = availableSlug(tx, firstNonemptyString(format.Slug, format.Name))
	if err != nil {
		return 0, err
	}
	result, err := tx.Exec(`
		INSERT INTO book_formats(slug, name, width_mm, height_mm)
		VALUES(?, ?, ?, ?)`,
		format.Slug,
		format.Name,
		format.Parameters.Content.WidthMM,
		format.Parameters.Content.HeightMM,
	)
	if err != nil {
		return 0, err
	}
	insertedID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	var provider, selection any
	if format.PresetProvider != "" {
		provider = format.PresetProvider
		selection = []byte(format.PresetSelection)
	}
	if _, err := tx.Exec(`
		INSERT INTO book_format_parameters(book_format_id, parameters, preset_provider, preset_selection)
		VALUES(?, ?, ?, ?)`, insertedID, encodedParameters, provider, selection); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(insertedID), nil
}

type bookFormatScanner interface {
	Scan(...any) error
}

func scanBookFormat(scanner bookFormatScanner) (BookFormat, error) {
	var format BookFormat
	var encodedParameters, presetSelection []byte
	var presetProvider sql.NullString
	if err := scanner.Scan(
		&format.ID,
		&format.Slug,
		&format.Name,
		&format.WidthMM,
		&format.HeightMM,
		&encodedParameters,
		&presetProvider,
		&presetSelection,
	); err != nil {
		return BookFormat{}, err
	}
	if format.Slug == CEWEXLSlug {
		format.Parameters = ceweXLParameters()
	} else if len(encodedParameters) == 0 {
		format.Parameters = DefaultFormatParameters(format.WidthMM, format.HeightMM)
	} else if err := json.Unmarshal(encodedParameters, &format.Parameters); err != nil {
		return BookFormat{}, fmt.Errorf("printing: decode parameters for format %d: %w", format.ID, err)
	}
	if err := format.Parameters.Validate(); err != nil {
		return BookFormat{}, fmt.Errorf("printing: validate parameters for format %d: %w", format.ID, err)
	}
	format.WidthMM = format.Parameters.Content.WidthMM
	format.HeightMM = format.Parameters.Content.HeightMM
	format.PresetProvider = presetProvider.String
	format.PresetSelection = presetSelection
	return format, nil
}

func availableSlug(tx *sql.Tx, value string) (string, error) {
	base := slugify(value)
	for suffix := 1; ; suffix++ {
		candidate := base
		if suffix > 1 {
			candidate = fmt.Sprintf("%s-%d", base, suffix)
		}
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM book_formats WHERE slug=?)`, candidate).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
}

func slugify(value string) string {
	var slug strings.Builder
	separator := false
	for _, character := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			if separator && slug.Len() > 0 {
				slug.WriteByte('-')
			}
			slug.WriteRune(character)
			separator = false
			continue
		}
		separator = true
	}
	if slug.Len() == 0 {
		return "custom-format"
	}
	return slug.String()
}

func firstNonemptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return "custom-format"
}
