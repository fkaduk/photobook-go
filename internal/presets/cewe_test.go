package presets

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"photobook/internal/cewe"
	"photobook/internal/db"
	"photobook/internal/printing"
)

const (
	ceweFixtures = "testdata/cewe"
	mmPerPoint   = 25.4 / 72
)

type idmlPage struct {
	Width   float64 `xml:"PageWidth,attr"`
	Height  float64 `xml:"PageHeight,attr"`
	Top     float64 `xml:"DocumentBleedTopOffset,attr"`
	Bottom  float64 `xml:"DocumentBleedBottomOffset,attr"`
	Inside  float64 `xml:"DocumentBleedInsideOrLeftOffset,attr"`
	Outside float64 `xml:"DocumentBleedOutsideOrRightOffset,attr"`
}

// readIDMLPage reads the generator's final document preferences in points,
// independently of the parser for the generator's input templates.
func readIDMLPage(t *testing.T, name string) idmlPage {
	t.Helper()
	archive, err := zip.OpenReader(filepath.Join(ceweFixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	preferences, err := fs.ReadFile(archive, "Resources/Preferences.xml")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Page idmlPage `xml:"DocumentPreference"`
	}
	if err := xml.Unmarshal(preferences, &document); err != nil {
		t.Fatal(err)
	}
	if document.Page.Width <= 0 || document.Page.Height <= 0 {
		t.Fatalf("%s: missing or invalid document dimensions", name)
	}
	return document.Page
}

// loadCEWEFixtureProvider loads the reference CEWE product data and templates.
func loadCEWEFixtureProvider(t *testing.T) *CEWE {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(ceweFixtures, "tc_config.xml"))
	if err != nil {
		t.Fatal(err)
	}
	products, err := os.ReadFile(filepath.Join(ceweFixtures, "tc_fotobook.xml"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := cewe.Load(bytes.NewReader(config), bytes.NewReader(products), os.DirFS(filepath.Join(ceweFixtures, "Templates")))
	if err != nil {
		t.Fatal(err)
	}
	provider, err := NewCEWE(catalog)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

// resolveCEWE30PagePreset selects the product used for the reference IDML output.
func resolveCEWE30PagePreset(t *testing.T) printing.FormatParameters {
	t.Helper()
	parameters, err := loadCEWEFixtureProvider(t).Resolve(map[string]string{
		"binding": "hardcover", "paper": "fotopaper-matte", "format": "large_square", "pages": "30",
	})
	if err != nil {
		t.Fatal(err)
	}
	return parameters
}

// checkIDMLGeometry compares the preset's trim and each bleed edge with the reference document.
func checkIDMLGeometry(t *testing.T, want idmlPage, widthMM, heightMM float64, bleed printing.Edges) {
	t.Helper()
	for _, measurement := range []struct {
		name          string
		gotMM, wantPt float64
	}{
		{"trim width", widthMM, want.Width},
		{"trim height", heightMM, want.Height},
		{"top bleed", bleed.Top, want.Top},
		{"bottom bleed", bleed.Bottom, want.Bottom},
		{"inside/left bleed", bleed.Inside, want.Inside},
		{"outside/right bleed", bleed.Outside, want.Outside},
	} {
		wantMM := measurement.wantPt * mmPerPoint
		if math.Abs(measurement.gotMM-wantMM) > 0.001 {
			t.Errorf("%s = %.3f mm, want %.3f mm", measurement.name, measurement.gotMM, wantMM)
		}
	}
}

// checkPDFMediaBoxes compares every exported page's canvas to the IDML trim plus bleed.
func checkPDFMediaBoxes(t *testing.T, pdfinfo string, pdf []byte, pageCount int, reference idmlPage) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export.pdf")
	if err := os.WriteFile(path, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(pdfinfo, "-box", "-f", "1", "-l", strconv.Itoa(pageCount), path)
	command.Env = append(os.Environ(), "LC_ALL=C")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("pdfinfo: %v\n%s", err, output)
	}
	wantBox := [4]float64{0, 0, reference.Width + reference.Inside + reference.Outside, reference.Height + reference.Top + reference.Bottom}
	mediaBoxes := 0
	pages := 0
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "Pages:") {
			if _, err := fmt.Sscanf(line, "Pages: %d", &pages); err != nil {
				t.Fatalf("cannot read page count: %q: %v", line, err)
			}
		}
		if !strings.Contains(line, "MediaBox:") {
			continue
		}
		var page int
		var gotBox [4]float64
		if _, err := fmt.Sscanf(line, "Page %d MediaBox: %f %f %f %f", &page, &gotBox[0], &gotBox[1], &gotBox[2], &gotBox[3]); err != nil {
			t.Fatalf("cannot read page box: %q: %v", line, err)
		}
		mediaBoxes++
		for i, want := range wantBox {
			if math.Abs(gotBox[i]-want) > 0.02 { // pdfinfo rounds to two decimal places.
				t.Errorf("page %d MediaBox = %.2f pt, want %.2f pt", page, gotBox, wantBox)
				break
			}
		}
	}
	if pages != pageCount || mediaBoxes != pageCount {
		t.Errorf("got %d pages and %d MediaBoxes, want %d of each", pages, mediaBoxes, pageCount)
	}
}

// TestCEWEPresetMatchesIDML checks a real CEWE selection against the generator's output.
func TestCEWEPresetMatchesIDML(t *testing.T) {
	parameters := resolveCEWE30PagePreset(t)
	if parameters.RequiredPageCount != 30 {
		t.Errorf("preset requires %d pages, want 30", parameters.RequiredPageCount)
	}
	t.Run("content", func(t *testing.T) {
		content := parameters.Content
		checkIDMLGeometry(t, readIDMLPage(t, "CEWE-content.idml"), content.WidthMM, content.HeightMM, content.Bleed)
	})
	t.Run("cover", func(t *testing.T) {
		cover := parameters.Cover
		checkIDMLGeometry(t, readIDMLPage(t, "CEWE-cover.idml"), 2*cover.PanelWidthMM+cover.Spine.WidthMM, cover.PanelHeightMM, cover.Bleed)
	})
}

// TestBuiltInCEWEXLMatchesCatalog checks the default against every supported ALB100 page count.
func TestBuiltInCEWEXLMatchesCatalog(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "photobook.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	formats, err := (&printing.BookFormats{DB: database}).ListForSetup(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(formats) != 1 || formats[0].Slug != printing.CEWEXLSlug {
		t.Fatalf("unexpected built-in formats: %+v", formats)
	}
	provider := loadCEWEFixtureProvider(t)
	for pages := 26; pages <= 130; pages += 4 {
		want, err := provider.Resolve(map[string]string{
			"binding": "hardcover", "paper": "fotopaper-matte", "format": "large_square", "pages": strconv.Itoa(pages),
		})
		got := formats[0].ResolvedParameters()
		spine, supported := printing.CEWEXLSpine(pages)
		if !supported || err != nil {
			t.Fatalf("%d pages: built-in supported = %t, provider error = %v", pages, supported, err)
		}
		if got.RequiredPageCount != 0 {
			t.Fatalf("built-in format pins the book to %d pages", got.RequiredPageCount)
		}
		got.RequiredPageCount = pages
		got.Cover.Spine = spine
		if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(got.Cover.Barcode, want.Cover.Barcode) {
			t.Errorf("%d pages: got %+v (barcode %+v), want %+v (barcode %+v)", pages, got, got.Cover.Barcode, want, want.Cover.Barcode)
		}
	}
}

// TestBuiltInCEWEXLSpineFitsIntermediateCounts checks the sizing rule between catalog options.
func TestBuiltInCEWEXLSpineFitsIntermediateCounts(t *testing.T) {
	for _, test := range []struct {
		pages int
		width float64
	}{{0, 0}, {1, 9}, {29, 9}, {30, 9}, {31, 10.5}, {32, 10.5}, {34, 10.5}, {129, 28.5}, {130, 28.5}, {131, 0}} {
		spine, supported := printing.CEWEXLSpine(test.pages)
		if spine.WidthMM != test.width || supported != (test.width > 0) {
			t.Errorf("%d pages: got %g mm (available: %t), want %g mm", test.pages, spine.WidthMM, supported, test.width)
		}
	}
}

// TestSpineForPageCountUsesSelectedProfile verifies both product and book page count affect the spine.
func TestSpineForPageCountUsesSelectedProfile(t *testing.T) {
	registry, err := NewRegistry(loadCEWEFixtureProvider(t))
	if err != nil {
		t.Fatal(err)
	}
	xl := printing.BookFormat{
		Name: "CEWE XL Premium Matte", PresetProvider: "cewe",
		PresetSelection: []byte(`{"binding":"hardcover","paper":"fotopaper-matte","format":"large_square","pages":"30"}`),
	}
	square := printing.BookFormat{
		Name: "CEWE Square Digital Print", PresetProvider: "cewe",
		PresetSelection: []byte(`{"binding":"hardcover","paper":"paper_def","format":"square","pages":"30"}`),
	}
	for _, test := range []struct {
		profile      printing.BookFormat
		pages        int
		widthMM      float64
		textHeightMM float64
	}{
		{profile: xl, pages: 30, widthMM: 9, textHeightMM: 2},
		{profile: xl, pages: 34, widthMM: 10.5, textHeightMM: 2.4},
		{profile: square, pages: 34, widthMM: 7, textHeightMM: 1},
	} {
		result, err := registry.SpineForPageCount(test.profile, test.pages)
		want := printing.SpineParameters{WidthMM: test.widthMM, TextWidthMM: test.widthMM, MaxTextHeightMM: test.textHeightMM}
		if err != nil || !result.Derived || result.PageCountIssue != "" || result.Geometry != want {
			t.Errorf("%s, %d pages: got %+v, %v; want derived spine %+v", test.profile.Name, test.pages, result, err, want)
		}
	}
	result, err := registry.SpineForPageCount(xl, 32)
	if err != nil || !result.Derived || result.PageCountIssue == "" || result.Geometry.WidthMM != 0 {
		t.Fatalf("unsupported page count got %+v, %v; want an issue and no spine width", result, err)
	}
}

// TestSpineWithoutCatalog retains the saved width and page count for a fixed print contract.
func TestSpineWithoutCatalog(t *testing.T) {
	var registry *Registry
	format := printing.BookFormat{Name: "Saved profile", PresetProvider: "cewe", Parameters: printing.DefaultFormatParameters(290, 290)}
	format.Parameters.RequiredPageCount = 30
	format.Parameters.Cover.Spine.WidthMM = 9
	result, err := registry.SpineForPageCount(format, 30)
	if err != nil || result.Derived || result.Geometry.WidthMM != 9 || result.PageCountIssue != "" {
		t.Fatalf("saved spine got %+v, %v; want fixed width of 9 mm", result, err)
	}
	result, err = registry.SpineForPageCount(format, 34)
	if err != nil || result.PageCountIssue == "" {
		t.Fatalf("wrong page count got %+v, %v; want an issue", result, err)
	}
}

// TestCEWEPDFIncludesDocumentBleed checks the rendered canvas, not PDF/X conformance.
func TestCEWEPDFIncludesDocumentBleed(t *testing.T) {
	typst, err := exec.LookPath("typst")
	if err != nil {
		t.Skip("typst executable is not installed")
	}
	pdfinfo, err := exec.LookPath("pdfinfo")
	if err != nil {
		t.Skip("pdfinfo executable is not installed (provided by poppler-utils)")
	}
	jobOptions, err := os.ReadFile(filepath.Join(ceweFixtures, "CEWE_FOTOBUCH_v3.0.joboptions"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(strings.Fields(string(jobOptions)), " "), "/UseDocumentBleed true ") {
		t.Fatal("CEWE job options no longer call for including document bleed")
	}
	renderer, err := printing.NewTypstRenderer(typst)
	if err != nil {
		t.Fatal(err)
	}
	parameters := resolveCEWE30PagePreset(t)
	format := printing.BookFormat{Parameters: parameters}
	t.Run("content", func(t *testing.T) {
		pdf, err := renderer.RenderBook(context.Background(), format, make([]printing.BookPage, 30))
		if err != nil {
			t.Fatal(err)
		}
		checkPDFMediaBoxes(t, pdfinfo, pdf, 30, readIDMLPage(t, "CEWE-content.idml"))
	})
	t.Run("cover", func(t *testing.T) {
		pdf, err := renderer.RenderCover(context.Background(), format, printing.BookCover{SpineWidthMM: parameters.Cover.Spine.WidthMM})
		if err != nil {
			t.Fatal(err)
		}
		checkPDFMediaBoxes(t, pdfinfo, pdf, 1, readIDMLPage(t, "CEWE-cover.idml"))
	})
}
