package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"photobook/internal/assignments"
	"photobook/internal/photos"
	"photobook/internal/projects"
)

type spreadData struct {
	Left  assignments.Page
	Right *assignments.Page
}
type assignPageData struct {
	ProjectName         string
	ProjectID           int
	Projects            []projects.Project
	ActiveStep          workflowStep
	Book                assignments.Book
	Spreads             []spreadData
	NeedsInitialization bool
	CanProceedToLayout  bool
	Error               string
	IsHTMXFragment      bool
}

type bookPageData struct {
	Page      assignments.Page
	ProjectID int
}
type assignmentPhotoData struct {
	Photo    photos.Photo
	IsInTray bool
}

func newBookPageData(page assignments.Page, projectID int) bookPageData {
	return bookPageData{page, projectID}
}

func newAssignmentPhotoData(photo photos.Photo, isInTray bool) assignmentPhotoData {
	return assignmentPhotoData{photo, isInTray}
}

// assignView shows saved state; initial creation is a separate POST, including bookmarked visits.
func (app *application) assignView(w http.ResponseWriter, r *http.Request) {
	project, ok := app.assignmentProjectFromPath(w, r)
	if !ok {
		return
	}
	app.renderAssignment(w, r, http.StatusOK, project, "")
}

// renderAssignment returns the overview fragment to HTMX and the full page otherwise.
func (app *application) renderAssignment(w http.ResponseWriter, r *http.Request, responseStatus int, project projects.Project, errorMessage string) {
	book, err := app.assignments.LoadBook(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	projectPickerItems, err := app.projects.List()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	spreads := []spreadData{}
	assignedCount := 0
	for _, page := range book.Pages {
		assignedCount += len(page.Photos)
	}
	for i := 0; i < len(book.Pages); {
		spread := spreadData{Left: book.Pages[i]}
		i++
		if spread.Left.Number != 1 && i < len(book.Pages) {
			spread.Right = &book.Pages[i]
			i++
		}
		spreads = append(spreads, spread)
	}
	// Only entry GETs request automatic creation. Editing the last assignment must
	// leave the current screen editable until the user revisits Assign.
	needsInitialization := r.Method == http.MethodGet && assignedCount == 0 && len(book.UnassignedPhotos) > 0
	pageData := assignPageData{ProjectName: project.Name, ProjectID: project.ID, Projects: projectPickerItems, ActiveStep: stepAssign, Book: book, Spreads: spreads, NeedsInitialization: needsInitialization, CanProceedToLayout: book.ReadyForLayout(), Error: errorMessage, IsHTMXFragment: r.Header.Get("HX-Request") == "true"}
	w.Header().Add("Vary", "HX-Request")
	w.Header().Set("Cache-Control", "no-store")
	templateName := "base"
	if r.Header.Get("HX-Request") == "true" {
		templateName = "assignment-board"
	}
	app.renderTemplate(w, r, responseStatus, "assign.html", templateName, pageData)
}

// assignInitialize rebuilds when no photos are assigned before navigating to the overview.
func (app *application) assignInitialize(w http.ResponseWriter, r *http.Request) {
	project, ok := app.assignmentProjectFromPath(w, r)
	if !ok {
		return
	}
	app.finishAssignment(w, r, project, app.assignments.AutoAssignIfUnassigned(project.ID))
}

// assignAuto explicitly discards previous pages and manual adjustments in a fresh deterministic run.
func (app *application) assignAuto(w http.ResponseWriter, r *http.Request) {
	project, ok := app.assignmentProjectFromPath(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	ordinaryPhotosPerPage, err := strconv.Atoi(r.PostForm.Get("density"))
	if err != nil || ordinaryPhotosPerPage < assignments.MinOrdinaryPhotosPerPage || ordinaryPhotosPerPage > assignments.MaxOrdinaryPhotosPerPage {
		if r.Header.Get("HX-Request") == "true" {
			app.clientError(w, http.StatusUnprocessableEntity)
		} else {
			app.renderAssignment(w, r, http.StatusUnprocessableEntity, project, "Density must be between 1 and 8.")
		}
		return
	}
	app.finishAssignment(w, r, project, app.assignments.AutoAssign(project.ID, ordinaryPhotosPerPage))
}

// assignPageAction dispatches actions on an existing project-owned book page.
func (app *application) assignPageAction(w http.ResponseWriter, r *http.Request) {
	project, ok := app.assignmentProjectFromPath(w, r)
	if !ok {
		return
	}
	pageID, err := strconv.Atoi(r.PathValue("pageID"))
	if err != nil || pageID < 1 {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	switch r.PathValue("action") {
	case "remove":
		err = app.assignments.RemovePage(project.ID, pageID)
	case "split":
		err = app.assignments.SplitPage(project.ID, pageID)
	default:
		app.clientError(w, http.StatusNotFound)
		return
	}
	app.finishAssignment(w, r, project, err)
}

// assignPhotoAction handles native forms and drag-enhanced assign, move, unassign or omit operations.
func (app *application) assignPhotoAction(w http.ResponseWriter, r *http.Request) {
	project, ok := app.assignmentProjectFromPath(w, r)
	if !ok {
		return
	}
	photoID, err := strconv.Atoi(r.PathValue("photoID"))
	if err != nil || photoID < 1 {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	switch r.PathValue("action") {
	case "place":
		pageID, parseErr := strconv.Atoi(r.PostForm.Get("page_id"))
		if r.PostForm.Get("page_id") == "" {
			number, numberErr := strconv.Atoi(r.PostForm.Get("page_number"))
			if numberErr != nil || number < 1 {
				app.clientError(w, http.StatusBadRequest)
				return
			}
			pageID, parseErr = app.assignments.GetPageIDByNumber(project.ID, number)
		}
		if parseErr != nil || pageID < 1 {
			app.clientError(w, http.StatusBadRequest)
			return
		}
		err = app.assignments.AssignPhotoToPage(project.ID, pageID, photoID)
	case "unassign":
		err = app.assignments.UnassignPhoto(project.ID, photoID)
	case "omit":
		err = app.photos.SetFlag(project.ID, photoID, "excluded", true)
	default:
		app.clientError(w, http.StatusNotFound)
		return
	}
	app.finishAssignment(w, r, project, err)
}

// assignmentProjectFromPath rejects assignment access until a photo has been imported.
func (app *application) assignmentProjectFromPath(w http.ResponseWriter, r *http.Request) (projects.Project, bool) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return projects.Project{}, false
	}
	hasImportedPhotos, err := app.photos.HasPhotos(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return projects.Project{}, false
	}
	if !hasImportedPhotos {
		http.Redirect(w, r, fmt.Sprintf("/projects/%d/import", project.ID), http.StatusSeeOther)
		return projects.Project{}, false
	}
	return project, true
}

// finishAssignment renders changed state to HTMX or uses a redirect for native form success.
func (app *application) finishAssignment(w http.ResponseWriter, r *http.Request, project projects.Project, err error) {
	if err != nil {
		if errors.Is(err, assignments.ErrNoRecord) {
			app.clientError(w, http.StatusNotFound)
			return
		}
		app.logger.Error("assignment action", "project_id", project.ID, "error", err)
		if r.Header.Get("HX-Request") == "true" {
			app.clientError(w, http.StatusInternalServerError)
			return
		}
		status := http.StatusInternalServerError
		if errors.Is(err, assignments.ErrOmitted) {
			status = http.StatusUnprocessableEntity
		}
		app.renderAssignment(w, r, status, project, "The assignment could not be completed. Check that the photo is included and the page still exists.")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		app.renderAssignment(w, r, http.StatusOK, project, "")
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/projects/%d/assign", project.ID), http.StatusSeeOther)
}
