package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"photobook/internal/assignments"
	"photobook/internal/covers"
	"photobook/internal/db"
	"photobook/internal/layouts"
	"photobook/internal/photos"
	"photobook/internal/presets"
	"photobook/internal/printing"
	"photobook/internal/projects"
)

type stubPreviewer struct {
	format printing.BookFormat
}

// RenderPage records the requested format and returns a minimal SVG.
func (p *stubPreviewer) RenderPage(_ context.Context, format printing.BookFormat) ([]byte, error) {
	p.format = format
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), nil
}

// newTestApplication creates an isolated application with SQLite and templates.
func newTestApplication(t *testing.T) *application {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	templateCache, err := newTemplateCache()
	if err != nil {
		t.Fatal(err)
	}
	app := &application{
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		projects:  &projects.Projects{DB: database},
		formats:   &printing.BookFormats{DB: database},
		previewer: &stubPreviewer{},
		photos:    &photos.Store{DB: database, PhotoStorageDirectory: filepath.Join(t.TempDir(), "photos")},
		templates: templateCache,
	}
	app.presets, err = presets.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	app.assignments = &assignments.AssignmentStore{DB: database, PhotoStore: app.photos}
	app.layouts = &layouts.Store{DB: database}
	app.covers = &covers.Store{DB: database}
	app.layoutRenderer = &stubLayoutPreviewer{}
	app.coverRenderer = &stubCoverRenderer{}
	return app
}

type stubCoverRenderer struct {
	Cover printing.BookCover
	Err   error
}

// RenderCoverPreview records preview requests without requiring Typst.
func (r *stubCoverRenderer) RenderCoverPreview(_ context.Context, _ printing.BookFormat, cover printing.BookCover) ([]byte, error) {
	r.Cover = cover
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), r.Err
}

// RenderCover records PDF requests without requiring Typst.
func (r *stubCoverRenderer) RenderCover(_ context.Context, _ printing.BookFormat, cover printing.BookCover) ([]byte, error) {
	r.Cover = cover
	return []byte("%PDF-cover"), r.Err
}

type stubLayoutPreviewer struct {
	Calls     int
	Preview   layouts.Candidate
	BookPages []printing.BookPage
	BookErr   error
}

// RenderLayout records compilation requests without requiring Typst in handler unit tests.
func (p *stubLayoutPreviewer) RenderLayout(_ context.Context, _ printing.BookFormat, candidate layouts.Candidate, _ map[int][]byte) ([]byte, error) {
	p.Calls++
	p.Preview = candidate
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), nil
}

// RenderBook records export requests without requiring Typst in handler unit tests.
func (p *stubLayoutPreviewer) RenderBook(_ context.Context, _ printing.BookFormat, pages []printing.BookPage) ([]byte, error) {
	p.BookPages = pages
	return []byte("%PDF-test"), p.BookErr
}

// TestHomeRedirectsToLatestProject verifies empty and populated landing behavior.
func TestHomeRedirectsToLatestProject(t *testing.T) {
	app := newTestApplication(t)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	recorder := httptest.NewRecorder()

	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "/projects/new" {
		t.Fatalf("unexpected empty redirect: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}

	for _, name := range []string{"First", "Latest"} {
		if _, err := app.projects.Create(projects.Project{Name: name, BookFormatID: 1, Style: "default"}); err != nil {
			t.Fatal(err)
		}
	}
	request = httptest.NewRequest(http.MethodGet, "/", nil)
	recorder = httptest.NewRecorder()
	app.routes().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "/projects/2" {
		t.Fatalf("unexpected latest-project redirect: %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
}
