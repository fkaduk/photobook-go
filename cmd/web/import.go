package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"photobook/internal/covers"
	"photobook/internal/photos"
	"photobook/internal/projects"
)

type importPageData struct {
	ProjectName        string
	ProjectID          int
	Projects           []projects.Project
	ActiveStep         workflowStep
	Photos             []photos.Photo
	HasIncludedPhotos  bool
	CanProceedToLayout bool
	PageCount          int
	IsGalleryView      bool
	CoverWidthMM       float64
	CoverHeightMM      float64
	Errors             []string
}

type photoControlData struct {
	Photo         photos.Photo
	IsGalleryView bool
	CoverEligible bool
}

func newPhotoControlData(photo photos.Photo, isGalleryView bool, coverWidthMM, coverHeightMM float64) photoControlData {
	return photoControlData{Photo: photo, IsGalleryView: isGalleryView, CoverEligible: covers.PhotoEligible(coverWidthMM, coverHeightMM, photo.Width, photo.Height)}
}

// importView renders project-owned photos and upload controls.
func (app *application) importView(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	app.renderImport(w, r, http.StatusOK, project, nil)
}

// renderImport loads persisted photo and picker data after any import action.
func (app *application) renderImport(w http.ResponseWriter, r *http.Request, responseStatus int, project projects.Project, failureMessages []string) {
	projectPhotos, err := app.photos.List(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	projectPickerItems, err := app.projects.List()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	book, err := app.assignments.LoadBook(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	format, err := app.formats.Get(project.BookFormatID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.render(w, r, responseStatus, "import.html", importPageData{
		ProjectID:   project.ID,
		PageCount:   project.PageCount,
		ProjectName: project.Name,
		Projects:    projectPickerItems,
		ActiveStep:  stepImport,
		Photos:      projectPhotos, HasIncludedPhotos: hasIncludedPhotos(projectPhotos), CanProceedToLayout: book.ReadyForLayout(), IsGalleryView: r.URL.Query().Get("view") == "gallery", CoverWidthMM: format.WidthMM, CoverHeightMM: format.HeightMM,
		Errors: failureMessages,
	})
}

// hasIncludedPhotos reports whether imported state can progress to assignment.
func hasIncludedPhotos(projectPhotos []photos.Photo) bool {
	for _, photo := range projectPhotos {
		if !photo.Excluded {
			return true
		}
	}
	return false
}

type importResult struct {
	importedPhotoCount int
	failureMessages    []string
	hasCriticalFailure bool
}

// importFile records recoverable image failures and stops a batch on storage failures.
func (app *application) importFile(projectID int, filename string, photoReader io.Reader, importOutcome *importResult) bool {
	err := app.photos.Import(projectID, filename, photoReader)
	if err == nil {
		importOutcome.importedPhotoCount++
		return true
	}
	if errors.Is(err, photos.ErrDuplicate) {
		app.logger.Info("skip duplicate photo", "project_id", projectID, "filename", filename)
		return true
	}
	var invalid *photos.InvalidImageError
	if errors.As(err, &invalid) {
		importOutcome.failureMessages = append(importOutcome.failureMessages, filename+": "+invalid.Reason)
		return true
	}
	app.logger.Error("import photo", "project_id", projectID, "filename", filename, "error", err)
	importOutcome.hasCriticalFailure = true
	importOutcome.failureMessages = append(importOutcome.failureMessages, filename+": storage failed; processing stopped. Earlier imported photos remain saved.")
	return false
}

// finishImport renders failures when needed and keeps successful imports quiet.
func (app *application) finishImport(w http.ResponseWriter, r *http.Request, project projects.Project, importOutcome importResult) {
	if len(importOutcome.failureMessages) == 0 && !importOutcome.hasCriticalFailure {
		app.renderImport(w, r, http.StatusOK, project, nil)
		return
	}
	responseStatus := http.StatusOK
	if importOutcome.importedPhotoCount == 0 {
		responseStatus = http.StatusUnprocessableEntity
	}
	if importOutcome.hasCriticalFailure {
		responseStatus = http.StatusInternalServerError
	}
	app.renderImport(w, r, responseStatus, project, importOutcome.failureMessages)
}

// photoUpload enforces the batch limit without buffering the entire multipart body.
func (app *application) photoUpload(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(15 * time.Minute)
	if err := controller.SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		app.serverError(w, r, err)
		return
	}
	if err := controller.SetWriteDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		app.serverError(w, r, err)
		return
	}
	// Tests may not support deadlines; real net/http connections do.
	// Reserve multipart framing space for every file, including a full-size batch.
	r.Body = http.MaxBytesReader(w, r.Body, int64(photos.MaxBatchFiles)*(photos.MaxFileSize+1024))
	multipartReader, err := r.MultipartReader()
	importOutcome := importResult{}
	if err != nil {
		importOutcome.failureMessages = append(importOutcome.failureMessages, "Select JPEG or PNG files to upload.")
		app.finishImport(w, r, project, importOutcome)
		return
	}
	count := 0
	for {
		part, err := multipartReader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			importOutcome.failureMessages = append(importOutcome.failureMessages, "Upload interrupted or batch exceeds its size limit. Earlier imported photos remain saved.")
			break
		}
		if part.FileName() == "" || part.FormName() != "photos" {
			importOutcome.failureMessages = append(importOutcome.failureMessages, "Unexpected upload field.")
			break
		}
		count++
		if count > photos.MaxBatchFiles {
			importOutcome.failureMessages = append(importOutcome.failureMessages, "Only the first 10,000 files were processed.")
			break
		}
		if !app.importFile(project.ID, part.FileName(), part, &importOutcome) {
			break
		}
		if err := part.Close(); err != nil {
			importOutcome.failureMessages = append(importOutcome.failureMessages, "Could not finish reading upload.")
			break
		}
	}
	if count == 0 && len(importOutcome.failureMessages) == 0 {
		importOutcome.failureMessages = append(importOutcome.failureMessages, "Choose at least one photo.")
	}
	app.finishImport(w, r, project, importOutcome)
}

// photoDemo imports deterministic small artwork through the same storage pipeline.
func (app *application) photoDemo(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	demoPhotos, err := photos.GenerateDemoPhotos()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	importOutcome := importResult{}
	for _, demoPhoto := range demoPhotos {
		if !app.importFile(project.ID, demoPhoto.Name, bytes.NewReader(demoPhoto.Data), &importOutcome) {
			break
		}
	}
	app.finishImport(w, r, project, importOutcome)
}

// photoAction returns a changed control to HTMX or redirects native form submissions.
func (app *application) photoAction(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	photoID, err := strconv.Atoi(r.PathValue("photoID"))
	if err != nil || photoID < 1 {
		app.clientError(w, http.StatusNotFound)
		return
	}
	if err := r.ParseForm(); err != nil {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	action := r.PathValue("action")
	isHTMXFragment := r.Header.Get("HX-Request") == "true" && (action == "favorite" || action == "excluded" || action == "cover")
	w.Header().Add("Vary", "HX-Request")
	w.Header().Set("Cache-Control", "no-store")
	if action == "remove" {
		err = app.photos.Remove(project.ID, photoID)
	} else if action == "cover" {
		if r.PostForm.Get("value") == "on" {
			photo, getErr := app.photos.Get(project.ID, photoID)
			if getErr != nil {
				err = getErr
			} else {
				format, formatErr := app.formats.Get(project.BookFormatID)
				if formatErr != nil {
					err = formatErr
				} else if !covers.PhotoEligible(format.WidthMM, format.HeightMM, photo.Width, photo.Height) {
					err = covers.ErrIneligiblePhoto
				} else {
					err = app.covers.SelectPhoto(project.ID, photoID, project.Name)
				}
			}
		} else {
			selected, selectErr := app.covers.IsCoverPhoto(project.ID, photoID)
			if selectErr != nil {
				err = selectErr
			} else if !selected {
				err = photos.ErrNoRecord
			} else {
				err = app.covers.ClearPhoto(project.ID)
			}
		}
	} else if action == "favorite" || action == "excluded" {
		err = app.photos.SetFlag(project.ID, photoID, action, r.PostForm.Get("value") == "on")
	} else {
		app.clientError(w, http.StatusNotFound)
		return
	}
	if err != nil {
		if errors.Is(err, photos.ErrNoRecord) || errors.Is(err, covers.ErrNoPhoto) {
			app.clientError(w, http.StatusNotFound)
		} else if errors.Is(err, covers.ErrIneligiblePhoto) {
			http.Error(w, "Choose a photo whose aspect ratio is within 15% of the cover.", http.StatusUnprocessableEntity)
		} else if errors.Is(err, photos.ErrCoverPhoto) {
			http.Error(w, "Clear the cover selection before including this photo in the book.", http.StatusConflict)
		} else {
			app.logger.Error("photo action", "error", err)
			if isHTMXFragment {
				// HTMX keeps the original control on failure and displays an inline error.
				app.clientError(w, http.StatusInternalServerError)
			} else {
				app.renderImport(w, r, http.StatusInternalServerError, project, []string{"The photo action could not be completed. Please try again."})
			}
		}
		return
	}
	if isHTMXFragment {
		if action == "cover" {
			w.Header().Set("HX-Refresh", "true")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		photo, err := app.photos.Get(project.ID, photoID)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		templateName := "photo-favorite"
		if action == "excluded" {
			templateName = "photo-inclusion"
			hasIncluded, err := app.photos.HasIncludedPhotos(project.ID)
			if err != nil {
				app.serverError(w, r, err)
				return
			}
			// Reload when assignment availability changes so workflow controls stay accurate.
			if !hasIncluded || r.PostForm.Get("value") == "off" {
				w.Header().Set("HX-Refresh", "true")
			}
		}
		format, err := app.formats.Get(project.BookFormatID)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		app.renderTemplate(w, r, http.StatusOK, "import.html", templateName, newPhotoControlData(photo, r.URL.Query().Get("view") == "gallery", format.WidthMM, format.HeightMM))
		return
	}
	redirectURL := fmt.Sprintf("/projects/%d/import", project.ID)
	if r.URL.Query().Get("view") == "gallery" {
		redirectURL += "?view=gallery"
	}
	http.Redirect(w, r, redirectURL, http.StatusSeeOther)
}

// photoThumbnail serves only images owned by the project in the route.
func (app *application) photoThumbnail(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	photoID, err := strconv.Atoi(r.PathValue("photoID"))
	if err != nil {
		app.clientError(w, http.StatusNotFound)
		return
	}
	thumbnail, err := app.photos.Thumbnail(project.ID, photoID)
	if err != nil {
		if errors.Is(err, photos.ErrNoRecord) {
			app.clientError(w, http.StatusNotFound)
		} else {
			app.serverError(w, r, err)
		}
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, r, "thumbnail.png", time.Time{}, bytes.NewReader(thumbnail))
}
