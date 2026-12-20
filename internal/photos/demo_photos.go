package photos

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"time"

	imagedraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

type DemoPhoto struct {
	Name string
	Data []byte
}
type demoEvent struct {
	Name                string
	Captured            string
	Latitude, Longitude float64
}

// GenerateDemoPhotos generates 20 illustrated photos in varied aspect ratios, with real EXIF time and GPS tags.
// Beach/Picnic split by time, City/Harbor by location, and Mountain by capture date.
func GenerateDemoPhotos() ([]DemoPhoto, error) {
	events := []demoEvent{
		{"Beach", "2026-07-18 09:00:00", 50.822, -0.137},
		{"Picnic", "2026-07-18 14:00:00", 50.825, -0.140},
		{"City", "2026-07-19 10:00:00", 51.507, -0.128},
		{"Harbor", "2026-07-19 11:15:00", 50.800, -1.090},
		{"Mountain", "2026-07-20 08:00:00", 53.068, -4.076},
	}
	demoPhotos := make([]DemoPhoto, 0, 20)
	for eventIndex, event := range events {
		start, err := time.Parse("2006-01-02 15:04:05", event.Captured)
		if err != nil {
			return nil, err
		}
		for photoIndex := 0; photoIndex < 4; photoIndex++ {
			artwork := demoArtwork(eventIndex, photoIndex, event.Name)
			var encodedPNG bytes.Buffer
			if err := png.Encode(&encodedPNG, artwork); err != nil {
				return nil, err
			}
			captured := start.Add(time.Duration(photoIndex) * 12 * time.Minute)
			exifTIFF := demoExif(captured, event.Latitude+float64(photoIndex)*0.0001, event.Longitude)
			exifChunk := make([]byte, 12+len(exifTIFF))
			binary.BigEndian.PutUint32(exifChunk, uint32(len(exifTIFF)))
			copy(exifChunk[4:], "eXIf")
			copy(exifChunk[8:], exifTIFF)
			binary.BigEndian.PutUint32(exifChunk[8+len(exifTIFF):], crc32.ChecksumIEEE(exifChunk[4:8+len(exifTIFF)]))
			// PNG encoding starts with its signature and mandatory 25-byte IHDR chunk.
			pngData := encodedPNG.Bytes()
			pngWithEXIF := append([]byte{}, pngData[:33]...)
			pngWithEXIF = append(pngWithEXIF, exifChunk...)
			pngWithEXIF = append(pngWithEXIF, pngData[33:]...)
			demoPhotos = append(demoPhotos, DemoPhoto{fmt.Sprintf("%s-%02d.png", event.Name, photoIndex+1), pngWithEXIF})
		}
	}
	return demoPhotos, nil
}

// demoExif writes a little-endian TIFF containing orientation, capture time and GPS coordinates.
func demoExif(captured time.Time, latitude, longitude float64) []byte {
	raw := make([]byte, 190)
	order := binary.LittleEndian
	copy(raw, "II")
	order.PutUint16(raw[2:], 42)
	order.PutUint32(raw[4:], 8)
	order.PutUint16(raw[8:], 3)
	order.PutUint16(raw[10:], 0x0112)
	order.PutUint16(raw[12:], 3)
	order.PutUint32(raw[14:], 1)
	order.PutUint16(raw[18:], 1)
	order.PutUint16(raw[22:], 0x8769)
	order.PutUint16(raw[24:], 4)
	order.PutUint32(raw[26:], 1)
	order.PutUint32(raw[30:], 50)
	order.PutUint16(raw[34:], 0x8825)
	order.PutUint16(raw[36:], 4)
	order.PutUint32(raw[38:], 1)
	order.PutUint32(raw[42:], 68)
	order.PutUint16(raw[50:], 1)
	order.PutUint16(raw[52:], 0x9003)
	order.PutUint16(raw[54:], 2)
	order.PutUint32(raw[56:], 20)
	order.PutUint32(raw[60:], 122)
	order.PutUint16(raw[68:], 4)
	for i := 0; i < 4; i++ {
		offset := 70 + i*12
		order.PutUint16(raw[offset:], uint16(i+1))
		if i%2 == 0 {
			order.PutUint16(raw[offset+2:], 2)
			order.PutUint32(raw[offset+4:], 2)
		} else {
			order.PutUint16(raw[offset+2:], 5)
			order.PutUint32(raw[offset+4:], 3)
		}
	}
	raw[78] = 'N'
	if latitude < 0 {
		raw[78] = 'S'
	}
	raw[102] = 'E'
	if longitude < 0 {
		raw[102] = 'W'
	}
	order.PutUint32(raw[90:], 142)
	order.PutUint32(raw[114:], 166)
	copy(raw[122:], captured.Format("2006:01:02 15:04:05"))
	for i, value := range []float64{latitude, longitude} {
		value = math.Abs(value)
		degrees := math.Floor(value)
		minutes := math.Floor((value - degrees) * 60)
		seconds := ((value-degrees)*60 - minutes) * 60
		offset := 142 + i*24
		order.PutUint32(raw[offset:], uint32(degrees))
		order.PutUint32(raw[offset+4:], 1)
		order.PutUint32(raw[offset+8:], uint32(minutes))
		order.PutUint32(raw[offset+12:], 1)
		order.PutUint32(raw[offset+16:], uint32(math.Round(seconds*10_000)))
		order.PutUint32(raw[offset+20:], 10_000)
	}
	return raw
}

// demoArtwork draws related but distinct scenes using compact shapes and an event caption.
func demoArtwork(eventIndex, photoIndex int, eventName string) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 240, 180))
	sky := color.RGBA{125, 194, 229, 255}
	fillDemoRect(img, 0, 0, 240, 180, sky)
	fillDemoCircle(img, 185-photoIndex*18, 28+photoIndex*3, 14, color.RGBA{255, 219, 100, 255})
	shift := photoIndex * 9
	switch eventIndex {
	case 0: // Beach: sea, sand, umbrella and a sailboat.
		fillDemoRect(img, 0, 72, 240, 125, color.RGBA{36, 154, 181, 255})
		fillDemoRect(img, 0, 125, 240, 180, color.RGBA{232, 205, 146, 255})
		fillDemoRect(img, 43+shift, 112, 46+shift, 158, color.RGBA{107, 76, 49, 255})
		fillDemoTriangle(img, image.Pt(15+shift, 120), image.Pt(45+shift, 92), image.Pt(75+shift, 120), color.RGBA{222, 85, 76, 255})
		fillDemoTriangle(img, image.Pt(139-shift, 106), image.Pt(155-shift, 81), image.Pt(155-shift, 106), color.RGBA{247, 246, 229, 255})
		fillDemoRect(img, 128-shift, 109, 174-shift, 114, color.RGBA{79, 62, 55, 255})
	case 1: // Picnic: park trees, blanket and fruit.
		fillDemoRect(img, 0, 100, 240, 180, color.RGBA{86, 143, 75, 255})
		for _, x := range []int{30, 185} {
			fillDemoRect(img, x, 60, x+8, 125, color.RGBA{109, 75, 48, 255})
			fillDemoCircle(img, x+4, 61, 30, color.RGBA{45, 105, 65, 255})
		}
		fillDemoRect(img, 65+shift/2, 120, 160+shift/2, 156, color.RGBA{218, 103, 101, 255})
		for i := 0; i < 3; i++ {
			fillDemoCircle(img, 86+shift/2+i*24, 137, 7, color.RGBA{246, uint8(167 + i*25), 64, 255})
		}
	case 2: // City: varied buildings and a tram.
		for i := 0; i < 5; i++ {
			x := i * 49
			top := 55 + (i+photoIndex)%3*15
			fillDemoRect(img, x, top, x+43, 145, color.RGBA{uint8(115 + i*15), uint8(117 + i*8), uint8(143 + i*5), 255})
			for y := top + 10; y < 130; y += 20 {
				for dx := 8; dx < 36; dx += 15 {
					fillDemoRect(img, x+dx, y, x+dx+7, y+9, color.RGBA{232, 218, 153, 255})
				}
			}
		}
		fillDemoRect(img, 0, 145, 240, 180, color.RGBA{69, 76, 86, 255})
		fillDemoRect(img, 35+shift, 130, 115+shift, 158, color.RGBA{218, 81, 63, 255})
		for x := 42 + shift; x < 108+shift; x += 20 {
			fillDemoRect(img, x, 135, x+13, 146, sky)
		}
	case 3: // Harbor: dock, boats and cranes.
		fillDemoRect(img, 0, 95, 240, 180, color.RGBA{49, 124, 151, 255})
		fillDemoRect(img, 0, 139, 90, 153, color.RGBA{133, 96, 66, 255})
		fillDemoRect(img, 33, 53, 38, 143, color.RGBA{80, 87, 92, 255})
		fillDemoRect(img, 33, 53, 117, 58, color.RGBA{80, 87, 92, 255})
		fillDemoRect(img, 101-shift, 121, 174-shift, 134, color.RGBA{192, 74, 58, 255})
		fillDemoTriangle(img, image.Pt(115-shift, 116), image.Pt(142-shift, 75), image.Pt(142-shift, 116), color.RGBA{250, 245, 229, 255})
	case 4: // Mountain: overlapping peaks, snow and a tent.
		fillDemoTriangle(img, image.Pt(-20, 158), image.Pt(75+shift/2, 37), image.Pt(178, 158), color.RGBA{89, 118, 123, 255})
		fillDemoTriangle(img, image.Pt(75, 158), image.Pt(172-shift/2, 54), image.Pt(260, 158), color.RGBA{66, 96, 102, 255})
		fillDemoTriangle(img, image.Pt(54+shift/2, 66), image.Pt(75+shift/2, 37), image.Pt(97+shift/2, 67), color.RGBA{239, 245, 238, 255})
		fillDemoRect(img, 0, 148, 240, 180, color.RGBA{86, 130, 76, 255})
		fillDemoTriangle(img, image.Pt(135-shift, 163), image.Pt(157-shift, 128), image.Pt(180-shift, 163), color.RGBA{231, 155, 56, 255})
	}
	// Each event contains landscape, portrait, square and panoramic views.
	size := []image.Point{{240, 180}, {180, 240}, {200, 200}, {320, 160}}[photoIndex]
	crop := img.Bounds()
	if crop.Dx()*size.Y > crop.Dy()*size.X {
		width := crop.Dy() * size.X / size.Y
		crop.Min.X = (crop.Dx() - width) / 2
		crop.Max.X = crop.Min.X + width
	} else {
		height := crop.Dx() * size.Y / size.X
		crop.Min.Y = (crop.Dy() - height) / 2
		crop.Max.Y = crop.Min.Y + height
	}
	view := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
	imagedraw.ApproxBiLinear.Scale(view, view.Bounds(), img, crop, draw.Src, nil)
	// Add the caption after cropping so portrait views retain readable event labels.
	fillDemoRect(view, 0, size.Y-17, size.X, size.Y, color.RGBA{23, 34, 39, 255})
	text := font.Drawer{Dst: view, Src: image.NewUniform(color.White), Face: basicfont.Face7x13, Dot: fixed.P(8, size.Y-4)}
	text.DrawString(fmt.Sprintf("%s / photo %d", eventName, photoIndex+1))
	return view
}

// fillDemoRect paints a clipped solid rectangle.
func fillDemoRect(img *image.RGBA, x1, y1, x2, y2 int, c color.RGBA) {
	draw.Draw(img, image.Rect(x1, y1, x2, y2), image.NewUniform(c), image.Point{}, draw.Src)
}

// fillDemoCircle paints a solid circle for scene details.
func fillDemoCircle(img *image.RGBA, cx, cy, r int, c color.RGBA) {
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// fillDemoTriangle paints a solid triangle using signed edge tests.
func fillDemoTriangle(img *image.RGBA, a, b, c image.Point, fill color.RGBA) {
	edge := func(p, q, r image.Point) int { return (r.X-p.X)*(q.Y-p.Y) - (r.Y-p.Y)*(q.X-p.X) }
	for y := max(0, min(a.Y, b.Y, c.Y)); y <= min(179, max(a.Y, b.Y, c.Y)); y++ {
		for x := max(0, min(a.X, b.X, c.X)); x <= min(239, max(a.X, b.X, c.X)); x++ {
			p := image.Pt(x, y)
			e1, e2, e3 := edge(a, b, p), edge(b, c, p), edge(c, a, p)
			if (e1 >= 0 && e2 >= 0 && e3 >= 0) || (e1 <= 0 && e2 <= 0 && e3 <= 0) {
				img.SetRGBA(x, y, fill)
			}
		}
	}
}
