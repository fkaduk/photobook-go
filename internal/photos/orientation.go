package photos

import (
	"encoding/binary"
	"image"
	"image/color"
)

type orientedImage struct {
	image.Image
	orientation int
}

// Bounds reports dimensions after camera orientation is applied.
func (p orientedImage) Bounds() image.Rectangle {
	b := p.Image.Bounds()
	if p.orientation >= 5 {
		return image.Rect(0, 0, b.Dy(), b.Dx())
	}
	return image.Rect(0, 0, b.Dx(), b.Dy())
}

// At maps display coordinates back to original pixels, including mirrored EXIF orientations.
func (p orientedImage) At(x, y int) color.Color {
	b := p.Image.Bounds()
	w, h := b.Dx(), b.Dy()
	switch p.orientation {
	case 2:
		x = w - 1 - x
	case 3:
		x, y = w-1-x, h-1-y
	case 4:
		y = h - 1 - y
	case 5:
		x, y = y, x
	case 6:
		x, y = y, h-1-x
	case 7:
		x, y = w-1-y, h-1-x
	case 8:
		x, y = w-1-y, x
	}
	return p.Image.At(b.Min.X+x, b.Min.Y+y)
}

// pngExif extracts the optional eXIf chunk without trusting external chunk lengths.
func pngExif(data []byte) []byte {
	for offset := 8; offset+12 <= len(data); {
		size := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		if size > len(data)-offset-12 {
			return nil
		}
		if string(data[offset+4:offset+8]) == "eXIf" {
			return data[offset+8 : offset+8+size]
		}
		offset += size + 12
	}
	return nil
}
