package printing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"photobook/internal/covers"
	"photobook/internal/layouts"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

type TypstRenderer struct {
	executable string
}

// BookPage contains one page's physical geometry and full-resolution image assets.
type BookPage struct {
	Candidate layouts.Candidate
	Images    map[int][]byte
}

// BookCover contains the variable artwork for one wraparound cover.
type BookCover struct {
	SpineWidthMM float64
	FrontImage   []byte
	Title        string
	Style        string
	TitleFont    string
	Reveal       covers.RevealLayout
}

// RenderLayout compiles physical geometry with oriented preview images through Typst.
// Preview images are raster assets; Typst owns every visible position and dimension.
func (r *TypstRenderer) RenderLayout(ctx context.Context, format BookFormat, candidate layouts.Candidate, images map[int][]byte) (svg []byte, resultErr error) {
	return r.render(ctx, format, []BookPage{{Candidate: candidate, Images: images}}, "svg", false, 10*time.Second)
}

// RenderBook compiles all interior pages into one print-sized PDF.
func (r *TypstRenderer) RenderBook(ctx context.Context, format BookFormat, pages []BookPage) (pdf []byte, resultErr error) {
	return r.render(ctx, format, pages, "pdf", true, 2*time.Minute)
}

// RenderCoverPreview compiles a wraparound cover with trim, fold, and safe-area guides.
func (r *TypstRenderer) RenderCoverPreview(ctx context.Context, format BookFormat, cover BookCover) ([]byte, error) {
	source, err := coverSource(format, cover, true)
	if err != nil {
		return nil, err
	}
	return r.compile(ctx, source, coverAssets(cover), "svg", 10*time.Second)
}

// RenderCover compiles a clean, print-sized wraparound cover PDF.
func (r *TypstRenderer) RenderCover(ctx context.Context, format BookFormat, cover BookCover) ([]byte, error) {
	source, err := coverSource(format, cover, false)
	if err != nil {
		return nil, err
	}
	return r.compile(ctx, source, coverAssets(cover), "pdf", 2*time.Minute)
}

// coverAssets supplies the bundled cover typefaces and selected photo to Typst.
func coverAssets(cover BookCover) map[string][]byte {
	assets := map[string][]byte{
		"Go-Regular.ttf":     goregular.TTF,
		"Go-Medium.ttf":      gomedium.TTF,
		"Go-Bold.ttf":        gobold.TTF,
		"GoMono-Regular.ttf": gomono.TTF,
	}
	if len(cover.FrontImage) > 0 {
		assets["front.png"] = cover.FrontImage
	}
	return assets
}

// titleFontFace maps a stored font name to the family and weight available to Typst.
func titleFontFace(font string) (family, weight string) {
	switch font {
	case covers.FontGoMono:
		return "Go Mono", "regular"
	case covers.FontGoRegular:
		return "Go", "regular"
	case covers.FontGoMedium:
		return "Go", "medium"
	default:
		return "Go", "bold"
	}
}

// render builds one Typst document so preview and export geometry stay identical.
func (r *TypstRenderer) render(ctx context.Context, format BookFormat, pages []BookPage, outputFormat string, includeBleed bool, timeout time.Duration) (output []byte, resultErr error) {
	source, assets := bookSource(format, pages, includeBleed)
	return r.compile(ctx, source, assets, outputFormat, timeout)
}

func bookSource(format BookFormat, pages []BookPage, includeBleed bool) (string, map[string][]byte) {
	parameters := format.ResolvedParameters().Content
	pageWidthMM := parameters.WidthMM
	pageHeightMM := parameters.HeightMM
	if includeBleed {
		pageWidthMM += parameters.Bleed.Inside + parameters.Bleed.Outside
		pageHeightMM += parameters.Bleed.Top + parameters.Bleed.Bottom
	}
	var source strings.Builder
	assets := map[string][]byte{}
	fmt.Fprintf(&source, "#set page(width: %.6fmm, height: %.6fmm, margin: 0mm, fill: rgb(%s))\n", pageWidthMM, pageHeightMM, strconv.Quote(pageBackground))
	for pageIndex, page := range pages {
		contentXMM := 0.0
		contentYMM := 0.0
		if includeBleed {
			contentYMM = parameters.Bleed.Top
			contentXMM = parameters.Bleed.Inside
			if pageIndex%2 == 1 {
				contentXMM = parameters.Bleed.Outside
			}
		}
		for _, placement := range page.Candidate.Placements {
			filename := fmt.Sprintf("page-%d-photo-%d.png", pageIndex, placement.PhotoID)
			assets[filename] = page.Images[placement.PhotoID]
			fmt.Fprintf(&source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#image(%s, width: %.6fmm, height: %.6fmm, fit: \"contain\")]\n", contentXMM+placement.XMM, contentYMM+placement.YMM, strconv.Quote(filename), placement.WidthMM, placement.HeightMM)
		}
		// Empty pages need content so Typst emits exactly one page.
		source.WriteString("#place(top + left)[#box(width: 0pt, height: 0pt)]\n")
		if pageIndex+1 < len(pages) {
			source.WriteString("#pagebreak()\n")
		}
	}
	return source.String(), assets
}

// compile runs Typst in an isolated workspace containing only trusted generated assets.
func (r *TypstRenderer) compile(ctx context.Context, source string, assets map[string][]byte, outputFormat string, timeout time.Duration) (output []byte, resultErr error) {
	// Snap-packaged Typst has a private /tmp. A workspace beneath the current
	// directory is visible to both processes and is always removed after compilation.
	directory, err := os.MkdirTemp(".", "typst-layout-")
	if err != nil {
		return nil, err
	}
	defer func() { resultErr = errors.Join(resultErr, os.RemoveAll(directory)) }()
	absoluteDirectory, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	directory = absoluteDirectory
	for filename, content := range assets {
		if err := os.WriteFile(filepath.Join(directory, filename), content, 0600); err != nil {
			return nil, err
		}
	}
	compileCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(compileCtx, r.executable, "compile", "--root", directory, "--font-path", directory, "--format", outputFormat, "-", "-")
	command.Dir = directory
	command.Stdin = strings.NewReader(source)
	var stderr strings.Builder
	command.Stderr = &stderr
	output, err = command.Output()
	if err != nil {
		if compileCtx.Err() != nil {
			return nil, fmt.Errorf("render Typst %s timed out: %w", outputFormat, compileCtx.Err())
		}
		return nil, fmt.Errorf("render Typst %s: %w: %s", outputFormat, err, strings.TrimSpace(stderr.String()))
	}
	return output, nil
}

const pageBackground = "#292e33"
const photoRevealTitleHeightRatio = 0.24

// PhotoRevealTitleYRange returns the safe vertical range for the title box as panel-height ratios.
func PhotoRevealTitleYRange(format BookFormat) (minimum, maximum float64, ok bool) {
	cover := format.ResolvedParameters().Cover
	panelHeightMM := cover.PanelHeightMM
	if !finitePositive(panelHeightMM) {
		return 0, 0, false
	}
	minimum = cover.Safe.Top / panelHeightMM
	maximum = 1 - minimum - photoRevealTitleHeightRatio
	if maximum < minimum {
		return 0, 0, false
	}
	return minimum, maximum, true
}

// SpineTitleVisible reports whether the fixed spine typography can fit safely.
func SpineTitleVisible(title string, format BookFormat, spineWidthMM float64) bool {
	cover := format.ResolvedParameters().Cover
	if title == "" || spineWidthMM < 5 || cover.PanelHeightMM <= cover.Safe.Top+cover.Safe.Bottom {
		return false
	}
	// Seven-point text remains legible in print; this conservative estimate avoids clipping.
	textSizePT := cover.Spine.MaxTextHeightMM * 72 / 25.4
	if textSizePT == 0 {
		textSizePT = 7
	}
	availablePoints := (cover.PanelHeightMM - cover.Safe.Top - cover.Safe.Bottom) * 72 / 25.4
	return float64(len([]rune(title)))*textSizePT*0.75 <= availablePoints
}

// coverSource builds identical cover artwork for guided previews and clean exports.
func coverSource(format BookFormat, cover BookCover, guides bool) (string, error) {
	parameters := format.ResolvedParameters().Cover
	if !finitePositive(parameters.PanelWidthMM) || !finitePositive(parameters.PanelHeightMM) {
		return "", errors.New("render cover: panel dimensions must be finite and positive")
	}
	if parameters.Spine.WidthMM > 0 {
		cover.SpineWidthMM = parameters.Spine.WidthMM
	}
	if !finitePositive(cover.SpineWidthMM) || cover.SpineWidthMM > 100 {
		return "", errors.New("render cover: spine width must be between 0 and 100 mm")
	}
	innerSafeMM := max(parameters.Safe.Inside, parameters.HingeWidthMM)
	if parameters.PanelWidthMM <= parameters.Safe.Outside+innerSafeMM || parameters.PanelHeightMM <= parameters.Safe.Top+parameters.Safe.Bottom {
		return "", errors.New("render cover: panels are too small for safe margins")
	}
	style := cover.Style
	if style == "" {
		style = covers.StyleDefault
	}
	if !covers.ValidStyle(style) {
		return "", fmt.Errorf("render cover: unknown style %q", style)
	}
	titleFont := cover.TitleFont
	if titleFont == "" {
		titleFont = covers.FontGoBold
	}
	if !covers.ValidFont(titleFont) {
		return "", fmt.Errorf("render cover: unknown title font %q", titleFont)
	}
	fontFamily, fontWeight := titleFontFace(titleFont)
	if style == covers.StylePhotoReveal {
		if len(cover.FrontImage) == 0 || cover.Title == "" {
			return "", errors.New("render cover: photo reveal requires a photo and title")
		}
		if err := validateRevealLayout(format, cover.Reveal); err != nil {
			return "", err
		}
	}

	pageWidthMM := parameters.Bleed.Inside + 2*parameters.PanelWidthMM + cover.SpineWidthMM + parameters.Bleed.Outside
	pageHeightMM := parameters.Bleed.Top + parameters.PanelHeightMM + parameters.Bleed.Bottom
	spineXMM := parameters.Bleed.Inside + parameters.PanelWidthMM
	frontXMM := spineXMM + cover.SpineWidthMM

	var source strings.Builder
	fmt.Fprintf(&source, "#set page(width: %.6fmm, height: %.6fmm, margin: 0mm, fill: rgb(%s))\n", pageWidthMM, pageHeightMM, strconv.Quote(pageBackground))
	if style == covers.StylePhotoReveal {
		writePhotoRevealFront(&source, format, frontXMM, cover, fontFamily, fontWeight)
	} else {
		writeDefaultCoverFront(&source, format, frontXMM, cover, fontFamily, fontWeight)
	}
	if SpineTitleVisible(cover.Title, format, cover.SpineWidthMM) {
		textSizePT := parameters.Spine.MaxTextHeightMM * 72 / 25.4
		if textSizePT == 0 {
			textSizePT = 7
		}
		fmt.Fprintf(&source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#box(width: %.6fmm, height: %.6fmm, clip: true)[#align(center + horizon)[#rotate(90deg, reflow: false)[#text(font: %s, fill: white, size: %.3fpt, weight: %s, %s)]]]]\n", spineXMM, parameters.Bleed.Top+parameters.Safe.Top, cover.SpineWidthMM, parameters.PanelHeightMM-parameters.Safe.Top-parameters.Safe.Bottom, strconv.Quote(fontFamily), textSizePT, strconv.Quote(fontWeight), strconv.Quote(cover.Title))
	}
	if guides {
		trimWidthMM := 2*parameters.PanelWidthMM + cover.SpineWidthMM
		fmt.Fprintf(&source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#rect(width: %.6fmm, height: %.6fmm, stroke: (paint: rgb(\"#45d7ff\"), thickness: 0.35pt))]\n", parameters.Bleed.Inside, parameters.Bleed.Top, trimWidthMM, parameters.PanelHeightMM)
		folds := []float64{spineXMM, frontXMM}
		if parameters.HingeWidthMM > 0 {
			folds = []float64{spineXMM - parameters.HingeWidthMM, spineXMM, frontXMM, frontXMM + parameters.HingeWidthMM}
		}
		for _, foldXMM := range folds {
			fmt.Fprintf(&source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#line(length: %.6fmm, angle: 90deg, stroke: (paint: rgb(\"#ff62c0\"), thickness: 0.35pt, dash: \"dashed\"))]\n", foldXMM, parameters.Bleed.Top, parameters.PanelHeightMM)
		}
		safeWidthMM := parameters.PanelWidthMM - parameters.Safe.Outside - innerSafeMM
		safeHeightMM := parameters.PanelHeightMM - parameters.Safe.Top - parameters.Safe.Bottom
		fmt.Fprintf(&source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#rect(width: %.6fmm, height: %.6fmm, stroke: (paint: rgb(\"#f0c75e\"), thickness: 0.35pt, dash: \"dashed\"))]\n", parameters.Bleed.Inside+parameters.Safe.Outside, parameters.Bleed.Top+parameters.Safe.Top, safeWidthMM, safeHeightMM)
		fmt.Fprintf(&source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#rect(width: %.6fmm, height: %.6fmm, stroke: (paint: rgb(\"#f0c75e\"), thickness: 0.35pt, dash: \"dashed\"))]\n", frontXMM+innerSafeMM, parameters.Bleed.Top+parameters.Safe.Top, safeWidthMM, safeHeightMM)
		if parameters.Barcode != nil {
			barcode := parameters.Barcode
			fmt.Fprintf(&source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#rect(width: %.6fmm, height: %.6fmm, stroke: (paint: rgb(\"#ff9f43\"), thickness: 0.35pt, dash: \"dotted\"))]\n", parameters.Bleed.Inside+barcode.LeftMM, parameters.Bleed.Top+barcode.TopMM, barcode.WidthMM, barcode.HeightMM)
		}
	}
	source.WriteString("#place(top + left)[#box(width: 0pt, height: 0pt)]\n")
	return source.String(), nil
}

// validateRevealLayout rejects geometry that would clip the title or extend the fade past the panel.
func validateRevealLayout(format BookFormat, reveal covers.RevealLayout) error {
	if !finitePositive(reveal.TitleYRatio) || (math.IsNaN(reveal.FadeStartRatio) || math.IsInf(reveal.FadeStartRatio, 0)) || !finitePositive(reveal.FadeLengthRatio) || !finitePositive(reveal.TitleSizePT) {
		return errors.New("render cover: photo reveal settings must be finite, and title position, softness, and size must be positive")
	}
	minimum, maximum, ok := PhotoRevealTitleYRange(format)
	if !ok {
		return errors.New("render cover: panel is too short for the photo reveal title")
	}
	if reveal.TitleYRatio < minimum || reveal.TitleYRatio > maximum {
		return fmt.Errorf("render cover: title position %.3f is outside %.3f to %.3f", reveal.TitleYRatio, minimum, maximum)
	}
	if reveal.FadeStartRatio < covers.MinFadeStartRatio || reveal.FadeStartRatio > covers.MaxFadeStartRatio {
		return fmt.Errorf("render cover: fade start %.3f is outside %.2f to %.2f", reveal.FadeStartRatio, covers.MinFadeStartRatio, covers.MaxFadeStartRatio)
	}
	if reveal.FadeLengthRatio < covers.MinFadeLengthRatio || reveal.FadeLengthRatio > covers.MaxFadeLengthRatio {
		return fmt.Errorf("render cover: fade length %.3f is outside %.2f to %.2f", reveal.FadeLengthRatio, covers.MinFadeLengthRatio, covers.MaxFadeLengthRatio)
	}
	if reveal.TitleSizePT < covers.MinTitleSizePT || reveal.TitleSizePT > covers.MaxTitleSizePT {
		return fmt.Errorf("render cover: title size %.1f is outside %d to %d pt", reveal.TitleSizePT, covers.MinTitleSizePT, covers.MaxTitleSizePT)
	}
	if reveal.FadeStartRatio+reveal.FadeLengthRatio > 1 {
		return errors.New("render cover: fade start and length extend past the panel")
	}
	return nil
}

func writeDefaultCoverFront(source *strings.Builder, format BookFormat, frontXMM float64, cover BookCover, fontFamily, fontWeight string) {
	parameters := format.ResolvedParameters().Cover
	innerSafeMM := max(parameters.Safe.Inside, parameters.HingeWidthMM)
	frontContentXMM := frontXMM + innerSafeMM
	frontContentWidthMM := parameters.PanelWidthMM - innerSafeMM - parameters.Safe.Outside
	titleBandHeightMM := 0.0
	if cover.Title != "" {
		titleBandHeightMM = 28
	}
	photoHeightMM := parameters.PanelHeightMM - parameters.Safe.Top - parameters.Safe.Bottom - titleBandHeightMM
	frontTitleSize := max(10.0, 20.0-float64(len([]rune(cover.Title)))/12)
	if len(cover.FrontImage) > 0 && photoHeightMM > 0 {
		fmt.Fprintf(source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#image(\"front.png\", width: %.6fmm, height: %.6fmm, fit: \"contain\")]\n", frontContentXMM, parameters.Bleed.Top+parameters.Safe.Top, frontContentWidthMM, photoHeightMM)
	}
	if cover.Title != "" {
		titleYMM := parameters.Bleed.Top + parameters.PanelHeightMM - parameters.Safe.Bottom - titleBandHeightMM
		fmt.Fprintf(source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#box(width: %.6fmm, height: %.6fmm)[#align(center + horizon)[#text(font: %s, fill: white, size: %.3fpt, weight: %s, %s)]]]\n", frontContentXMM, titleYMM, frontContentWidthMM, titleBandHeightMM, strconv.Quote(fontFamily), frontTitleSize, strconv.Quote(fontWeight), strconv.Quote(cover.Title))
	}
}

func writePhotoRevealFront(source *strings.Builder, format BookFormat, frontXMM float64, cover BookCover, fontFamily, fontWeight string) {
	parameters := format.ResolvedParameters().Cover
	innerSafeMM := max(parameters.Safe.Inside, parameters.HingeWidthMM)
	titleXMM := innerSafeMM
	titleYMM := parameters.PanelHeightMM * cover.Reveal.TitleYRatio
	titleWidthMM := parameters.PanelWidthMM - innerSafeMM - parameters.Safe.Outside
	titleHeightMM := parameters.PanelHeightMM * photoRevealTitleHeightRatio
	fadeAnchorMM := parameters.PanelHeightMM * math.Abs(cover.Reveal.FadeStartRatio)
	fadeHeightMM := parameters.PanelHeightMM * cover.Reveal.FadeLengthRatio
	fadeYMM := fadeAnchorMM
	charcoalYMM, charcoalHeightMM := fadeYMM+fadeHeightMM, parameters.PanelHeightMM-fadeYMM-fadeHeightMM
	photoStop := fmt.Sprintf("rgb(%s).transparentize(100%%)", strconv.Quote(pageBackground))
	charcoalStop := fmt.Sprintf("rgb(%s)", strconv.Quote(pageBackground))
	firstStop, lastStop := photoStop, charcoalStop
	if cover.Reveal.FadeStartRatio < 0 {
		// The panel clips the gradient if softness extends above the top edge.
		fadeYMM = fadeAnchorMM - fadeHeightMM
		charcoalYMM, charcoalHeightMM = 0, fadeYMM
		firstStop, lastStop = charcoalStop, photoStop
	}

	fmt.Fprintf(source, "#place(top + left, dx: %.6fmm, dy: %.6fmm)[#box(width: %.6fmm, height: %.6fmm, clip: true)[\n", frontXMM, parameters.Bleed.Top, parameters.PanelWidthMM, parameters.PanelHeightMM)
	fmt.Fprintf(source, "#place(top + left)[#image(\"front.png\", width: %.6fmm, height: %.6fmm, fit: \"contain\")]\n", parameters.PanelWidthMM, parameters.PanelHeightMM)
	fmt.Fprintf(source, "#place(top + left, dy: %.6fmm)[#rect(width: %.6fmm, height: %.6fmm, fill: gradient.linear(%s, %s, angle: 90deg))]\n", fadeYMM, parameters.PanelWidthMM, fadeHeightMM, firstStop, lastStop)
	if charcoalHeightMM > 0 {
		fmt.Fprintf(source, "#place(top + left, dy: %.6fmm)[#rect(width: %.6fmm, height: %.6fmm, fill: %s)]\n", charcoalYMM, parameters.PanelWidthMM, charcoalHeightMM, charcoalStop)
	}
	fmt.Fprintf(source, "#let reveal-photo = tiling(size: (%.6fmm, %.6fmm), offset: (-%.6fmm, -%.6fmm), relative: \"parent\", [#place(top + left)[#image(\"front.png\", width: %.6fmm, height: %.6fmm, fit: \"contain\")]])\n", parameters.PanelWidthMM, parameters.PanelHeightMM, titleXMM, titleYMM, parameters.PanelWidthMM, parameters.PanelHeightMM)
	source.WriteString("#context {\n")
	fmt.Fprintf(source, "let reveal-title = text(font: %s, fill: reveal-photo, size: %.3fpt, weight: %s, %s)\n", strconv.Quote(fontFamily), cover.Reveal.TitleSizePT, strconv.Quote(fontWeight), strconv.Quote(cover.Title))
	source.WriteString("let reveal-title-size = measure(reveal-title)\n")
	fmt.Fprintf(source, "let reveal-title-scale = calc.min(1.0, %.6fmm / reveal-title-size.width, %.6fmm / reveal-title-size.height)\n", titleWidthMM, titleHeightMM)
	fmt.Fprintf(source, "place(top + left, dx: %.6fmm, dy: %.6fmm, box(width: %.6fmm, height: %.6fmm, clip: true, align(center + horizon, scale(reveal-title-scale * 100%%, reflow: true, reveal-title))))\n", titleXMM, titleYMM, titleWidthMM, titleHeightMM)
	source.WriteString("}\n")
	source.WriteString("]]\n")
}

func finitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

// NewTypstRenderer resolves the Typst executable used for page previews.
func NewTypstRenderer(executable string) (*TypstRenderer, error) {
	path, err := exec.LookPath(executable)
	if err != nil {
		return nil, fmt.Errorf("find Typst executable: %w", err)
	}
	return &TypstRenderer{executable: path}, nil
}

// RenderPage compiles Typst source into an SVG page preview.
func (r *TypstRenderer) RenderPage(ctx context.Context, format BookFormat) ([]byte, error) {
	compileCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := exec.CommandContext(compileCtx, r.executable, "compile", "--format", "svg", "-", "-")
	command.Stdin = strings.NewReader(pageSource(format))
	var stderr strings.Builder
	command.Stderr = &stderr
	svg, err := command.Output()
	if err != nil {
		if compileCtx.Err() != nil {
			return nil, fmt.Errorf("Typst preview timed out: %w", compileCtx.Err())
		}
		return nil, fmt.Errorf("Typst preview failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	return svg, nil
}

// pageSource builds the Typst source for the fixed default page style.
func pageSource(format BookFormat) string {
	parameters := format.ResolvedParameters().Content
	pageWidthMM := parameters.WidthMM
	pageHeightMM := parameters.HeightMM
	photoXMM := pageWidthMM * 0.055
	photoYMM := pageHeightMM * 0.055
	photoWidthMM := pageWidthMM * 0.89
	photoHeightMM := pageHeightMM * 0.84
	circleRadiusMM := min(pageWidthMM, pageHeightMM) * 0.15

	var source strings.Builder
	fmt.Fprintf(&source, "#set page(width: %.3fmm, height: %.3fmm, margin: 0mm, fill: rgb(%s))\n", pageWidthMM, pageHeightMM, strconv.Quote(pageBackground))
	fmt.Fprintf(&source, "#place(top + left, dx: %.3fmm, dy: %.3fmm)[#rect(width: %.3fmm, height: %.3fmm, radius: 1.5mm, fill: gradient.linear(rgb(\"#59646c\"), rgb(\"#272d32\"), angle: 35deg))]\n", photoXMM, photoYMM, photoWidthMM, photoHeightMM)
	fmt.Fprintf(&source, "#place(top + left, dx: %.3fmm, dy: %.3fmm)[#rect(width: %.3fmm, height: %.3fmm, radius: 1.5mm, fill: gradient.linear(rgb(\"#32c6b2\").transparentize(100%%), rgb(\"#32c6b2\").transparentize(81%%), angle: 145deg))]\n", photoXMM, photoYMM, photoWidthMM, photoHeightMM)
	fmt.Fprintf(&source, "#place(top + left, dx: %.3fmm, dy: %.3fmm)[#circle(radius: %.3fmm, fill: rgb(\"#ffffff\").transparentize(92%%))]\n", photoXMM+photoWidthMM*0.56, photoYMM+photoHeightMM*0.10, circleRadiusMM)
	return source.String()
}
