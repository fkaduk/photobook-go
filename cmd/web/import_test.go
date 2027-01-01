package main

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"photobook/internal/photos"
	"photobook/internal/projects"
)

// newImportProject persists the project required by import endpoints.
func newImportProject(t *testing.T, app *application) int {
	t.Helper()
	id, err := app.projects.Create(projects.Project{Name: "Import", BookFormatID: 1, Style: "default"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestUploadPartialSuccess verifies corrupt files do not discard successfully imported images.
func TestUploadPartialSuccess(t *testing.T) {
	app := newTestApplication(t)
	id := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, file := range []struct {
		name string
		data []byte
	}{{"valid.png", samples[0].Data}, {"corrupt.jpg", []byte("broken")}, {"duplicate.png", samples[0].Data}} {
		part, err := writer.CreateFormFile("photos", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(file.data); err != nil {
			t.Fatal(err)
		}
	}
	writer.Close()
	request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos", id), &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "import-errors") || !strings.Contains(recorder.Body.String(), "corrupt.jpg") {
		t.Fatal("missing partial feedback")
	}
	importedPhotos, err := app.photos.List(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(importedPhotos) != 1 {
		t.Fatalf("expected one image: %#v", importedPhotos)
	}
}

// TestUploadBatchLimit verifies excess files are rejected after the allowed batch is processed.
func TestUploadBatchLimit(t *testing.T) {
	app := newTestApplication(t)
	id := newImportProject(t, app)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i := 0; i < 10_001; i++ {
		part, err := writer.CreateFormFile("photos", fmt.Sprintf("bad-%d.jpg", i))
		if err != nil {
			t.Fatal(err)
		}
		part.Write([]byte("bad"))
	}
	writer.Close()
	request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos", id), &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), "Only the first 10,000 files were processed") {
		t.Fatalf("unexpected batch result: %d", recorder.Code)
	}
}

// TestPhotoActionsAndIsolation verifies gallery-preserving mutations and cross-project rejection.
func TestPhotoActionsAndIsolation(t *testing.T) {
	app := newTestApplication(t)
	id := newImportProject(t, app)
	other := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.photos.Import(id, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	importedPhotos, err := app.photos.List(id)
	if err != nil {
		t.Fatal(err)
	}
	photo := importedPhotos[0]
	for _, action := range []string{"favorite", "excluded"} {
		request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos/%d/%s?view=gallery", id, photo.ID, action), strings.NewReader("value=on"))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		app.routes().ServeHTTP(recorder, request)
		if recorder.Code != 303 || recorder.Header().Get("Location") != fmt.Sprintf("/projects/%d/import?view=gallery", id) {
			t.Fatalf("bad action response: %d", recorder.Code)
		}
	}
	request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos/%d/cover", id, photo.ID), strings.NewReader("value=on"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("select non-square cover photo: %d", recorder.Code)
	}
	selected, err := app.photos.Get(id, photo.ID)
	if err != nil || !selected.Cover || !selected.Excluded {
		t.Fatalf("cover photo should be reserved and excluded from the interior: %+v, %v", selected, err)
	}
	request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos/%d/cover", other, photo.ID), strings.NewReader("value=on"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("cross-project cover selection: %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/projects/%d/photos/%d/thumbnail", other, photo.ID), nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != 404 {
		t.Fatalf("cross-project thumbnail: %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos/%d/remove", id, photo.ID), nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != 303 {
		t.Fatalf("remove response: %d", recorder.Code)
	}
}

// TestPhotoControlFragments verifies HTMX receives only the persisted control, not a page or redirect.
func TestPhotoControlFragments(t *testing.T) {
	app := newTestApplication(t)
	id := newImportProject(t, app)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.photos.Import(id, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	importedPhotos, err := app.photos.List(id)
	if err != nil {
		t.Fatal(err)
	}
	photo := importedPhotos[0]
	for _, test := range []struct{ action, class, pressed string }{
		{"favorite", "photo-star", "true"},
		{"excluded", "photo-inclusion", "false"},
	} {
		t.Run(test.action, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos/%d/%s?view=gallery", id, photo.ID, test.action), strings.NewReader("value=on"))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.Header.Set("HX-Request", "true")
			recorder := httptest.NewRecorder()
			app.routes().ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK || recorder.Header().Get("Location") != "" {
				t.Fatalf("unexpected fragment response: %d", recorder.Code)
			}
			body := recorder.Body.String()
			if !strings.Contains(body, `class="`+test.class+`"`) || !strings.Contains(body, `aria-pressed="`+test.pressed+`"`) || !strings.Contains(body, "?view=gallery") {
				t.Fatalf("missing persisted control: %s", body)
			}
			if strings.Contains(body, "<html") || strings.Contains(body, "<img") {
				t.Fatalf("fragment would recreate the page or thumbnail: %s", body)
			}
			if recorder.Header().Get("Vary") != "HX-Request" {
				t.Fatal("missing request-variant header")
			}
		})
	}
	if _, err := app.photos.DB.Exec(`CREATE TRIGGER fail_flag BEFORE UPDATE ON photos BEGIN SELECT RAISE(ABORT,'test flag failure'); END`); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/photos/%d/favorite", id, photo.ID), strings.NewReader("value=off"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("HX-Request", "true")
	recorder := httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected failed partial write: %d", recorder.Code)
	}
	updated, err := app.photos.Get(id, photo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Favorite {
		t.Fatal("failed write changed the flag")
	}
}
