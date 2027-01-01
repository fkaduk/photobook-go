package photos

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
)

// CropScale is the number of units along each axis of the visibly rotated original.
const CropScale = 10_000

var ErrInvalidEdit = errors.New("invalid photo edit")
var ErrEditConflict = errors.New("photo edit changed while it was being saved")

// Edit is a recipe applied to the camera-oriented original, never to an earlier edited image.
// Rotation is in clockwise quarter turns. Crop coordinates refer to the image after rotation.
type Edit struct {
	Rotation                   int
	CropX, CropY, CropW, CropH int
}

// DefaultEdit leaves the image unchanged.
func DefaultEdit() Edit { return Edit{CropW: CropScale, CropH: CropScale} }

// Validate checks the supported rotation and crop before an edit can be rendered.
func (edit Edit) Validate() error {
	if edit.Rotation < 0 || edit.Rotation > 3 {
		return fmt.Errorf("%w: rotation must be between 0 and 3 quarter turns", ErrInvalidEdit)
	}
	if edit.CropX < 0 || edit.CropY < 0 || edit.CropW < 1 || edit.CropH < 1 ||
		edit.CropW > CropScale || edit.CropH > CropScale ||
		edit.CropX > CropScale-edit.CropW || edit.CropY > CropScale-edit.CropH {
		return fmt.Errorf("%w: crop must be inside the photo", ErrInvalidEdit)
	}
	return nil
}

// decodeEdit reads the saved recipe, using the untouched original when there is no record.
func decodeEdit(recipe []byte) (Edit, error) {
	if len(recipe) == 0 {
		return DefaultEdit(), nil
	}
	var edit Edit
	if err := json.Unmarshal(recipe, &edit); err != nil {
		return Edit{}, fmt.Errorf("decode saved photo edit: %w", err)
	}
	if err := edit.Validate(); err != nil {
		return Edit{}, fmt.Errorf("read saved photo edit: %w", err)
	}
	return edit, nil
}

// CurrentEdit returns the recipe for a project-owned photo.
func (s *Store) CurrentEdit(projectID, photoID int) (Edit, error) {
	photo, err := s.Get(projectID, photoID)
	if err != nil {
		return Edit{}, err
	}
	return decodeEdit(photo.editRecipe)
}

// openOrientedOriginal decodes a project-owned original and applies its EXIF orientation once.
func (s *Store) openOrientedOriginal(photo Photo) (image.Image, error) {
	file, err := os.Open(filepath.Join(s.PhotoStorageDirectory, photo.StorageKey, "original"))
	if err != nil {
		return nil, fmt.Errorf("open original photo: %w", err)
	}
	decoded, _, decodeErr := image.Decode(file)
	if err := errors.Join(decodeErr, file.Close()); err != nil {
		return nil, fmt.Errorf("read original photo: %w", err)
	}
	return orientedImage{decoded, photo.Orientation}, nil
}

// thumbnailPNG fits an image into the shared thumbnail box without upscaling it.
func thumbnailPNG(photo image.Image) ([]byte, error) {
	width, height := photo.Bounds().Dx(), photo.Bounds().Dy()
	thumbnailWidth, thumbnailHeight := width, height
	if width > 480 || height > 480 {
		if width >= height {
			thumbnailWidth, thumbnailHeight = 480, max(1, height*480/width)
		} else {
			thumbnailWidth, thumbnailHeight = max(1, width*480/height), 480
		}
	}
	// RGBA supports x/image's generic scaling path for the orientation and edit wrappers.
	thumbnail := image.NewRGBA(image.Rect(0, 0, thumbnailWidth, thumbnailHeight))
	draw.ApproxBiLinear.Scale(thumbnail, thumbnail.Bounds(), photo, photo.Bounds(), draw.Src, nil)
	var content bytes.Buffer
	if err := png.Encode(&content, thumbnail); err != nil {
		return nil, fmt.Errorf("encode photo thumbnail: %w", err)
	}
	return content.Bytes(), nil
}

// applyEdit rotates and crops in displayed coordinates without modifying pixels.
func applyEdit(original image.Image, edit Edit) image.Image {
	if edit == DefaultEdit() {
		return original
	}
	rotated := orientedImage{original, [4]int{1, 6, 3, 8}[edit.Rotation]}
	width, height := rotated.Bounds().Dx(), rotated.Bounds().Dy()
	left := min(width-1, (width*edit.CropX+CropScale/2)/CropScale)
	top := min(height-1, (height*edit.CropY+CropScale/2)/CropScale)
	right := max(left+1, (width*(edit.CropX+edit.CropW)+CropScale/2)/CropScale)
	bottom := max(top+1, (height*(edit.CropY+edit.CropH)+CropScale/2)/CropScale)
	return editedImage{rotated, image.Rect(left, top, right, bottom)}
}

type editedImage struct {
	image.Image
	crop image.Rectangle
}

// Bounds reports the edited dimensions from a zero origin.
func (edited editedImage) Bounds() image.Rectangle {
	return edited.crop.Sub(edited.crop.Min)
}

// At reads a crop-relative pixel without changing its original alpha.
func (edited editedImage) At(x, y int) color.Color {
	if x < 0 || y < 0 || x >= edited.crop.Dx() || y >= edited.crop.Dy() {
		return color.Transparent
	}
	return edited.Image.At(edited.crop.Min.X+x, edited.crop.Min.Y+y)
}

// SaveEdit updates one photo without rewriting the original or changing page membership.
func (s *Store) SaveEdit(projectID, photoID int, edit Edit) (resultErr error) {
	photo, err := s.Get(projectID, photoID)
	if err != nil {
		return err
	}
	if err := edit.Validate(); err != nil {
		return err
	}
	var recipe, thumbnail []byte
	var width, height int
	// Render before locking the database. A reset instead exposes the stored original thumbnail.
	if edit != DefaultEdit() {
		original, err := s.openOrientedOriginal(photo)
		if err != nil {
			return err
		}
		edited := applyEdit(original, edit)
		width, height = edited.Bounds().Dx(), edited.Bounds().Dy()
		thumbnail, err = thumbnailPNG(edited)
		if err != nil {
			return err
		}
		recipe, err = json.Marshal(edit)
		if err != nil {
			return err
		}
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	var current []byte
	err = tx.QueryRow(`SELECT e.recipe FROM photos p LEFT JOIN photo_edits e ON e.photo_id=p.id WHERE p.project_id=? AND p.id=?`, projectID, photoID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoRecord
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(current, photo.editRecipe) {
		return ErrEditConflict
	}
	if recipe == nil {
		_, err = tx.Exec(`DELETE FROM photo_edits WHERE photo_id=?`, photoID)
	} else {
		_, err = tx.Exec(`INSERT INTO photo_edits(photo_id,recipe,width,height,thumbnail) VALUES(?,?,?,?,?)
			ON CONFLICT(photo_id) DO UPDATE SET recipe=excluded.recipe,width=excluded.width,height=excluded.height,thumbnail=excluded.thumbnail`,
			photoID, recipe, width, height, thumbnail)
	}
	if err != nil {
		return fmt.Errorf("persist photo edit: %w", err)
	}
	return tx.Commit()
}
