package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"photobook/internal/photos"
	"photobook/internal/projects"
)

type editPageData struct {
	ProjectID          int
	ProjectName        string
	PageCount          int
	Projects           []projects.Project
	ActiveStep         workflowStep
	HasPhotos          bool
	HasIncludedPhotos  bool
	CanProceedToLayout bool
	Photos             []photos.Photo
	Photo              photos.Photo
	Edit               photos.Edit
	Error              string
}

// editView opens the selected photo, or the first imported photo if none was specified.
func (app *application) editView(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	photoID := 0
	if value := r.URL.Query().Get("photo"); value != "" {
		var err error
		photoID, err = strconv.Atoi(value)
		if err != nil || photoID < 1 {
			app.clientError(w, http.StatusNotFound)
			return
		}
	}
	app.renderEdit(w, r, project, photoID, http.StatusOK, "")
}

// renderEdit shows the editor without initializing or changing assignment state.
func (app *application) renderEdit(w http.ResponseWriter, r *http.Request, project projects.Project, photoID, status int, message string) {
	projectPhotos, err := app.photos.List(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if len(projectPhotos) == 0 && photoID == 0 {
		http.Redirect(w, r, fmt.Sprintf("/projects/%d/import", project.ID), http.StatusSeeOther)
		return
	}
	if photoID == 0 {
		photoID = projectPhotos[0].ID
	}
	photo, err := app.photos.Get(project.ID, photoID)
	if errors.Is(err, photos.ErrNoRecord) {
		app.clientError(w, http.StatusNotFound)
		return
	}
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	edit, err := app.photos.CurrentEdit(project.ID, photoID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	projectList, err := app.projects.List()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	book, err := app.assignments.LoadBook(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	app.render(w, r, status, "edit.html", editPageData{
		ProjectID: project.ID, ProjectName: project.Name, PageCount: project.PageCount,
		Projects: projectList, ActiveStep: stepEdit, HasPhotos: true,
		HasIncludedPhotos: hasIncludedPhotos(projectPhotos), CanProceedToLayout: book.ReadyForLayout(),
		Photos: projectPhotos, Photo: photo, Edit: edit, Error: message,
	})
}

// editPhotoAction saves or resets the crop and rotation of an owned photo.
func (app *application) editPhotoAction(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	photoID, err := strconv.Atoi(r.PathValue("photoID"))
	if err != nil || photoID < 1 {
		app.clientError(w, http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	switch r.PostForm.Get("action") {
	case "save":
		var edit photos.Edit
		edit, err = parsePhotoEdit(r)
		if err == nil {
			err = app.photos.SaveEdit(project.ID, photoID, edit)
		}
	case "reset":
		err = app.photos.SaveEdit(project.ID, photoID, photos.DefaultEdit())
	default:
		app.clientError(w, http.StatusBadRequest)
		return
	}
	switch {
	case err == nil:
		http.Redirect(w, r, fmt.Sprintf("/projects/%d/edit?photo=%d", project.ID, photoID), http.StatusSeeOther)
	case errors.Is(err, photos.ErrNoRecord):
		app.clientError(w, http.StatusNotFound)
	case errors.Is(err, photos.ErrInvalidEdit):
		app.renderEdit(w, r, project, photoID, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, photos.ErrEditConflict):
		app.renderEdit(w, r, project, photoID, http.StatusConflict, "An edit changed while saving. The current saved settings are shown below; try again.")
	default:
		app.serverError(w, r, err)
	}
}

// parsePhotoEdit parses numeric form controls, with geometry and ranges validated by the photo store.
func parsePhotoEdit(r *http.Request) (photos.Edit, error) {
	var edit photos.Edit
	for _, field := range []struct {
		name  string
		value *int
	}{
		{"rotation", &edit.Rotation}, {"crop_x", &edit.CropX}, {"crop_y", &edit.CropY},
		{"crop_w", &edit.CropW}, {"crop_h", &edit.CropH},
	} {
		value, err := strconv.Atoi(r.PostForm.Get(field.name))
		if err != nil {
			return photos.Edit{}, fmt.Errorf("%w: %s must be a whole number", photos.ErrInvalidEdit, field.name)
		}
		*field.value = value
	}
	return edit, nil
}

// editOriginal serves the unedited camera-oriented thumbnail for the crop canvas.
func (app *application) editOriginal(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	photoID, err := strconv.Atoi(r.PathValue("photoID"))
	if err != nil || photoID < 1 {
		app.clientError(w, http.StatusNotFound)
		return
	}
	thumbnail, err := app.photos.OriginalThumbnail(project.ID, photoID)
	if errors.Is(err, photos.ErrNoRecord) {
		app.clientError(w, http.StatusNotFound)
		return
	}
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, r, "original.png", time.Time{}, bytes.NewReader(thumbnail))
}
