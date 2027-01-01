package printing

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"photobook/internal/covers"
	"photobook/internal/layouts"
	"photobook/internal/photos"
)

// TestTypstRendererProducesSVG verifies generated Typst compiles into SVG output.
func TestTypstRendererProducesSVG(t *testing.T) {
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst executable is not installed")
	}
	renderer, err := NewTypstRenderer("typst")
	if err != nil {
		t.Fatal(err)
	}
	svg, err := renderer.RenderPage(context.Background(), BookFormat{
		ID:       1,
		Name:     "Square",
		WidthMM:  210,
		HeightMM: 210,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(svg), "<svg") {
		t.Fatalf("expected SVG output, got %q", svg)
	}
}

// TestCoverSourceGeometry keeps preview and export dimensions tied to the print contract.
func TestCoverSourceGeometry(t *testing.T) {
	format := BookFormat{WidthMM: 210, HeightMM: 210}
	preview, err := coverSource(format, BookCover{SpineWidthMM: 12, Title: `A "quoted" title`, TitleFont: covers.FontGoMono}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"width: 438.000000mm", "height: 216.000000mm", "dx: 213.000000mm", "dx: 225.000000mm", `font: "Go Mono"`, "#45d7ff", "#ff62c0", "#f0c75e"} {
		if !strings.Contains(preview, expected) {
			t.Fatalf("cover source missing %q:\n%s", expected, preview)
		}
	}
	printSource, err := coverSource(format, BookCover{SpineWidthMM: 12, Title: "Title", TitleFont: covers.FontGoMono}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, guideColor := range []string{"#45d7ff", "#ff62c0", "#f0c75e"} {
		if strings.Contains(printSource, guideColor) {
			t.Fatalf("print source contains preview guide %s", guideColor)
		}
	}
}

// TestCoverSourceRevealGeometry applies saved slider positions to title and fade placement.
func TestCoverSourceRevealGeometry(t *testing.T) {
	format := BookFormat{WidthMM: 210, HeightMM: 210}
	source, err := coverSource(format, BookCover{
		SpineWidthMM: 12,
		FrontImage:   []byte("image"),
		Title:        "Title",
		Style:        covers.StylePhotoReveal,
		TitleFont:    covers.FontGoMono,
		Reveal:       covers.RevealLayout{TitleYRatio: 0.55, FadeStartRatio: 0.30, FadeLengthRatio: 0.20, TitleSizePT: 72},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"dy: 115.500000mm", "dy: 63.000000mm", "height: 42.000000mm", "size: 72.000pt", `font: "Go Mono"`} {
		if !strings.Contains(source, expected) {
			t.Fatalf("reveal source missing %q:\n%s", expected, source)
		}
	}
}

// TestCoverSourceReverseFade places charcoal above the gradient and preserves the photo below it.
func TestCoverSourceReverseFade(t *testing.T) {
	format := BookFormat{WidthMM: 210, HeightMM: 210}
	cover := BookCover{
		SpineWidthMM: 12, FrontImage: []byte("image"), Title: "Title", Style: covers.StylePhotoReveal,
		Reveal: covers.RevealLayout{TitleYRatio: 0.55, FadeStartRatio: -0.30, FadeLengthRatio: 0.20, TitleSizePT: 72},
	}
	source, err := coverSource(format, cover, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		`dy: 21.000000mm)[#rect(width: 210.000000mm, height: 42.000000mm, fill: gradient.linear(rgb("` + pageBackground + `"), rgb("` + pageBackground + `").transparentize(100%)`,
		`dy: 0.000000mm)[#rect(width: 210.000000mm, height: 21.000000mm, fill: rgb("` + pageBackground + `")`,
	} {
		if !strings.Contains(source, expected) {
			t.Fatalf("reverse fade missing %q in source", expected)
		}
	}
}

// TestCoverSourceRejectsInvalidRevealGeometry keeps unsafe slider values out of Typst.
func TestCoverSourceRejectsInvalidRevealGeometry(t *testing.T) {
	format := BookFormat{WidthMM: 210, HeightMM: 210}
	for _, reveal := range []covers.RevealLayout{
		{TitleYRatio: 0.90, FadeStartRatio: 0.30, FadeLengthRatio: 0.20, TitleSizePT: 64},
		{TitleYRatio: 0.55, FadeStartRatio: -0.81, FadeLengthRatio: 0.20, TitleSizePT: 64},
		{TitleYRatio: 0.55, FadeStartRatio: 0.30, FadeLengthRatio: 0.60, TitleSizePT: 64},
		{TitleYRatio: 0.55, FadeStartRatio: 0.80, FadeLengthRatio: 0.30, TitleSizePT: 64},
		{TitleYRatio: 0.55, FadeStartRatio: 0.30, FadeLengthRatio: 0.20, TitleSizePT: 241},
	} {
		cover := BookCover{SpineWidthMM: 12, Title: "Title", FrontImage: []byte("image"), Style: covers.StylePhotoReveal, Reveal: reveal}
		if _, err := coverSource(format, cover, false); err == nil {
			t.Fatalf("accepted invalid reveal geometry: %#v", reveal)
		}
	}
}

// TestCoverSourceRejectsInvalidGeometry rejects dimensions that cannot produce a safe cover.
func TestCoverSourceRejectsInvalidGeometry(t *testing.T) {
	for _, cover := range []BookCover{{}, {SpineWidthMM: -1}, {SpineWidthMM: 101}, {SpineWidthMM: 12, TitleFont: "comic"}} {
		if _, err := coverSource(BookFormat{WidthMM: 210, HeightMM: 210}, cover, false); err == nil {
			t.Fatalf("accepted invalid cover: %#v", cover)
		}
	}
}

// TestTypstRendererProducesCover verifies guided SVG and clean PDF compilation.
func TestTypstRendererProducesCover(t *testing.T) {
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst executable is not installed")
	}
	renderer, err := NewTypstRenderer("typst")
	if err != nil {
		t.Fatal(err)
	}
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	format := BookFormat{WidthMM: 210, HeightMM: 210}
	cover := BookCover{SpineWidthMM: 12, FrontImage: samples[0].Data, Title: `Summer "2026"`, TitleFont: covers.FontGoMono}
	svg, err := renderer.RenderCoverPreview(context.Background(), format, cover)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(svg), "<svg") || !strings.Contains(string(svg), "data:image/png;base64,") {
		t.Fatal("cover preview did not embed the front photo")
	}
	pdf, err := renderer.RenderCover(context.Background(), format, cover)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF-") {
		t.Fatal("cover export is not a PDF")
	}
	reveal := cover
	reveal.Style = covers.StylePhotoReveal
	reveal.Reveal = covers.DefaultRevealLayout()
	svg, err = renderer.RenderCoverPreview(context.Background(), format, reveal)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(svg), "data:image/png;base64,") < 2 {
		t.Fatal("photo reveal preview did not render the photo in both artwork layers")
	}
	reveal.Title = strings.Repeat("Wide title ", 18)
	if _, err := renderer.RenderCoverPreview(context.Background(), format, reveal); err != nil {
		t.Fatalf("fit long photo reveal title: %v", err)
	}
}

// TestTypstLayoutEmbedsPhotos verifies real Typst compilation for populated and empty pages.
func TestTypstLayoutEmbedsPhotos(t *testing.T) {
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst executable is not installed")
	}
	renderer, err := NewTypstRenderer("typst")
	if err != nil {
		t.Fatal(err)
	}
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	format := BookFormat{WidthMM: 210, HeightMM: 210}
	candidate := layouts.Generate(210, 210, []photos.Photo{{ID: 1, Width: 100, Height: 150}})[0]
	svg, err := renderer.RenderLayout(context.Background(), format, candidate, map[int][]byte{1: samples[0].Data})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(svg), "<image") || !strings.Contains(string(svg), "data:image/png;base64,") {
		t.Fatal("Typst SVG did not embed the photo")
	}
	svg, err = renderer.RenderLayout(context.Background(), format, layouts.Candidate{}, nil)
	if err != nil || !strings.Contains(string(svg), "<svg") {
		t.Fatalf("empty page: %v", err)
	}
	_, err = renderer.RenderLayout(context.Background(), format, candidate, map[int][]byte{1: []byte("broken")})
	if err == nil {
		t.Fatal("invalid image unexpectedly rendered")
	}
}

// TestTypstRendererProducesBookPDF verifies populated and empty pages compile together.
func TestTypstRendererProducesBookPDF(t *testing.T) {
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst executable is not installed")
	}
	renderer, err := NewTypstRenderer("typst")
	if err != nil {
		t.Fatal(err)
	}
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	format := BookFormat{WidthMM: 210, HeightMM: 210}
	candidate := layouts.Generate(210, 210, []photos.Photo{{ID: 1, Width: 100, Height: 150}})[0]
	pdf, err := renderer.RenderBook(context.Background(), format, []BookPage{
		{Candidate: candidate, Images: map[int][]byte{1: samples[0].Data}},
		{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF-") {
		t.Fatalf("expected PDF output, got %q", pdf[:min(len(pdf), 20)])
	}
}
