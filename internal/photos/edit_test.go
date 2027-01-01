package photos

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// TestEditOrientationAndAlpha checks crop coordinates after both camera and user rotation.
func TestEditOrientationAndAlpha(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	source.SetNRGBA(2, 1, color.NRGBA{B: 200, A: 128})
	source.SetNRGBA(1, 1, color.NRGBA{R: 80, A: 255})
	// EXIF 6 and another clockwise turn map the bottom right source pixel to the top left.
	edited := applyEdit(orientedImage{source, 6}, Edit{
		Rotation: 1, CropW: 6667, CropH: 5000,
	})
	if got := edited.Bounds(); got != image.Rect(0, 0, 2, 1) {
		t.Fatalf("edited bounds = %v", got)
	}
	if got := color.NRGBAModel.Convert(edited.At(0, 0)); got != (color.NRGBA{B: 200, A: 128}) {
		t.Errorf("edited top-left = %#v", got)
	}
	if got := color.NRGBAModel.Convert(edited.At(1, 0)); got != (color.NRGBA{R: 80, A: 255}) {
		t.Errorf("edited top-right = %#v", got)
	}
}

// TestStoreEditAndReset checks visible dimensions, both render sizes, and untouched original bytes.
func TestStoreEditAndReset(t *testing.T) {
	store := newTestStore(t)
	demo, err := GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Import(1, demo[0].Name, bytes.NewReader(demo[0].Data)); err != nil {
		t.Fatal(err)
	}
	projectPhotos, err := store.List(1)
	if err != nil || len(projectPhotos) != 1 {
		t.Fatalf("list photo: %d, %v", len(projectPhotos), err)
	}
	photo := projectPhotos[0]
	original, err := store.FullResolution(1, photo.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit := Edit{Rotation: 1, CropW: 5000, CropH: 10000}
	if err := store.SaveEdit(2, photo.ID, edit); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("cross-project edit: %v", err)
	}
	if err := store.SaveEdit(1, photo.ID, Edit{}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("empty crop: %v", err)
	}
	if err := store.SaveEdit(1, photo.ID, edit); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(1, photo.ID)
	if err != nil || got.Width != 90 || got.Height != 240 || got.Captured != photo.Captured || got.SHA256Digest != photo.SHA256Digest {
		t.Fatalf("edited photo metadata: %+v, %v", got, err)
	}
	for _, output := range []struct {
		name          string
		read          func(int, int) ([]byte, error)
		width, height int
	}{
		{"thumbnail", store.Thumbnail, 90, 240},
		{"print image", store.FullResolution, 90, 240},
		{"original thumbnail", store.OriginalThumbnail, 240, 180},
	} {
		data, err := output.read(1, photo.ID)
		if err != nil {
			t.Fatal(err)
		}
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width != output.width || config.Height != output.height {
			t.Errorf("%s: %v, %v", output.name, config, err)
		}
	}
	thumbnail, err := store.Thumbnail(1, photo.ID)
	if err != nil {
		t.Fatal(err)
	}
	legacyRecipe := []byte(`{"Rotation":1,"CropX":0,"CropY":0,"CropW":5000,"CropH":10000,"Tone":{"Brightness":60}}`)
	if _, err := store.DB.Exec(`UPDATE photo_edits SET recipe=?,thumbnail=? WHERE photo_id=?`, legacyRecipe, []byte("old derivative"), photo.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Thumbnail(1, photo.ID); err != nil || !bytes.Equal(got, thumbnail) {
		t.Fatalf("legacy preview did not retain the geometry and drop the old color adjustments: %v", err)
	}
	if err := store.SaveEdit(1, photo.ID, DefaultEdit()); err != nil {
		t.Fatal(err)
	}
	reset, err := store.FullResolution(1, photo.ID)
	if err != nil || !bytes.Equal(reset, original) {
		t.Fatalf("reset did not recover exact original rendering: %v", err)
	}
}
