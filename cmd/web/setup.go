package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"photobook/internal/presets"
	"photobook/internal/printing"
	projectmodel "photobook/internal/projects"
	"photobook/internal/validator"
)

type setupForm struct {
	Name     string
	FormatID int
	validator.Validator
}

type setupPageData struct {
	ProjectName        string
	ProjectID          int
	Projects           []projectmodel.Project
	ActiveStep         workflowStep
	FormAction         string
	ProjectForm        setupForm
	Formats            []printing.BookFormat
	PresetProviders    []presets.Summary
	HasPhotos          bool
	HasIncludedPhotos  bool
	CanProceedToLayout bool
	PageCount          int
}

// projectNew renders an unsaved project with setup defaults.
func (app *application) projectNew(w http.ResponseWriter, r *http.Request) {
	formats, err := app.formats.ListForSetup(0)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	formatID := 0
	if len(formats) > 0 {
		formatID = formats[0].ID
	}
	form := setupForm{Name: "New Project", FormatID: formatID}
	app.renderSetup(w, r, http.StatusOK, setupPageData{
		ActiveStep:  stepSetup,
		ProjectName: "New Project",
		FormAction:  "/projects",
		ProjectForm: form,
		Formats:     formats,
	})
}

// projectView renders setup for the project identified by the request path.
func (app *application) projectView(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	formats, err := app.formats.ListForSetup(project.BookFormatID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	form := setupForm{Name: project.Name, FormatID: project.BookFormatID}
	app.renderSetup(w, r, http.StatusOK, setupPageData{
		ActiveStep:  stepSetup,
		ProjectName: project.Name,
		ProjectID:   project.ID,
		FormAction:  "/projects/" + strconv.Itoa(project.ID),
		ProjectForm: form,
		Formats:     formats,
	})
}

// projectCreate validates setup input and persists a new zero-page project.
func (app *application) projectCreate(w http.ResponseWriter, r *http.Request) {
	form, format, ok := app.parseSetupForm(w, r)
	if !ok {
		return
	}
	if !form.Valid() {
		formats, err := app.formats.ListForSetup(0)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		app.renderSetup(w, r, http.StatusUnprocessableEntity, setupPageData{
			ActiveStep:  stepSetup,
			ProjectName: "New Project",
			FormAction:  "/projects",
			ProjectForm: form,
			Formats:     formats,
		})
		return
	}

	projectID, err := app.projects.Create(projectmodel.Project{
		Name:         strings.TrimSpace(form.Name),
		BookFormatID: format.ID,
		Style:        "default",
		PageCount:    0,
	})
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.Itoa(projectID), http.StatusSeeOther)
}

// projectUpdate validates setup input and updates an existing project.
func (app *application) projectUpdate(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	form, format, ok := app.parseSetupForm(w, r)
	if !ok {
		return
	}
	if !form.Valid() {
		formats, err := app.formats.ListForSetup(project.BookFormatID)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		app.renderSetup(w, r, http.StatusUnprocessableEntity, setupPageData{
			ActiveStep:  stepSetup,
			ProjectName: project.Name,
			ProjectID:   project.ID,
			FormAction:  "/projects/" + strconv.Itoa(project.ID),
			ProjectForm: form,
			Formats:     formats,
		})
		return
	}

	project.Name = strings.TrimSpace(form.Name)
	project.BookFormatID = format.ID
	project.Style = "default"
	if err := app.projects.Update(project); err != nil {
		if errors.Is(err, projectmodel.ErrNoRecord) {
			app.clientError(w, http.StatusNotFound)
		} else {
			app.serverError(w, r, err)
		}
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.Itoa(project.ID), http.StatusSeeOther)
}

// setupPreview renders the selected book format as a Typst-generated SVG.
func (app *application) setupPreview(w http.ResponseWriter, r *http.Request) {
	formatID, err := strconv.Atoi(r.URL.Query().Get("format_id"))
	if err != nil || formatID < 1 {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	format, err := app.formats.Get(formatID)
	if err != nil {
		if errors.Is(err, printing.ErrNoRecord) {
			app.clientError(w, http.StatusNotFound)
		} else {
			app.serverError(w, r, err)
		}
		return
	}

	svg, err := app.previewer.RenderPage(r.Context(), format)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	w.Write(svg)
}

// parseSetupForm parses and validates submitted project setup fields.
func (app *application) parseSetupForm(w http.ResponseWriter, r *http.Request) (setupForm, printing.BookFormat, bool) {
	if err := r.ParseForm(); err != nil {
		app.clientError(w, http.StatusBadRequest)
		return setupForm{}, printing.BookFormat{}, false
	}
	formatID, _ := strconv.Atoi(r.PostForm.Get("format_id"))
	form := setupForm{
		Name:     r.PostForm.Get("name"),
		FormatID: formatID,
	}
	form.CheckField(validator.NotBlank(form.Name), "name", "Enter a project name")
	form.CheckField(validator.MaxChars(form.Name, 100), "name", "Project name must be 100 characters or fewer")

	format, err := app.formats.Get(formatID)
	if err != nil {
		if errors.Is(err, printing.ErrNoRecord) {
			form.AddFieldError("format_id", "Choose a valid book format")
			return form, printing.BookFormat{}, true
		}
		app.serverError(w, r, err)
		return setupForm{}, printing.BookFormat{}, false
	}
	return form, format, true
}

// renderSetup loads picker data and renders the setup page.
func (app *application) renderSetup(w http.ResponseWriter, r *http.Request, responseStatus int, pageData setupPageData) {
	pageData.PresetProviders = app.presets.List()
	if pageData.ProjectID != 0 {
		project, err := app.projects.Get(pageData.ProjectID)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		pageData.PageCount = project.PageCount
		hasIncludedPhotos, err := app.photos.HasIncludedPhotos(pageData.ProjectID)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		pageData.HasIncludedPhotos = hasIncludedPhotos
		pageData.HasPhotos = hasIncludedPhotos
		if !hasIncludedPhotos {
			pageData.HasPhotos, err = app.photos.HasPhotos(pageData.ProjectID)
			if err != nil {
				app.serverError(w, r, err)
				return
			}
		}
		book, err := app.assignments.LoadBook(pageData.ProjectID)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		pageData.CanProceedToLayout = book.ReadyForLayout()
	}
	projectList, err := app.projects.List()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	pageData.Projects = projectList
	app.render(w, r, responseStatus, "setup.html", pageData)
}
