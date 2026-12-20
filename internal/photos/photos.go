// Package photos manages project photo metadata and owned image files.
package photos

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
)

var ErrNoRecord = errors.New("photo not found")
var ErrDuplicate = errors.New("duplicate photo")
var ErrCoverPhoto = errors.New("cover photo cannot be included in interior pages")

const MaxFileSize = 100 << 20
const MaxBatchFiles = 10_000

type Photo struct {
	ID, ProjectID                              int
	Filename, StorageKey, SHA256Digest, Format string
	Size                                       int64
	Width, Height, Orientation                 int
	Captured                                   string
	Favorite, Excluded, Cover                  bool
	Latitude, Longitude                        sql.NullFloat64
}

type Store struct {
	DB                    *sql.DB
	PhotoStorageDirectory string
}

// List returns metadata ordered by camera capture time, with unknown dates last.
func (s *Store) List(projectID int) ([]Photo, error) {
	rows, err := s.DB.Query(`SELECT p.id, p.project_id, p.filename, p.storage_key, p.hash, p.format, p.size, p.width, p.height, p.orientation, coalesce(p.captured, ''), p.favorite, p.excluded, c.photo_id IS NOT NULL, p.latitude, p.longitude FROM photos p LEFT JOIN book_covers c ON c.project_id=p.project_id AND c.photo_id=p.id WHERE p.project_id = ? ORDER BY p.captured IS NULL, p.captured, p.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projectPhotos := []Photo{}
	for rows.Next() {
		var photo Photo
		if err := rows.Scan(&photo.ID, &photo.ProjectID, &photo.Filename, &photo.StorageKey, &photo.SHA256Digest, &photo.Format, &photo.Size, &photo.Width, &photo.Height, &photo.Orientation, &photo.Captured, &photo.Favorite, &photo.Excluded, &photo.Cover, &photo.Latitude, &photo.Longitude); err != nil {
			return nil, err
		}
		projectPhotos = append(projectPhotos, photo)
	}
	return projectPhotos, rows.Err()
}

// HasIncludedPhotos reports whether the project has a photo available for assignment.
func (s *Store) HasIncludedPhotos(projectID int) (bool, error) {
	var hasIncludedPhotos bool
	err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM photos WHERE project_id=? AND excluded=0)`, projectID).Scan(&hasIncludedPhotos)
	return hasIncludedPhotos, err
}

// HasPhotos reports whether the project contains any imported photo records.
func (s *Store) HasPhotos(projectID int) (bool, error) {
	var hasPhotos bool
	err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM photos WHERE project_id=?)`, projectID).Scan(&hasPhotos)
	return hasPhotos, err
}

// Get loads a photo only if it belongs to the requested project.
func (s *Store) Get(projectID, photoID int) (Photo, error) {
	var photo Photo
	err := s.DB.QueryRow(`SELECT p.id, p.project_id, p.filename, p.storage_key, p.hash, p.format, p.size, p.width, p.height, p.orientation, coalesce(p.captured, ''), p.favorite, p.excluded, c.photo_id IS NOT NULL, p.latitude, p.longitude FROM photos p LEFT JOIN book_covers c ON c.project_id=p.project_id AND c.photo_id=p.id WHERE p.project_id=? AND p.id=?`, projectID, photoID).Scan(&photo.ID, &photo.ProjectID, &photo.Filename, &photo.StorageKey, &photo.SHA256Digest, &photo.Format, &photo.Size, &photo.Width, &photo.Height, &photo.Orientation, &photo.Captured, &photo.Favorite, &photo.Excluded, &photo.Cover, &photo.Latitude, &photo.Longitude)
	if errors.Is(err, sql.ErrNoRows) {
		return Photo{}, ErrNoRecord
	}
	return photo, err
}

// SetFlag persists a flag and unassigns an omitted photo in the same transaction.
// Favorite changes preserve page membership; only an explicit rebuild rearranges photos.
func (s *Store) SetFlag(projectID, photoID int, flagName string, isEnabled bool) (resultErr error) {
	if flagName != "favorite" && flagName != "excluded" {
		return fmt.Errorf("unknown photo flag %q", flagName)
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		// Committed or already rolled-back transactions need no additional cleanup.
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	if flagName == "excluded" && !isEnabled {
		var isCoverPhoto bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM book_covers WHERE project_id=? AND photo_id=?)`, projectID, photoID).Scan(&isCoverPhoto); err != nil {
			return err
		}
		if isCoverPhoto {
			return ErrCoverPhoto
		}
	}
	updateResult, err := tx.Exec("UPDATE photos SET "+flagName+"=? WHERE project_id=? AND id=?", isEnabled, projectID, photoID)
	if err != nil {
		return err
	}
	updatedRows, err := updateResult.RowsAffected()
	if err != nil {
		return err
	}
	if updatedRows == 0 {
		return ErrNoRecord
	}
	if flagName == "excluded" && isEnabled {
		if _, err := tx.Exec(`DELETE FROM page_photos WHERE project_id=? AND photo_id=?`, projectID, photoID); err != nil {
			return fmt.Errorf("unassign omitted photo: %w", err)
		}
	}
	return tx.Commit()
}

// Thumbnail returns preview bytes only if the photo belongs to the requested project.
func (s *Store) Thumbnail(projectID, photoID int) ([]byte, error) {
	var content []byte
	err := s.DB.QueryRow(`SELECT t.content FROM photo_thumbnails t JOIN photos p ON p.id=t.photo_id WHERE p.project_id=? AND p.id=?`, projectID, photoID).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoRecord
	}
	return content, err
}

// FullResolution returns visibly oriented PNG data for an owned original photo.
func (s *Store) FullResolution(projectID, photoID int) ([]byte, error) {
	photo, err := s.Get(projectID, photoID)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(filepath.Join(s.PhotoStorageDirectory, photo.StorageKey, "original"))
	if err != nil {
		return nil, fmt.Errorf("open original photo: %w", err)
	}
	decoded, _, decodeErr := image.Decode(file)
	if err := file.Close(); err != nil {
		return nil, errors.Join(decodeErr, err)
	}
	if decodeErr != nil {
		return nil, fmt.Errorf("decode original photo: %w", decodeErr)
	}
	var content bytes.Buffer
	if err := png.Encode(&content, orientedImage{decoded, photo.Orientation}); err != nil {
		return nil, fmt.Errorf("orient original photo: %w", err)
	}
	return content.Bytes(), nil
}

// Remove stages files out of service before deleting metadata and rolls back on database failure.
func (s *Store) Remove(projectID, photoID int) error {
	photo, err := s.Get(projectID, photoID)
	if err != nil {
		return err
	}
	originalDirectory := filepath.Join(s.PhotoStorageDirectory, photo.StorageKey)
	tombstoneDirectory := originalDirectory + ".deleting"
	if err := os.Rename(originalDirectory, tombstoneDirectory); err != nil {
		return fmt.Errorf("stage photo removal: %w", err)
	}
	if _, err := s.DB.Exec(`DELETE FROM photos WHERE project_id=? AND id=?`, projectID, photoID); err != nil {
		return errors.Join(err, os.Rename(tombstoneDirectory, originalDirectory))
	}
	if err := os.RemoveAll(tombstoneDirectory); err != nil {
		return fmt.Errorf("photo removed but file cleanup failed: %w", err)
	}
	return nil
}
