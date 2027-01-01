package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"photobook/internal/layouts"
	"photobook/internal/photos"
)

// TestPrintResolutionWarnings uses fitted dimensions rather than the enclosing box.
func TestPrintResolutionWarnings(t *testing.T) {
	pagePhotos := []photos.Photo{
		{ID: 1, Filename: "portrait.jpg", Width: 1000, Height: 3000},
		{ID: 2, Filename: "cropped.jpg", Width: 500, Height: 500},
	}
	chosen := layouts.Candidate{Placements: []layouts.Placement{
		{PhotoID: 1, WidthMM: 200, HeightMM: 100}, // Contain uses only 33.3 mm of the box's width.
		{PhotoID: 2, WidthMM: 100, HeightMM: 100},
	}}
	if got := printResolutionWarnings(pagePhotos, chosen); !reflect.DeepEqual(got, []string{"cropped.jpg: 127 ppi"}) {
		t.Fatalf("resolution warnings = %v", got)
	}
}

// TestLayoutSelectionAndPreviewCache exercises persistence, ownership, cache reuse and stale submissions.
func TestLayoutSelectionAndPreviewCache(t *testing.T) {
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
	page := book.Pages[0]
	fingerprint := layouts.Fingerprint(210, 210, page.Photos)
	selectionPath := fmt.Sprintf("/projects/%d/layout/pages/%d/select", projectID, page.ID)
	values := url.Values{"option": {"3"}, "fingerprint": {fingerprint}}
	request := httptest.NewRequest(http.MethodPost, selectionPath, strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != 303 {
		t.Fatalf("selection: %d %s", recorder.Code, recorder.Body.String())
	}
	saved, exists, err := app.layouts.Selected(projectID, page.ID, fingerprint)
	if err != nil || !exists || !reflect.DeepEqual(saved.Placements, layouts.Generate(210, 210, page.Photos)[2].Placements) {
		t.Fatalf("selection not persisted: %t %v", exists, err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/layout/pages/%d/preview.svg", projectID, page.ID), nil)
		recorder = httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, request)
		if recorder.Code != 200 || !strings.Contains(recorder.Header().Get("Content-Type"), "image/svg+xml") {
			t.Fatalf("preview: %d %s", recorder.Code, recorder.Body.String())
		}
	}
	if app.layoutRenderer.(*stubLayoutPreviewer).Calls != 1 {
		t.Fatal("Typst cache was not reused")
	}
	request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/layout?page=%d", projectID, page.ID), nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != 200 || strings.Count(recorder.Body.String(), `class="layout-candidate`) != layouts.CandidateCount {
		t.Fatalf("layout screen: %d %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), fmt.Sprintf(`/preview.svg?option=3&amp;fingerprint=%s`, fingerprint)) {
		t.Fatal("selected spread does not use the selected layout preview")
	}
	after, err := app.assignments.LoadBook(projectID)
	if err != nil || !reflect.DeepEqual(book, after) {
		t.Fatal("selecting or previewing a layout changed membership")
	}
	otherProjectID := newImportProject(t, app)
	if _, exists, err := app.layouts.Selected(otherProjectID, page.ID, fingerprint); err != nil || exists {
		t.Fatal("selection leaked across projects")
	}
	if err := app.assignments.UnassignPhoto(projectID, page.Photos[0].ID); err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, selectionPath, strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != fmt.Sprintf("/projects/%d/assign", projectID) {
		t.Fatalf("incomplete assignment submission: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	if err := app.layouts.Save(projectID, page.ID, fingerprint, 210, 210, saved); !errors.Is(err, layouts.ErrStaleSelection) {
		t.Fatalf("transaction did not reject stale inputs: %v", err)
	}
}

// TestEmptyPageLayoutSelection keeps all choices but marks only the saved option selected.
func TestEmptyPageLayoutSelection(t *testing.T) {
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
	if err := app.assignments.SplitPage(projectID, book.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	book, err = app.assignments.LoadBook(projectID)
	if err != nil {
		t.Fatal(err)
	}
	emptyPage := book.Pages[1]
	fingerprint := layouts.Fingerprint(210, 210, emptyPage.Photos)
	if err := app.layouts.Save(projectID, emptyPage.ID, fingerprint, 210, 210, layouts.Generate(210, 210, nil)[4]); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/layout?page=%d", projectID, emptyPage.ID), nil))
	if recorder.Code != 200 || strings.Count(recorder.Body.String(), `aria-pressed="true"`) != 1 || !strings.Contains(recorder.Body.String(), `aria-label="Choose layout 5" aria-pressed="true"`) {
		t.Fatalf("empty selection: %d %s", recorder.Code, recorder.Body.String())
	}
}
