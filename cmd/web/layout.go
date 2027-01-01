package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"photobook/internal/assignments"
	"photobook/internal/layouts"
	"photobook/internal/photos"
	"photobook/internal/printing"
	"photobook/internal/projects"
)

type layoutPreviewer interface {
	RenderLayout(context.Context, printing.BookFormat, layouts.Candidate, map[int][]byte) ([]byte, error)
	RenderBook(context.Context, printing.BookFormat, []printing.BookPage) ([]byte, error)
}

type layoutPagePreview struct {
	ID, Number int
	PreviewURL string
}
type layoutOption struct {
	Number     int
	PreviewURL string
	Selected   bool
}
type layoutPageData struct {
	ProjectID          int
	ProjectName        string
	Projects           []projects.Project
	ActiveStep         workflowStep
	PageCount          int
	Pages, Spread      []layoutPagePreview
	SelectedPage       layoutPagePreview
	Options            []layoutOption
	Fingerprint        string
	ResolutionWarnings []string
	PhotoReducedToFit  bool
	CanProceedToLayout bool
}

// layoutBook loads saved assignment state without initializing or changing membership.
func (app *application) layoutBook(w http.ResponseWriter, r *http.Request) (projects.Project, assignments.Book, printing.BookFormat, bool) {
	project, ok := app.assignmentProjectFromPath(w, r)
	if !ok {
		return project, assignments.Book{}, printing.BookFormat{}, false
	}
	book, err := app.assignments.LoadBook(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return project, book, printing.BookFormat{}, false
	}
	if !book.ReadyForLayout() {
		http.Redirect(w, r, fmt.Sprintf("/projects/%d/assign", project.ID), http.StatusSeeOther)
		return project, book, printing.BookFormat{}, false
	}
	format, err := app.formats.Get(project.BookFormatID)
	if err != nil {
		app.serverError(w, r, err)
		return project, book, format, false
	}
	return project, book, format, true
}

// layoutView presents generated candidates and the selected page's actual spread.
func (app *application) layoutView(w http.ResponseWriter, r *http.Request) {
	app.renderLayouts(w, r)
}

// renderLayouts builds navigation URLs; image endpoints render and cache Typst SVGs lazily.
func (app *application) renderLayouts(w http.ResponseWriter, r *http.Request) {
	project, book, format, ok := app.layoutBook(w, r)
	if !ok {
		return
	}
	pageID := book.Pages[0].ID
	if value := r.URL.Query().Get("page"); value != "" {
		var err error
		pageID, err = strconv.Atoi(value)
		if err != nil {
			app.clientError(w, http.StatusBadRequest)
			return
		}
	}
	projectList, err := app.projects.List()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	data := layoutPageData{ProjectID: project.ID, ProjectName: project.Name, Projects: projectList, ActiveStep: stepLayout, PageCount: len(book.Pages), CanProceedToLayout: true}
	selectedIndex := -1
	for index, page := range book.Pages {
		preview := layoutPagePreview{page.ID, page.Number, fmt.Sprintf("/projects/%d/layout/pages/%d/preview.svg", project.ID, page.ID)}
		data.Pages = append(data.Pages, preview)
		if page.ID != pageID {
			continue
		}
		selectedIndex = index
		data.SelectedPage = preview
		data.Fingerprint = layouts.Fingerprint(format.WidthMM, format.HeightMM, page.Photos)
		candidates := layouts.Generate(format.WidthMM, format.HeightMM, page.Photos)
		if len(candidates) != layouts.CandidateCount {
			http.Error(w, "This page has too many photos for 10 mm margins and 4 mm gaps. Split it in Assign.", http.StatusUnprocessableEntity)
			return
		}
		saved, hasSaved, err := app.layouts.Selected(project.ID, page.ID, data.Fingerprint)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		selectedCandidate := candidates[0]
		if hasSaved {
			selectedCandidate = saved
		}
		_, data.PhotoReducedToFit = layouts.FitSinglePhotoForPrint(selectedCandidate, page.Photos)
		if !data.PhotoReducedToFit {
			data.ResolutionWarnings = printResolutionWarnings(page.Photos, selectedCandidate)
		}
		selectedPreviewURL := preview.PreviewURL
		for i, candidate := range candidates {
			selected := i == 0 && !hasSaved || hasSaved && saved.Number == candidate.Number
			optionURL := fmt.Sprintf("%s?option=%d&fingerprint=%s", preview.PreviewURL, i+1, data.Fingerprint)
			data.Options = append(data.Options, layoutOption{i + 1, optionURL, selected})
			if selected {
				selectedPreviewURL = optionURL
			}
		}
		preview.PreviewURL = selectedPreviewURL
		data.Pages[index] = preview
		data.SelectedPage = preview
	}
	if selectedIndex < 0 {
		app.clientError(w, http.StatusNotFound)
		return
	}
	spreadStart := selectedIndex
	if selectedIndex > 0 {
		spreadStart = 1 + (selectedIndex-1)/2*2
	}
	data.Spread = append(data.Spread, data.Pages[spreadStart])
	if spreadStart > 0 && spreadStart+1 < len(data.Pages) {
		data.Spread = append(data.Spread, data.Pages[spreadStart+1])
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Request") == "true" {
		app.renderTemplate(w, r, http.StatusOK, "layout.html", "layout-workspace", data)
		return
	}
	app.render(w, r, http.StatusOK, "layout.html", data)
}

// printResolutionWarnings compares edited pixels with the actual fitted print size.
func printResolutionWarnings(pagePhotos []photos.Photo, candidate layouts.Candidate) []string {
	photosByID := make(map[int]photos.Photo, len(pagePhotos))
	for _, photo := range pagePhotos {
		photosByID[photo.ID] = photo
	}
	var warnings []string
	for _, placement := range candidate.Placements {
		photo, ok := photosByID[placement.PhotoID]
		if !ok || placement.WidthMM <= 0 || placement.HeightMM <= 0 {
			continue
		}
		ppi := placement.PrintPPI(photo)
		if ppi < layouts.TargetPrintPPI {
			warnings = append(warnings, fmt.Sprintf("%s: %d ppi", photo.Filename, int(ppi)))
		}
	}
	return warnings
}

// layoutSelect regenerates trusted geometry and rejects submissions from an older page state.
func (app *application) layoutSelect(w http.ResponseWriter, r *http.Request) {
	project, book, format, ok := app.layoutBook(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	pageID, err := strconv.Atoi(r.PathValue("pageID"))
	if err != nil {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	option, err := strconv.Atoi(r.PostForm.Get("option"))
	if err != nil || option < 1 || option > layouts.CandidateCount {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	for _, page := range book.Pages {
		if page.ID != pageID {
			continue
		}
		fingerprint := layouts.Fingerprint(format.WidthMM, format.HeightMM, page.Photos)
		if fingerprint != r.PostForm.Get("fingerprint") {
			app.clientError(w, http.StatusConflict)
			return
		}
		candidates := layouts.Generate(format.WidthMM, format.HeightMM, page.Photos)
		if len(candidates) != layouts.CandidateCount {
			app.clientError(w, http.StatusUnprocessableEntity)
			return
		}
		candidate := candidates[option-1]
		if err := app.layouts.Save(project.ID, pageID, fingerprint, format.WidthMM, format.HeightMM, candidate); err != nil {
			if errors.Is(err, layouts.ErrStaleSelection) {
				app.clientError(w, http.StatusConflict)
			} else {
				app.serverError(w, r, err)
			}
			return
		}
		if r.Header.Get("HX-Request") == "true" {
			r.URL.RawQuery = "page=" + strconv.Itoa(pageID)
			app.renderLayouts(w, r)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/projects/%d/layout?page=%d", project.ID, pageID), http.StatusSeeOther)
		return
	}
	app.clientError(w, http.StatusNotFound)
}

// layoutPreview serves only actual Typst output, cached by geometry and image content.
func (app *application) layoutPreview(w http.ResponseWriter, r *http.Request) {
	project, book, format, ok := app.layoutBook(w, r)
	if !ok {
		return
	}
	pageID, err := strconv.Atoi(r.PathValue("pageID"))
	if err != nil {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	for _, page := range book.Pages {
		if page.ID != pageID {
			continue
		}
		fingerprint := layouts.Fingerprint(format.WidthMM, format.HeightMM, page.Photos)
		candidates := layouts.Generate(format.WidthMM, format.HeightMM, page.Photos)
		if len(candidates) != layouts.CandidateCount {
			app.clientError(w, http.StatusUnprocessableEntity)
			return
		}
		candidate := candidates[0]
		if value := r.URL.Query().Get("option"); value != "" {
			option, err := strconv.Atoi(value)
			if err != nil || option < 1 || option > layouts.CandidateCount {
				app.clientError(w, http.StatusBadRequest)
				return
			}
			if r.URL.Query().Get("fingerprint") != fingerprint {
				app.clientError(w, http.StatusConflict)
				return
			}
			candidate = candidates[option-1]
		} else {
			saved, exists, err := app.layouts.Selected(project.ID, pageID, fingerprint)
			if err != nil {
				app.serverError(w, r, err)
				return
			}
			if exists {
				candidate = saved
			}
		}
		candidate, _ = layouts.FitSinglePhotoForPrint(candidate, page.Photos)
		images := map[int][]byte{}
		for _, photo := range page.Photos {
			content, err := app.photos.Thumbnail(project.ID, photo.ID)
			if err != nil {
				app.serverError(w, r, err)
				return
			}
			images[photo.ID] = content
		}
		encoded, err := json.Marshal(struct {
			Version   int
			Format    printing.BookFormat
			Candidate layouts.Candidate
			Images    map[int][]byte
		}{1, format, candidate, images})
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(encoded))
		svg, found, err := app.layouts.CachedPreview(digest)
		if err == nil && !found {
			svg, err = app.layoutRenderer.RenderLayout(r.Context(), format, candidate, images)
			if err == nil {
				err = app.layouts.CachePreview(digest, svg)
			}
		}
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", `"`+digest+`"`)
		if r.Header.Get("If-None-Match") == `"`+digest+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Write(svg)
		return
	}
	app.clientError(w, http.StatusNotFound)
}
