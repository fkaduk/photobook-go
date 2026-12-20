// Package covers manages project cover settings and cover-photo ownership.
package covers

import (
	"database/sql"
	"errors"
	"fmt"
)

var ErrNoPhoto = errors.New("cover photo not found")
var ErrInvalidStyle = errors.New("invalid cover style")
var ErrInvalidFont = errors.New("invalid cover font")
var ErrIneligiblePhoto = errors.New("photo aspect ratio is not suitable for a cover")

const StyleDefault = "default"
const StylePhotoReveal = "photo-reveal"
const PhotoRatioTolerance = 0.15

const (
	FontGoBold    = "go-bold"
	FontGoMedium  = "go-medium"
	FontGoRegular = "go-regular"
	FontGoMono    = "go-mono"
)

const (
	DefaultTitleYRatio     = 0.68
	DefaultFadeStartRatio  = 0.42
	DefaultFadeLengthRatio = 0.40
	DefaultTitleSizePT     = 64

	MinFadeStartRatio  = 0.10
	MaxFadeStartRatio  = 0.80
	MinFadeLengthRatio = 0.05
	MaxFadeLengthRatio = 0.50
	MinTitleSizePT     = 24
	MaxTitleSizePT     = 96
)

// RevealLayout stores Photo Reveal geometry and title size.
type RevealLayout struct {
	TitleYRatio     float64
	FadeStartRatio  float64
	FadeLengthRatio float64
	TitleSizePT     float64
}

// DefaultRevealLayout returns the composition used before layout controls existed.
func DefaultRevealLayout() RevealLayout {
	return RevealLayout{
		TitleYRatio:     DefaultTitleYRatio,
		FadeStartRatio:  DefaultFadeStartRatio,
		FadeLengthRatio: DefaultFadeLengthRatio,
		TitleSizePT:     DefaultTitleSizePT,
	}
}

// Cover contains the editable settings for a project's wraparound cover.
type Cover struct {
	ProjectID    int
	PhotoID      sql.NullInt64
	Title        string
	Style        string
	TitleFont    string
	SpineWidthMM sql.NullFloat64
	Reveal       RevealLayout
}

// Store persists cover settings and cover-only photo state.
type Store struct {
	DB *sql.DB
}

// Get returns saved settings or unsaved defaults for a project.
func (s *Store) Get(projectID int, defaultTitle string) (Cover, error) {
	cover := Cover{ProjectID: projectID, Title: defaultTitle, Style: StyleDefault, TitleFont: FontGoBold, Reveal: DefaultRevealLayout()}
	err := s.DB.QueryRow(`
		SELECT photo_id, title, style, title_font, spine_width_mm, title_y_ratio, fade_start_ratio, fade_length_ratio, title_size_pt
		FROM book_covers
		WHERE project_id=?`, projectID).Scan(
		&cover.PhotoID,
		&cover.Title,
		&cover.Style,
		&cover.TitleFont,
		&cover.SpineWidthMM,
		&cover.Reveal.TitleYRatio,
		&cover.Reveal.FadeStartRatio,
		&cover.Reveal.FadeLengthRatio,
		&cover.Reveal.TitleSizePT,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return cover, nil
	}
	return cover, err
}

// Save updates editable text and geometry while preserving the selected photo.
func (s *Store) Save(projectID int, title, style, titleFont string, spineWidthMM sql.NullFloat64, reveal RevealLayout) error {
	if !ValidStyle(style) {
		return ErrInvalidStyle
	}
	if !ValidFont(titleFont) {
		return ErrInvalidFont
	}
	_, err := s.DB.Exec(`
		INSERT INTO book_covers(project_id, title, style, title_font, spine_width_mm, title_y_ratio, fade_start_ratio, fade_length_ratio, title_size_pt)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET
			title=excluded.title,
			style=excluded.style,
			title_font=excluded.title_font,
			spine_width_mm=excluded.spine_width_mm,
			title_y_ratio=excluded.title_y_ratio,
			fade_start_ratio=excluded.fade_start_ratio,
			fade_length_ratio=excluded.fade_length_ratio,
			title_size_pt=excluded.title_size_pt,
			updated=CURRENT_TIMESTAMP`,
		projectID, title, style, titleFont, spineWidthMM, reveal.TitleYRatio, reveal.FadeStartRatio, reveal.FadeLengthRatio, reveal.TitleSizePT)
	if err != nil {
		return fmt.Errorf("save cover settings: %w", err)
	}
	return nil
}

// ValidStyle reports whether style names a supported cover composition.
func ValidStyle(style string) bool {
	return style == StyleDefault || style == StylePhotoReveal
}

// ValidFont reports whether font names a bundled cover typeface.
func ValidFont(font string) bool {
	switch font {
	case FontGoBold, FontGoMedium, FontGoRegular, FontGoMono:
		return true
	default:
		return false
	}
}

// PhotoEligible reports whether a photo can fill the cover without significant cropping or empty space.
func PhotoEligible(coverWidth, coverHeight float64, photoWidth, photoHeight int) bool {
	if coverWidth <= 0 || coverHeight <= 0 || photoWidth <= 0 || photoHeight <= 0 {
		return false
	}
	relativeRatio := (float64(photoWidth) / float64(photoHeight)) / (coverWidth / coverHeight)
	return relativeRatio >= 1-PhotoRatioTolerance && relativeRatio <= 1+PhotoRatioTolerance
}

// SelectPhoto reserves one project photo for the cover and returns the old cover photo to the assignment tray.
func (s *Store) SelectPhoto(projectID, photoID int, defaultTitle string) (resultErr error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, err)
		}
	}()

	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM photos WHERE project_id=? AND id=?)`, projectID, photoID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNoPhoto
	}

	var oldPhotoID sql.NullInt64
	err = tx.QueryRow(`SELECT photo_id FROM book_covers WHERE project_id=?`, projectID).Scan(&oldPhotoID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO book_covers(project_id, photo_id, title)
		VALUES (?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET photo_id=excluded.photo_id, updated=CURRENT_TIMESTAMP`, projectID, photoID, defaultTitle); err != nil {
		return err
	}
	if oldPhotoID.Valid && int(oldPhotoID.Int64) != photoID {
		if _, err := tx.Exec(`UPDATE photos SET excluded=0 WHERE project_id=? AND id=?`, projectID, oldPhotoID.Int64); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE photos SET excluded=1 WHERE project_id=? AND id=?`, projectID, photoID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM page_photos WHERE project_id=? AND photo_id=?`, projectID, photoID); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearPhoto removes the cover selection and returns that photo to the assignment tray.
func (s *Store) ClearPhoto(projectID int) (resultErr error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, err)
		}
	}()

	var photoID sql.NullInt64
	err = tx.QueryRow(`SELECT photo_id FROM book_covers WHERE project_id=?`, projectID).Scan(&photoID)
	if errors.Is(err, sql.ErrNoRows) || !photoID.Valid {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE book_covers SET photo_id=NULL, updated=CURRENT_TIMESTAMP WHERE project_id=?`, projectID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE photos SET excluded=0 WHERE project_id=? AND id=?`, projectID, photoID.Int64); err != nil {
		return err
	}
	return tx.Commit()
}

// IsCoverPhoto reports whether a photo is reserved for this project's cover.
func (s *Store) IsCoverPhoto(projectID, photoID int) (bool, error) {
	var selected bool
	err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM book_covers WHERE project_id=? AND photo_id=?)`, projectID, photoID).Scan(&selected)
	return selected, err
}
