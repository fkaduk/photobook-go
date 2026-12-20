// Package projects manages persisted photobook projects.
package projects

import (
	"database/sql"
	"errors"
	"time"
)

var ErrNoRecord = errors.New("projects: no matching record found")

type Project struct {
	ID                    int
	Name                  string
	BookFormatID          int
	Style                 string
	PageCount             int
	OrdinaryPhotosPerPage int
	Created               time.Time
	Updated               time.Time
}

type Projects struct {
	DB *sql.DB
}

// Create persists a project and returns its generated ID.
func (p *Projects) Create(project Project) (int, error) {
	insertResult, err := p.DB.Exec(`
		INSERT INTO projects (name, book_format_id, style, page_count)
		VALUES (?, ?, ?, ?)`,
		project.Name,
		project.BookFormatID,
		project.Style,
		project.PageCount,
	)
	if err != nil {
		return 0, err
	}
	projectID, err := insertResult.LastInsertId()
	return int(projectID), err
}

// Get returns the project with the given ID.
func (p *Projects) Get(projectID int) (Project, error) {
	return scanProject(p.DB.QueryRow(`
		SELECT id, name, book_format_id, style, page_count, assignment_density, created, updated
		FROM projects
		WHERE id = ?`, projectID))
}

// List returns all projects in stable ID order.
func (p *Projects) List() ([]Project, error) {
	rows, err := p.DB.Query(`
		SELECT id, name, book_format_id, style, page_count, assignment_density, created, updated
		FROM projects
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	projects := []Project{}
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	return projects, rows.Err()
}

// Update replaces setup fields; assignment operations own page count and assignment preferences.
func (p *Projects) Update(project Project) error {
	updateResult, err := p.DB.Exec(`
		UPDATE projects
		SET name = ?, book_format_id = ?, style = ?, updated = CURRENT_TIMESTAMP
		WHERE id = ?`,
		project.Name,
		project.BookFormatID,
		project.Style,
		project.ID,
	)
	if err != nil {
		return err
	}
	updatedRows, err := updateResult.RowsAffected()
	if err != nil {
		return err
	}
	if updatedRows == 0 {
		return ErrNoRecord
	}
	return nil
}

type rowScanner interface {
	Scan(...any) error
}

// scanProject maps a database row to a Project and normalizes missing records.
func scanProject(row rowScanner) (Project, error) {
	var project Project
	err := row.Scan(
		&project.ID,
		&project.Name,
		&project.BookFormatID,
		&project.Style,
		&project.PageCount,
		&project.OrdinaryPhotosPerPage,
		&project.Created,
		&project.Updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNoRecord
	}
	return project, err
}
