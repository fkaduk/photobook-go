package photos

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattn/go-sqlite3"
	"github.com/rwcarlsen/goexif/exif"
	"golang.org/x/image/draw"
)

// InvalidImageError distinguishes recoverable file rejection from storage failures.
type InvalidImageError struct{ Reason string }

func (e *InvalidImageError) Error() string { return e.Reason }

// Import stores an original on disk and commits metadata and thumbnail bytes atomically.
func (s *Store) Import(projectID int, filename string, input io.Reader) (resultErr error) {
	if err := os.MkdirAll(s.PhotoStorageDirectory, 0700); err != nil {
		return err
	}
	stagingDirectory, err := os.MkdirTemp(s.PhotoStorageDirectory, ".import-")
	if err != nil {
		return err
	}
	defer func() {
		if stagingDirectory != "" {
			resultErr = errors.Join(resultErr, os.RemoveAll(stagingDirectory))
		}
	}()
	originalPath := filepath.Join(stagingDirectory, "original")
	originalFile, err := os.OpenFile(originalPath, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	digestHash := sha256.New()
	fileSize, copyErr := io.Copy(io.MultiWriter(originalFile, digestHash), io.LimitReader(input, MaxFileSize+1))
	if err := errors.Join(copyErr, originalFile.Close()); err != nil {
		return err
	}
	if fileSize > MaxFileSize {
		return &InvalidImageError{"File exceeds 100 MiB"}
	}
	sha256Digest := hex.EncodeToString(digestHash.Sum(nil))
	var digestAlreadyExists bool
	if err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM photos WHERE project_id=? AND hash=?)`, projectID, sha256Digest).Scan(&digestAlreadyExists); err != nil {
		return err
	}
	if digestAlreadyExists {
		return ErrDuplicate
	}
	originalFile, err = os.Open(originalPath)
	if err != nil {
		return err
	}
	decodedImage, imageFormat, decodeErr := image.Decode(originalFile)
	if err := originalFile.Close(); err != nil {
		return errors.Join(decodeErr, err)
	}
	if decodeErr != nil {
		return &InvalidImageError{"Invalid or unsupported image; use JPEG or PNG"}
	}
	if imageFormat != "jpeg" && imageFormat != "png" {
		return &InvalidImageError{"Use JPEG or PNG"}
	}
	extractedMetadata := readPhotoMetadata(originalPath, imageFormat)
	orientedPhoto := orientedImage{decodedImage, extractedMetadata.Orientation}
	width, height := orientedPhoto.Bounds().Dx(), orientedPhoto.Bounds().Dy()
	thumbnailWidth, thumbnailHeight := width, height
	if thumbnailWidth > 480 || thumbnailHeight > 480 {
		if thumbnailWidth >= thumbnailHeight {
			thumbnailHeight = max(1, thumbnailHeight*480/thumbnailWidth)
			thumbnailWidth = 480
		} else {
			thumbnailWidth = max(1, thumbnailWidth*480/thumbnailHeight)
			thumbnailHeight = 480
		}
	}
	// RGBA supports x/image's generic-source scaling path used by orientedImage.
	// NRGBA selects an RGBA64 fast path that cannot handle this wrapper.
	thumbnail := image.NewRGBA(image.Rect(0, 0, thumbnailWidth, thumbnailHeight))
	draw.ApproxBiLinear.Scale(thumbnail, thumbnail.Bounds(), orientedPhoto, orientedPhoto.Bounds(), draw.Src, nil)
	var encodedThumbnail bytes.Buffer
	if err := png.Encode(&encodedThumbnail, thumbnail); err != nil {
		return err
	}
	var keyBytes [16]byte
	if _, err := rand.Read(keyBytes[:]); err != nil {
		return err
	}
	storageKey := hex.EncodeToString(keyBytes[:])
	publishedDirectory := filepath.Join(s.PhotoStorageDirectory, storageKey)
	if err := os.Rename(stagingDirectory, publishedDirectory); err != nil {
		return err
	}
	stagingDirectory = publishedDirectory
	safeFilename := filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	// Decoding and filesystem work are finished before acquiring the database transaction.
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		// A committed or already rolled-back transaction needs no further cleanup.
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	insertResult, err := tx.Exec(`INSERT INTO photos(project_id,filename,storage_key,hash,format,size,width,height,orientation,captured,latitude,longitude) VALUES(?,?,?,?,?,?,?,?,?,nullif(?,''),?,?)`, projectID, safeFilename, storageKey, sha256Digest, imageFormat, fileSize, width, height, extractedMetadata.Orientation, extractedMetadata.Captured, extractedMetadata.Latitude, extractedMetadata.Longitude)
	if err != nil {
		var sqliteErr sqlite3.Error
		if errors.As(err, &sqliteErr) && sqliteErr.ExtendedCode == sqlite3.ErrConstraintUnique {
			return ErrDuplicate
		}
		return err
	}
	photoID, err := insertResult.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO photo_thumbnails(photo_id,content) VALUES(?,?)`, photoID, encodedThumbnail.Bytes()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	stagingDirectory = "" // Metadata now owns the published directory.
	return nil
}

// readPhotoMetadata reads camera capture time without substituting modification time or a timezone.
// Missing or malformed optional EXIF must not prevent a valid image from being imported.
func readPhotoMetadata(photoPath, imageFormat string) photoMetadata {
	extractedMetadata := photoMetadata{Orientation: 1}
	file, err := os.Open(photoPath)
	if err != nil {
		return extractedMetadata
	}
	defer file.Close()
	var input io.Reader = file
	if imageFormat == "png" {
		// PNG embeds raw TIFF EXIF in its eXIf chunk.
		pngData, err := io.ReadAll(file)
		if err != nil {
			return extractedMetadata
		}
		rawEXIF := pngExif(pngData)
		if rawEXIF == nil {
			return extractedMetadata
		}
		// goexif's raw-TIFF reader can omit sub-IFD bytes. A JPEG APP1 envelope
		// preserves the complete TIFF payload for the same parser used by JPEGs.
		if len(rawEXIF) > 65527 {
			return extractedMetadata
		}
		length := len(rawEXIF) + 8
		envelope := []byte{0xff, 0xd8, 0xff, 0xe1, byte(length >> 8), byte(length)}
		envelope = append(envelope, []byte("Exif\x00\x00")...)
		envelope = append(envelope, rawEXIF...)
		input = bytes.NewReader(envelope)
	}
	x, err := exif.Decode(input)
	if x == nil || (err != nil && exif.IsCriticalError(err)) {
		return extractedMetadata
	}
	if tag, err := x.Get(exif.Orientation); err == nil {
		if value, err := tag.Int(0); err == nil && value >= 1 && value <= 8 {
			extractedMetadata.Orientation = value
		}
	}
	if tag, err := x.Get(exif.DateTimeOriginal); err == nil {
		if value, err := tag.StringVal(); err == nil {
			if date, err := time.Parse("2006:01:02 15:04:05", strings.TrimRight(value, "\x00")); err == nil {
				extractedMetadata.Captured = date.Format("2006-01-02 15:04:05")
			}
		}
	}
	if lat, lon, err := x.LatLong(); err == nil && !math.IsNaN(lat) && !math.IsNaN(lon) && !math.IsInf(lat, 0) && !math.IsInf(lon, 0) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 {
		extractedMetadata.Latitude = sql.NullFloat64{Float64: lat, Valid: true}
		extractedMetadata.Longitude = sql.NullFloat64{Float64: lon, Valid: true}
	}
	return extractedMetadata
}

type photoMetadata struct {
	Orientation         int
	Captured            string
	Latitude, Longitude sql.NullFloat64
}
