package main

import (
	"mime"
	"net/http"

	"photobook/internal/layouts"
	"photobook/internal/printing"
)

// bookExport renders the current interior pages as a print-sized PDF download.
func (app *application) bookExport(w http.ResponseWriter, r *http.Request) {
	project, ok := app.projectFromPath(w, r)
	if !ok {
		return
	}
	book, err := app.assignments.LoadBook(project.ID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if len(book.Pages) == 0 {
		http.Error(w, "Assign photos to pages before exporting.", http.StatusUnprocessableEntity)
		return
	}
	format, err := app.formats.Get(project.BookFormatID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	spine, err := app.presets.SpineForPageCount(format, len(book.Pages))
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if spine.PageCountIssue != "" {
		http.Error(w, spine.PageCountIssue, http.StatusUnprocessableEntity)
		return
	}

	parameters := format.ResolvedParameters()
	pages := make([]printing.BookPage, 0, len(book.Pages))
	for _, page := range book.Pages {
		fingerprint := layouts.Fingerprint(parameters.Content.WidthMM, parameters.Content.HeightMM, page.Photos)
		candidates := layouts.Generate(parameters.Content.WidthMM, parameters.Content.HeightMM, page.Photos)
		if len(candidates) != layouts.CandidateCount {
			http.Error(w, "A page has too many photos. Split it in Assign before exporting.", http.StatusUnprocessableEntity)
			return
		}
		candidate := candidates[0]
		saved, exists, err := app.layouts.Selected(project.ID, page.ID, fingerprint)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		if exists {
			candidate = saved
		}
		candidate, _ = layouts.FitSinglePhotoForPrint(candidate, page.Photos)
		images := make(map[int][]byte, len(page.Photos))
		for _, photo := range page.Photos {
			content, err := app.photos.FullResolution(project.ID, photo.ID)
			if err != nil {
				app.serverError(w, r, err)
				return
			}
			images[photo.ID] = content
		}
		pages = append(pages, printing.BookPage{Candidate: candidate, Images: images})
	}

	pdf, err := app.layoutRenderer.RenderBook(r.Context(), format, pages)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": project.Name + ".pdf"})
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pdf)
}
