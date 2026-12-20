package projects_test

import (
	"errors"
	"path/filepath"
	"testing"

	"photobook/internal/db"
	"photobook/internal/projects"
)

// TestProjectsCreateUpdateAndList verifies project persistence behavior.
func TestProjectsCreateUpdateAndList(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	model := &projects.Projects{DB: database}
	projectList, err := model.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(projectList) != 0 {
		t.Fatalf("expected no projects, got %#v", projectList)
	}

	id, err := model.Create(projects.Project{
		Name:         "New Project",
		BookFormatID: 1,
		Style:        "default",
		PageCount:    0,
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := model.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "New Project" || created.PageCount != 0 {
		t.Fatalf("unexpected created project: %#v", created)
	}

	created.Name = "Renamed"
	if err := model.Update(created); err != nil {
		t.Fatal(err)
	}
	updated, err := model.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Renamed" {
		t.Fatalf("unexpected updated project: %#v", updated)
	}
}

// TestProjectsMissingRecord verifies missing projects return the sentinel error.
func TestProjectsMissingRecord(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	model := &projects.Projects{DB: database}
	if _, err := model.Get(999); !errors.Is(err, projects.ErrNoRecord) {
		t.Fatalf("expected ErrNoRecord, got %v", err)
	}
	if err := model.Update(projects.Project{ID: 999}); !errors.Is(err, projects.ErrNoRecord) {
		t.Fatalf("expected ErrNoRecord, got %v", err)
	}
}
