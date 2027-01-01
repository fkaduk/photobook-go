package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestNewProjectPage verifies draft defaults on an empty database.
func TestNewProjectPage(t *testing.T) {
	app := newTestApplication(t)
	request := httptest.NewRequest(http.MethodGet, "/projects/new", nil)
	recorder := httptest.NewRecorder()

	app.routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if recorder.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("unexpected content type %q", recorder.Header().Get("Content-Type"))
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "New Project") {
		t.Fatalf("expected draft project name in response")
	}
	if !strings.Contains(body, `selected>CEWE Fotobuch XL 30x30cm · Hardcover · Premium-Matt</option>`) {
		t.Fatal("expected the CEWE XL hardcover format to be selected by default")
	}
	if strings.Contains(body, "Square · 21 × 21 cm") {
		t.Fatal("retired format is offered to a new project")
	}
}

// TestCreateAndRenameProject verifies project persistence and picker updates.
func TestCreateAndRenameProject(t *testing.T) {
	app := newTestApplication(t)
	createForm := url.Values{
		"name":      {"Trip"},
		"format_id": {"1"},
	}
	request := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(createForm.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "/projects/1" {
		t.Fatalf("unexpected create response: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}

	updateForm := url.Values{
		"name":      {"Our Trip"},
		"format_id": {"1"},
	}
	request = httptest.NewRequest(http.MethodPost, "/projects/1", strings.NewReader(updateForm.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d", recorder.Code)
	}
	project, err := app.projects.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "Our Trip" {
		t.Fatalf("unexpected updated project: %#v", project)
	}
	if project.PageCount != 0 {
		t.Fatalf("expected a new project to have 0 pages, got %d", project.PageCount)
	}

	request = httptest.NewRequest(http.MethodGet, "/projects/1", nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if !strings.Contains(recorder.Body.String(), `<span class="project-name">Our Trip</span>`) {
		t.Fatalf("expected renamed project in picker")
	}
	if !strings.Contains(recorder.Body.String(), `selected>Square · 21 × 21 cm</option>`) {
		t.Fatal("expected the existing project's legacy format to stay selected")
	}
	if !strings.Contains(recorder.Body.String(), `<span>0 pages</span>`) {
		t.Fatalf("expected zero-page count in project picker")
	}
}

// TestCreateProjectValidation verifies invalid setup input is rendered with errors.
func TestCreateProjectValidation(t *testing.T) {
	app := newTestApplication(t)
	form := url.Values{
		"name":      {""},
		"format_id": {"999"},
	}
	request := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Enter a project name") {
		t.Fatalf("expected project name validation error")
	}
}

// TestCreateProjectValidationKeepsDraftInputSeparateFromHeader verifies presentation state.
func TestCreateProjectValidationKeepsDraftInputSeparateFromHeader(t *testing.T) {
	app := newTestApplication(t)
	name := strings.Repeat("a", 101)
	form := url.Values{
		"name":      {name},
		"format_id": {"1"},
	}
	request := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `<span class="project-name">New Project</span>`) {
		t.Fatalf("expected new-project header")
	}
	if !strings.Contains(body, `value="`+name+`"`) {
		t.Fatalf("expected submitted project name in form")
	}
}

// TestSetupPreview verifies the SVG endpoint uses the requested book format.
func TestSetupPreview(t *testing.T) {
	app := newTestApplication(t)
	request := httptest.NewRequest(http.MethodGet, "/setup/preview.svg?format_id=1", nil)
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if recorder.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("unexpected content type %q", recorder.Header().Get("Content-Type"))
	}
	previewer := app.previewer.(*stubPreviewer)
	if previewer.format.ID != 1 {
		t.Fatalf("unexpected preview format: %#v", previewer.format)
	}
}
