package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"photobook/internal/covers"
	"photobook/internal/photos"
	"photobook/internal/printing"
)

// newReadyCoverProject creates assigned interior content and reserves one photo for the cover.
func newReadyCoverProject(t *testing.T, app *application) (int, photos.Photo) {
	t.Helper()
	projectID := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range samples[:3] {
		if err := app.photos.Import(projectID, sample.Name, bytes.NewReader(sample.Data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.assignments.AutoAssignIfUnassigned(projectID); err != nil {
		t.Fatal(err)
	}
	projectPhotos, err := app.photos.List(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.covers.SelectPhoto(projectID, projectPhotos[2].ID, "Import"); err != nil {
		t.Fatal(err)
	}
	return projectID, projectPhotos[2]
}

// TestCoverPreviewWithTypst verifies the HTTP endpoint's saved assets compile outside the stub renderer.
func TestCoverPreviewWithTypst(t *testing.T) {
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst executable is not installed")
	}
	app := newTestApplication(t)
	projectID, _ := newReadyCoverProject(t, app)
	if err := app.covers.Save(projectID, "Our Summer", covers.StyleDefault, covers.FontGoBold, sqlNullFloat64(12), covers.DefaultRevealLayout()); err != nil {
		t.Fatal(err)
	}
	renderer, err := printing.NewTypstRenderer("typst")
	if err != nil {
		t.Fatal(err)
	}
	app.coverRenderer = renderer
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/cover/preview.svg", projectID), nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("real cover preview: %d %s", recorder.Code, recorder.Body.String())
	}
}

func sqlNullFloat64(value float64) sql.NullFloat64 {
	return sql.NullFloat64{Float64: value, Valid: true}
}

// TestParseSpineWidth rejects non-finite values before they reach SQLite or Typst.
func TestParseSpineWidth(t *testing.T) {
	for _, value := range []string{"0", "101", "NaN", "+Inf", "not-a-number"} {
		if _, err := parseSpineWidth(value); err == nil {
			t.Fatalf("parseSpineWidth(%q) succeeded", value)
		}
	}
}

// TestCoverWorkflow saves settings, renders previews, and exports full-resolution artwork.
func TestCoverWorkflow(t *testing.T) {
	app := newTestApplication(t)
	projectID, coverPhoto := newReadyCoverProject(t, app)
	basePath := fmt.Sprintf("/projects/%d/cover", projectID)
	request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos/%d/excluded", projectID, coverPhoto.ID), strings.NewReader("value=off"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("include reserved cover photo: %d", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, basePath, nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `value="Import"`) || !strings.Contains(recorder.Body.String(), coverPhoto.Filename) {
		t.Fatalf("cover page: %d %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `id="cover-export" class="next disabled-action"`) {
		t.Fatal("cover export should require a spine width")
	}
	for _, expected := range []string{`id="cover-font" name="title_font"`, `id="title-y" name="title_y" type="range" min="5" max="71"`, `id="title-size" name="title_size" type="range" min="24" max="96"`, `id="fade-start" name="fade_start" type="range" min="10" max="80"`, `id="fade-length" name="fade_length" type="range" min="5" max="50"`, `id="reveal-controls" class="reveal-controls" hidden`} {
		if !strings.Contains(recorder.Body.String(), expected) {
			t.Fatalf("cover page missing %q", expected)
		}
	}

	request = httptest.NewRequest(http.MethodPost, basePath, strings.NewReader("title=Summer+2026&style=photo-reveal&title_font=go-mono&spine_width_mm=12.5&title_y=60&title_size=72&fade_start=35&fade_length=25"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("save cover: %d %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, basePath+"/preview.svg", nil))
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("cover preview: %d %s", recorder.Code, recorder.Body.String())
	}
	renderer := app.coverRenderer.(*stubCoverRenderer)
	wantReveal := covers.RevealLayout{TitleYRatio: 0.60, FadeStartRatio: 0.35, FadeLengthRatio: 0.25, TitleSizePT: 72}
	if renderer.Cover.SpineWidthMM != 12.5 || renderer.Cover.Title != "Summer 2026" || renderer.Cover.Style != covers.StylePhotoReveal || renderer.Cover.TitleFont != covers.FontGoMono || len(renderer.Cover.FrontImage) == 0 || renderer.Cover.Reveal != wantReveal {
		t.Fatalf("preview input: %#v", renderer.Cover)
	}

	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/cover.pdf", projectID), nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "%PDF-cover" {
		t.Fatalf("cover export: %d %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Header().Get("Content-Disposition"), "Import-cover.pdf") {
		t.Fatalf("cover filename: %s", recorder.Header().Get("Content-Disposition"))
	}
}

// TestCEWEXLCoverUsesAssignedPages verifies cover geometry follows assignment, not saved manual width.
func TestCEWEXLCoverUsesAssignedPages(t *testing.T) {
	app := newTestApplication(t)
	projectID, _ := newReadyCoverProject(t, app)
	if _, err := app.projects.DB.Exec(`UPDATE projects SET book_format_id = (SELECT id FROM book_formats WHERE slug = ?) WHERE id = ?`, printing.CEWEXLSlug, projectID); err != nil {
		t.Fatal(err)
	}
	if err := app.covers.Save(projectID, "CEWE book", covers.StyleDefault, covers.FontGoBold, sqlNullFloat64(12), covers.DefaultRevealLayout()); err != nil {
		t.Fatal(err)
	}
	previewURL := fmt.Sprintf("/projects/%d/cover/preview.svg", projectID)
	bookURL := fmt.Sprintf("/projects/%d/export.pdf", projectID)
	for _, path := range []string{previewURL, bookURL} {
		recorder := httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), printing.CEWEXLPageCountHelp) {
			t.Fatalf("%s: expected page-count guidance, got %d %q", path, recorder.Code, recorder.Body.String())
		}
	}

	for _, test := range []struct {
		pageCount    int
		spineWidthMM float64
	}{{30, 9}, {34, 10.5}} {
		// Blank pages still count toward the physical spine width.
		if _, err := app.projects.DB.Exec(`
			WITH RECURSIVE numbers(number) AS (
				SELECT 1 UNION ALL SELECT number + 1 FROM numbers WHERE number < ?
			)
			INSERT INTO book_pages (project_id, number)
			SELECT ?, number FROM numbers WHERE true ON CONFLICT (project_id, number) DO NOTHING`, test.pageCount, projectID); err != nil {
			t.Fatal(err)
		}
		recorder := httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, previewURL, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%d pages: expected cover preview, got %d %q", test.pageCount, recorder.Code, recorder.Body.String())
		}
		if got := app.coverRenderer.(*stubCoverRenderer).Cover.SpineWidthMM; got != test.spineWidthMM {
			t.Errorf("%d pages: spine is %g mm, want %g mm", test.pageCount, got, test.spineWidthMM)
		}
	}
}

// TestCoverValidation checks assignment and autosave prerequisites before rendering.
func TestCoverValidation(t *testing.T) {
	app := newTestApplication(t)
	projectID := newImportProject(t, app)
	path := fmt.Sprintf("/projects/%d/cover", projectID)
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != fmt.Sprintf("/projects/%d/import", projectID) {
		t.Fatalf("cover prerequisite: %d %s", recorder.Code, recorder.Header().Get("Location"))
	}

	projectID, _ = newReadyCoverProject(t, app)
	path = fmt.Sprintf("/projects/%d/cover", projectID)
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader("title=Title&style=default&spine_width_mm=0"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid spine: %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodPost, path, strings.NewReader("title=&style=photo-reveal&title_font=go-bold&spine_width_mm=12&title_y=68&title_size=64&fade_start=42&fade_length=40"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("save incomplete reveal: %d", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path+"/preview.svg", nil))
	if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), "requires a title") {
		t.Fatalf("incomplete reveal preview: %d %s", recorder.Code, recorder.Body.String())
	}

	for _, test := range []struct {
		name string
		form string
		want string
	}{
		{"title position", "title_y=90&title_size=64&fade_start=42&fade_length=40", "title position must be between"},
		{"fade start", "title_y=68&title_size=64&fade_start=5&fade_length=40", "fade start must be between"},
		{"fade softness", "title_y=68&title_size=64&fade_start=42&fade_length=60", "fade softness must be between"},
		{"title size", "title_y=68&title_size=120&fade_start=42&fade_length=40", "title size must be between"},
		{"fade overflow", "title_y=68&title_size=64&fade_start=80&fade_length=30", "must not exceed 100%"},
		{"non-finite", "title_y=NaN&title_size=64&fade_start=42&fade_length=40", "Title position must be a number"},
	} {
		request = httptest.NewRequest(http.MethodPost, path, strings.NewReader("title=Title&style=photo-reveal&title_font=go-bold&spine_width_mm=12&"+test.form))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder = httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), test.want) {
			t.Fatalf("%s: %d %s", test.name, recorder.Code, recorder.Body.String())
		}
	}
	request = httptest.NewRequest(http.MethodPost, path, strings.NewReader("title=Title&style=photo-reveal&title_font=comic&spine_width_mm=12&title_y=68&title_size=64&fade_start=42&fade_length=40"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), "supported cover font") {
		t.Fatalf("invalid font: %d %s", recorder.Code, recorder.Body.String())
	}
}
