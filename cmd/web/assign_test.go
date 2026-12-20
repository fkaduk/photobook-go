package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"photobook/internal/photos"
)

// TestAssignmentEntryAndFragments verifies initialization uses POST and subsequent GETs preserve edits.
func TestAssignmentEntryAndFragments(t *testing.T) {
	app := newTestApplication(t)
	id := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range samples {
		if err := app.photos.Import(id, sample.Name, bytes.NewReader(sample.Data)); err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/assign", id), nil)
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	book, err := app.assignments.LoadBook(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 0 {
		t.Fatal("GET mutated assignment state")
	}
	request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/assign/initialize", id), nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != 303 {
		t.Fatalf("unexpected entry: %d %s", recorder.Code, recorder.Body.String())
	}
	book, err = app.assignments.LoadBook(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 5 {
		t.Fatalf("unexpected pages: %d", len(book.Pages))
	}
	request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/assign/photos/%d/unassign", id, book.Pages[0].Photos[0].ID), strings.NewReader(""))
	request.Header.Set("HX-Request", "true")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), `id="assignment-board"`) || strings.Contains(recorder.Body.String(), "<!doctype") {
		t.Fatalf("unexpected partial response: %d %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "hx-swap-oob") {
		t.Fatal("picker count not updated")
	}
}

// TestAutoAssignDensityValidation verifies invalid requests preserve both settings and manual work.
func TestAutoAssignDensityValidation(t *testing.T) {
	app := newTestApplication(t)
	id := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.photos.Import(id, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	if err := app.assignments.AutoAssignIfUnassigned(id); err != nil {
		t.Fatal(err)
	}
	before, err := app.assignments.LoadBook(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "abc", "0", "9", "-1"} {
		request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/assign/auto", id), strings.NewReader("density="+value))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnprocessableEntity {
			t.Fatalf("density %q: got %d", value, recorder.Code)
		}
		after, err := app.assignments.LoadBook(id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("invalid density %q changed book", value)
		}
	}
}

// TestAssignmentRequiresImportedPhotos verifies every assignment route preserves an empty project.
func TestAssignmentRequiresImportedPhotos(t *testing.T) {
	app := newTestApplication(t)
	projectID := newImportProject(t, app)
	paths := []struct {
		method string
		path   string
	}{
		{http.MethodGet, fmt.Sprintf("/projects/%d/assign", projectID)},
		{http.MethodPost, fmt.Sprintf("/projects/%d/assign/initialize", projectID)},
		{http.MethodPost, fmt.Sprintf("/projects/%d/assign/auto", projectID)},
		{http.MethodPost, fmt.Sprintf("/projects/%d/assign/pages/1/split", projectID)},
		{http.MethodPost, fmt.Sprintf("/projects/%d/assign/pages/1/remove", projectID)},
		{http.MethodPost, fmt.Sprintf("/projects/%d/assign/photos/1/unassign", projectID)},
	}
	for _, route := range paths {
		request := httptest.NewRequest(route.method, route.path, nil)
		recorder := httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, request)
		if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != fmt.Sprintf("/projects/%d/import", projectID) {
			t.Errorf("%s %s: got %d redirect to %q", route.method, route.path, recorder.Code, recorder.Header().Get("Location"))
		}
	}
	book, err := app.assignments.LoadBook(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 0 {
		t.Fatalf("empty project gained %d pages", len(book.Pages))
	}
}

// TestSplitPageAction verifies native and HTMX behavior and the replacement page controls.
func TestSplitPageAction(t *testing.T) {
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

	request := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/assign", projectID), nil)
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	body := recorder.Body.String()
	if recorder.Code != http.StatusOK || !strings.Contains(body, `aria-label="Split page 1"`) || strings.Contains(body, "Add page") {
		t.Fatalf("unexpected assignment controls: %d %s", recorder.Code, body)
	}

	request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/assign/pages/%d/split", projectID, book.Pages[0].ID), nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != fmt.Sprintf("/projects/%d/assign", projectID) {
		t.Fatalf("unexpected native split response: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	book, err = app.assignments.LoadBook(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 2 || len(book.Pages[0].Photos) != 2 || len(book.Pages[1].Photos) != 2 {
		t.Fatalf("unexpected split result: %#v", book)
	}

	request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/assign/pages/%d/split", projectID, book.Pages[1].ID), nil)
	request.Header.Set("HX-Request", "true")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `id="assignment-board"`) || !strings.Contains(recorder.Body.String(), "hx-swap-oob") {
		t.Fatalf("unexpected HTMX split response: %d %s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/assign/pages", projectID), nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("removed Add Page route returned %d", recorder.Code)
	}
}

// TestUnknownPageActionPreservesBook verifies unrecognized actions cannot delete a page.
func TestUnknownPageActionPreservesBook(t *testing.T) {
	app := newTestApplication(t)
	id := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.photos.Import(id, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	if err := app.assignments.AutoAssignIfUnassigned(id); err != nil {
		t.Fatal(err)
	}
	before, err := app.assignments.LoadBook(id)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/assign/pages/%d/unknown", id, before.Pages[0].ID), nil)
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown page action, got %d", recorder.Code)
	}
	after, err := app.assignments.LoadBook(id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("unknown action changed the book")
	}
}
