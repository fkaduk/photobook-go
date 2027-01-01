package main

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"photobook/internal/layouts"
	"photobook/internal/photos"
)

// TestBookExport downloads all pages with their current selected geometry.
func TestBookExport(t *testing.T) {
	app := newTestApplication(t)
	projectID := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range samples[:4] {
		if err := app.photos.Import(projectID, sample.Name, bytes.NewReader(sample.Data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.assignments.AutoAssignIfUnassigned(projectID); err != nil {
		t.Fatal(err)
	}
	book, err := app.assignments.LoadBook(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.assignments.SplitPage(projectID, book.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	book, err = app.assignments.LoadBook(projectID)
	if err != nil {
		t.Fatal(err)
	}
	page := book.Pages[0]
	fingerprint := layouts.Fingerprint(210, 210, page.Photos)
	selected := layouts.Generate(210, 210, page.Photos)[2]
	if err := app.layouts.Save(projectID, page.ID, fingerprint, 210, 210, selected); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/export.pdf", projectID), nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "%PDF-test" {
		t.Fatalf("export: %d %q", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Content-Type") != "application/pdf" || !strings.Contains(recorder.Header().Get("Content-Disposition"), "attachment") || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("export headers: %v", recorder.Header())
	}
	renderer := app.layoutRenderer.(*stubLayoutPreviewer)
	if len(renderer.BookPages) != 2 || !reflect.DeepEqual(renderer.BookPages[0].Candidate.Placements, selected.Placements) {
		t.Fatalf("unexpected exported pages: %#v", renderer.BookPages)
	}
	if len(renderer.BookPages[0].Images) != 2 {
		t.Fatalf("expected full-resolution images for first split page, got %d", len(renderer.BookPages[0].Images))
	}

	layoutRecorder := httptest.NewRecorder()
	app.routes().ServeHTTP(layoutRecorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/layout", projectID), nil))
	body := layoutRecorder.Body.String()
	exportIndex, coverIndex := strings.Index(body, "Export book"), strings.Index(body, `<a class="next" href="/projects/1/cover">Cover`)
	if exportIndex < 0 || coverIndex < 0 || exportIndex > coverIndex {
		t.Fatalf("export button is not before Cover: %s", body)
	}
}

// TestSinglePhotoPrintSize checks that browser previews and exported pages use the same reduced footprint.
func TestSinglePhotoPrintSize(t *testing.T) {
	app := newTestApplication(t)
	projectID := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.photos.Import(projectID, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	if err := app.assignments.AutoAssignIfUnassigned(projectID); err != nil {
		t.Fatal(err)
	}
	book, err := app.assignments.LoadBook(projectID)
	if err != nil {
		t.Fatal(err)
	}
	page := book.Pages[0]
	// Use a saved option to exercise existing projects as well as new layouts.
	fingerprint := layouts.Fingerprint(210, 210, page.Photos)
	candidate := layouts.Generate(210, 210, page.Photos)[2]
	if err := app.layouts.Save(projectID, page.ID, fingerprint, 210, 210, candidate); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		fmt.Sprintf("/projects/%d/layout/pages/%d/preview.svg", projectID, page.ID),
		fmt.Sprintf("/projects/%d/export.pdf", projectID),
	} {
		recorder := httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: %d %q", path, recorder.Code, recorder.Body.String())
		}
	}
	renderer := app.layoutRenderer.(*stubLayoutPreviewer)
	if len(renderer.Preview.Placements) != 1 || len(renderer.BookPages) != 1 || !reflect.DeepEqual(renderer.Preview, renderer.BookPages[0].Candidate) {
		t.Fatalf("preview and export disagree: %+v, %+v", renderer.Preview, renderer.BookPages)
	}
	placement, original := renderer.Preview.Placements[0], candidate.Placements[0]
	if ppi := placement.PrintPPI(page.Photos[0]); math.Abs(ppi-300) > 1e-8 || placement.WidthMM >= original.WidthMM || placement.HeightMM >= original.HeightMM {
		t.Fatalf("expected a smaller print footprint at 300 ppi, got %+v at %g ppi; original %+v", placement, ppi, original)
	}
}

// TestBookExportFailures rejects empty books and renderer failures before a download starts.
func TestBookExportFailures(t *testing.T) {
	app := newTestApplication(t)
	projectID := newImportProject(t, app)
	path := fmt.Sprintf("/projects/%d/export.pdf", projectID)

	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty export: %d", recorder.Code)
	}

	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.photos.Import(projectID, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	if err := app.assignments.AutoAssignIfUnassigned(projectID); err != nil {
		t.Fatal(err)
	}
	app.layoutRenderer.(*stubLayoutPreviewer).BookErr = errors.New("render failed")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("renderer failure: %d", recorder.Code)
	}
}
