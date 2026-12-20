package photos

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"photobook/internal/db"
)

// newTestStore creates a real project and isolated file storage.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Exec(`INSERT INTO projects(name,book_format_id) VALUES('Photos',1),('Other',1)`); err != nil {
		t.Fatal(err)
	}
	return &Store{DB: database, PhotoStorageDirectory: filepath.Join(t.TempDir(), "photos")}
}

// TestImportPersistence verifies metadata, deduplication, project ownership and deletion.
func TestImportPersistence(t *testing.T) {
	store := newTestStore(t)
	demoPhotos, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	// Import in reverse order to verify capture-date sorting rather than insertion order.
	for i := len(demoPhotos) - 1; i >= 0; i-- {
		if err := store.Import(1, demoPhotos[i].Name, bytes.NewReader(demoPhotos[i].Data)); err != nil {
			t.Fatal(err)
		}
	}
	projectPhotos, err := store.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(projectPhotos) != 20 || projectPhotos[0].Captured != "2026-07-18 09:00:00" || projectPhotos[19].Captured != "2026-07-20 08:36:00" || projectPhotos[0].Width != 240 || projectPhotos[0].Height != 180 {
		t.Fatalf("unexpected photos: %#v", projectPhotos)
	}
	if !projectPhotos[0].Latitude.Valid || !projectPhotos[0].Longitude.Valid || projectPhotos[0].Latitude.Float64 != 50.822 || projectPhotos[0].Longitude.Float64 != -0.137 {
		t.Fatalf("missing demo GPS: %#v", projectPhotos[0])
	}
	// Imported metadata retains the mixed orientations and aspect ratios of each event.
	if projectPhotos[1].Width >= projectPhotos[1].Height || projectPhotos[2].Width != projectPhotos[2].Height || projectPhotos[3].Width < 2*projectPhotos[3].Height {
		t.Fatalf("expected portrait, square and panoramic demo photos, got %#v", projectPhotos[1:4])
	}
	if err := store.Import(1, "copy.png", bytes.NewReader(demoPhotos[0].Data)); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected duplicate, got %v", err)
	}
	if err := store.Import(2, demoPhotos[0].Name, bytes.NewReader(demoPhotos[0].Data)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(2, projectPhotos[0].ID); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("cross-project read: %v", err)
	}
	if err := store.SetFlag(1, projectPhotos[0].ID, "favorite", true); err != nil {
		t.Fatal(err)
	}
	if err := store.SetFlag(1, projectPhotos[0].ID, "excluded", true); err != nil {
		t.Fatal(err)
	}
	photo, err := store.Get(1, projectPhotos[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !photo.Favorite || !photo.Excluded {
		t.Fatal("flags not persisted")
	}
	if err := store.SetFlag(1, photo.ID, "excluded", false); err != nil {
		t.Fatal(err)
	}
	thumbnail, err := store.Thumbnail(1, photo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(thumbnail)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Thumbnail(2, photo.ID); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("cross-project thumbnail read: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(store.PhotoStorageDirectory, photo.StorageKey))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "original" {
		t.Fatalf("expected only the original on disk, got %v", entries)
	}
	if err := store.Remove(1, photo.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.PhotoStorageDirectory, photo.StorageKey)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("files not removed: %v", err)
	}
	if _, err := store.Get(1, photo.ID); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("metadata not removed: %v", err)
	}
	var count int
	if err := store.DB.QueryRow(`SELECT count(*) FROM photo_thumbnails WHERE photo_id=?`, photo.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("thumbnail did not cascade on deletion")
	}
}

// TestImportFailureCleanup verifies rejected and uncommitted images leave no stored files.
func TestImportFailureCleanup(t *testing.T) {
	if MaxFileSize != 100<<20 {
		t.Fatalf("MaxFileSize = %d; want 100 MiB", MaxFileSize)
	}
	store := newTestStore(t)
	for _, input := range []string{"not an image", strings.Repeat("x", MaxFileSize+1)} {
		var invalid *InvalidImageError
		if err := store.Import(1, "bad.jpg", strings.NewReader(input)); !errors.As(err, &invalid) {
			t.Fatalf("expected file rejection, got %v", err)
		}
	}
	demoPhotos, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Import(999, "missing-project.png", bytes.NewReader(demoPhotos[0].Data)); err == nil {
		t.Fatal("expected foreign-key failure")
	}
	entries, err := os.ReadDir(store.PhotoStorageDirectory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("leftover files: %v", entries)
	}
}

// TestHasIncludedPhotos requires an assignment-eligible photo in the requested project.
func TestHasIncludedPhotos(t *testing.T) {
	store := newTestStore(t)
	hasPhotos, err := store.HasIncludedPhotos(1)
	if err != nil {
		t.Fatal(err)
	}
	if hasPhotos {
		t.Fatal("empty project reported imported photos")
	}
	demos, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Import(1, demos[0].Name, bytes.NewReader(demos[0].Data)); err != nil {
		t.Fatal(err)
	}
	hasPhotos, err = store.HasIncludedPhotos(1)
	if err != nil || !hasPhotos {
		t.Fatalf("imported project: hasPhotos=%t, err=%v", hasPhotos, err)
	}
	hasPhotos, err = store.HasIncludedPhotos(2)
	if err != nil || hasPhotos {
		t.Fatalf("other project: hasPhotos=%t, err=%v", hasPhotos, err)
	}
	projectPhotos, err := store.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetFlag(1, projectPhotos[0].ID, "excluded", true); err != nil {
		t.Fatal(err)
	}
	hasPhotos, err = store.HasIncludedPhotos(1)
	if err != nil || hasPhotos {
		t.Fatalf("excluded-only project: hasPhotos=%t, err=%v", hasPhotos, err)
	}
}

// TestAllOrientations verifies rotated and mirrored pixel placement without extra full-size copies.
func TestAllOrientations(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 2; x++ {
			source.SetNRGBA(x, y, color.NRGBA{R: uint8(y*2 + x + 1), A: 255})
		}
	}
	expected := [][]uint8{{1, 2, 3, 4, 5, 6}, {2, 1, 4, 3, 6, 5}, {6, 5, 4, 3, 2, 1}, {5, 6, 3, 4, 1, 2}, {1, 3, 5, 2, 4, 6}, {5, 3, 1, 6, 4, 2}, {6, 4, 2, 5, 3, 1}, {2, 4, 6, 1, 3, 5}}
	for i, want := range expected {
		photo := orientedImage{source, i + 1}
		got := []uint8{}
		for y := 0; y < photo.Bounds().Dy(); y++ {
			for x := 0; x < photo.Bounds().Dx(); x++ {
				got = append(got, color.NRGBAModel.Convert(photo.At(x, y)).(color.NRGBA).R)
			}
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("orientation %d: got %v want %v", i+1, got, want)
		}
	}
}

// TestJPEGMetadataAndUnknownDates verifies real JPEG decoding and optional EXIF behavior.
func TestJPEGMetadataAndUnknownDates(t *testing.T) {
	store := newTestStore(t)
	var buffer bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	if err := jpeg.Encode(&buffer, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Import(1, "plain.jpg", bytes.NewReader(buffer.Bytes())); err != nil {
		t.Fatal(err)
	}
	demoPhotos, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	rawEXIF := pngExif(demoPhotos[0].Data)
	// Insert a JPEG APP1 segment containing the same capture-date fixture as the PNG.
	length := len(rawEXIF) + 8
	app1 := []byte{0xff, 0xe1, byte(length >> 8), byte(length)}
	app1 = append(app1, []byte("Exif\x00\x00")...)
	app1 = append(app1, rawEXIF...)
	jpegWithEXIF := append([]byte{}, buffer.Bytes()[:2]...)
	jpegWithEXIF = append(jpegWithEXIF, app1...)
	jpegWithEXIF = append(jpegWithEXIF, buffer.Bytes()[2:]...)
	if err := store.Import(1, "dated.jpg", bytes.NewReader(jpegWithEXIF)); err != nil {
		t.Fatal(err)
	}
	projectPhotos, err := store.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(projectPhotos) != 2 || projectPhotos[0].Captured != "2026-07-18 09:00:00" || projectPhotos[1].Captured != "" || projectPhotos[0].Format != "jpeg" {
		t.Fatalf("unexpected JPEG metadata: %#v", projectPhotos)
	}
}

// TestRemoveRestoresFilesOnDatabaseFailure verifies failed deletion preserves the original photo.
func TestRemoveRestoresFilesOnDatabaseFailure(t *testing.T) {
	store := newTestStore(t)
	demoPhotos, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Import(1, demoPhotos[0].Name, bytes.NewReader(demoPhotos[0].Data)); err != nil {
		t.Fatal(err)
	}
	projectPhotos, err := store.List(1)
	if err != nil {
		t.Fatal(err)
	}
	photo := projectPhotos[0]
	if _, err := store.DB.Exec(`CREATE TRIGGER fail_delete BEFORE DELETE ON photos BEGIN SELECT RAISE(ABORT,'test deletion failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(1, photo.ID); err == nil {
		t.Fatal("expected database failure")
	}
	if _, err := store.Get(1, photo.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store.PhotoStorageDirectory, photo.StorageKey, "original")); err != nil {
		t.Fatalf("files not restored: %v", err)
	}
	if _, err := store.Thumbnail(1, photo.ID); err != nil {
		t.Fatalf("thumbnail lost after failed deletion: %v", err)
	}
}

// TestDownscaledThumbnailPixels verifies actual color and transparency, not just PNG validity.
func TestDownscaledThumbnailPixels(t *testing.T) {
	for _, format := range []string{"jpeg", "png"} {
		t.Run(format, func(t *testing.T) {
			store := newTestStore(t)
			source := image.NewNRGBA(image.Rect(0, 0, 600, 800))
			alpha := uint8(255)
			if format == "png" {
				alpha = 128
			}
			draw.Draw(source, source.Bounds(), image.NewUniform(color.NRGBA{R: 220, G: 80, B: 30, A: alpha}), image.Point{}, draw.Src)
			var encoded bytes.Buffer
			var err error
			if format == "jpeg" {
				err = jpeg.Encode(&encoded, source, nil)
			} else {
				err = png.Encode(&encoded, source)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Import(1, "large."+format, &encoded); err != nil {
				t.Fatal(err)
			}
			projectPhotos, err := store.List(1)
			if err != nil {
				t.Fatal(err)
			}
			thumbnailData, err := store.Thumbnail(1, projectPhotos[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			thumbnail, err := png.Decode(bytes.NewReader(thumbnailData))
			if err != nil {
				t.Fatal(err)
			}
			if thumbnail.Bounds().Dx() != 360 || thumbnail.Bounds().Dy() != 480 {
				t.Fatalf("unexpected thumbnail dimensions: %v", thumbnail.Bounds())
			}
			pixel := color.NRGBAModel.Convert(thumbnail.At(180, 240)).(color.NRGBA)
			if pixel.R < 210 || pixel.G < 70 || pixel.B < 20 || pixel.A != alpha {
				t.Fatalf("thumbnail lost image pixels: %#v", pixel)
			}
		})
	}
}

// TestThumbnailInsertFailureRollsBack verifies preview failure cannot leave metadata or originals behind.
func TestThumbnailInsertFailureRollsBack(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.DB.Exec(`CREATE TRIGGER fail_thumbnail BEFORE INSERT ON photo_thumbnails BEGIN SELECT RAISE(ABORT,'test thumbnail failure'); END`); err != nil {
		t.Fatal(err)
	}
	demoPhotos, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Import(1, demoPhotos[0].Name, bytes.NewReader(demoPhotos[0].Data)); err == nil {
		t.Fatal("expected thumbnail insertion failure")
	}
	projectPhotos, err := store.List(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(projectPhotos) != 0 {
		t.Fatalf("uncommitted photo remained: %#v", projectPhotos)
	}
	var count int
	if err := store.DB.QueryRow(`SELECT count(*) FROM photo_thumbnails`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("uncommitted thumbnail remained")
	}
	entries, err := os.ReadDir(store.PhotoStorageDirectory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("uncommitted originals remained: %v", entries)
	}
}

// TestPhotoGPSConstraints verifies optional coordinates are paired and valid, including zero coordinates.
func TestPhotoGPSConstraints(t *testing.T) {
	store := newTestStore(t)
	var triggers int
	if err := store.DB.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='trigger'`).Scan(&triggers); err != nil {
		t.Fatal(err)
	}
	if triggers != 0 {
		t.Fatal("application schema unexpectedly contains triggers")
	}
	demoPhotos, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Import(1, demoPhotos[0].Name, bytes.NewReader(demoPhotos[0].Data)); err != nil {
		t.Fatal(err)
	}
	for _, coordinates := range []string{"100,0", "0,181", "NULL,0", "0,NULL"} {
		if _, err := store.DB.Exec(`UPDATE photos SET (latitude,longitude)=(` + coordinates + `) WHERE id=1`); err == nil {
			t.Fatalf("accepted invalid GPS pair %s", coordinates)
		}
	}
	if _, err := store.DB.Exec(`UPDATE photos SET latitude=0,longitude=0 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	photo, err := store.Get(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !photo.Latitude.Valid || !photo.Longitude.Valid || photo.Latitude.Float64 != 0 || photo.Longitude.Float64 != 0 {
		t.Fatal("zero coordinates confused with missing GPS")
	}
	if _, err := store.DB.Exec(`UPDATE photos SET latitude=NULL,longitude=NULL WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	photo, err = store.Get(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if photo.Latitude.Valid || photo.Longitude.Valid {
		t.Fatal("missing GPS not stored as NULL")
	}
}
