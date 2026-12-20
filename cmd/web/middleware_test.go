package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestRequireSameOriginRejectsCrossOriginPost verifies browser writes cannot cross origins.
func TestRequireSameOriginRejectsCrossOriginPost(t *testing.T) {
	app := newTestApplication(t)
	form := url.Values{
		"name":      {"Cross-origin project"},
		"format_id": {"1"},
	}
	request := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Origin", "https://example.com")
	recorder := httptest.NewRecorder()

	app.routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", recorder.Code)
	}
	projects, err := app.projects.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 0 {
		t.Fatalf("expected no projects, got %#v", projects)
	}
}
