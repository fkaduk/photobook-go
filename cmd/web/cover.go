package main

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"photobook/internal/covers"
	"photobook/internal/photos"
	"photobook/internal/presets"
	"photobook/internal/printing"
	"photobook/internal/projects"
)

type coverPageData struct {
	ProjectID            int
	ProjectName          string
	Projects             []projects.Project
	ActiveStep           workflowStep
	CanProceedToLayout   bool
	Cover                covers.Cover
	Photo                photos.Photo
	HasPhoto             bool
	CanExportCover       bool
	CoverIssue           string
	PageCountIssue       string
	PhotoEligible        bool
	SpineTitleSuppressed bool
	PanelHeightMM        float64
	SafeVerticalMM       float64
	FixedSpineWidth      bool
	DerivedSpineWidth    bool
	SpineTitleSizePT     float64
	TitleYPercent        int
	TitleMinPercent      int
	TitleMaxPercent      int
	TitleSizePT          int
	TitleSizeMinPT       int
	TitleSizeMaxPT       int
	FadeStartPercent     int
	FadeStartMinPercent  int
	FadeStartMaxPercent  int
	FadeLengthPercent    int
	FadeLengthMinPercent int
	FadeLengthMaxPercent int
}

// coverContext loads the ready assignment, physical format, and saved cover settings.
func (app *application) coverContext(w http.ResponseWriter, r *http.Request) (projects.Project, printing.BookFormat, covers.Cover, presets.SpineResolution, bool) {
	project, book, format, ok := app.layoutBook(w, r)
	if !ok {
		return project, format, covers.Cover{}, presets.SpineResolution{}, false
	}
	spine, err := app.presets.SpineForPageCount(format, len(book.Pages))
	if err != nil {
		app.serverError(w, r, err)
		return project, format, covers.Cover{}, spine, false
	}
	cover, err := app.covers.Get(project.ID, project.Name)
	if err != nil {
		app.serverError(w, r, err)
		return project, format, cover, spine, false
	}
	if spine.Derived || spine.Geometry.WidthMM > 0 {
		format.Parameters = format.ResolvedParameters()
		format.Parameters.Cover.Spine = spine.Geometry
		cover.SpineWidthMM = sql.NullFloat64{Float64: spine.Geometry.WidthMM, Valid: spine.Geometry.WidthMM > 0}
	}
	return project, format, cover, spine, true
}

// coverView presents the persisted cover controls and Typst preview.
func (app *application) coverView(w http.ResponseWriter, r *http.Request) {
	project, format, cover, spine, ok := app.coverContext(w, r)
	if !ok {
		return
	}
	projectList, err := app.projects.List()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	parameters := format.ResolvedParameters().Cover
	spineTitleSizePT := parameters.Spine.MaxTextHeightMM * 72 / 25.4
	if spineTitleSizePT == 0 {
		spineTitleSizePT = 7
	}
	data := coverPageData{
		ProjectID:            project.ID,
		ProjectName:          project.Name,
		Projects:             projectList,
		ActiveStep:           stepCover,
		CanProceedToLayout:   true,
		Cover:                cover,
		PanelHeightMM:        parameters.PanelHeightMM,
		SafeVerticalMM:       parameters.Safe.Top + parameters.Safe.Bottom,
		FixedSpineWidth:      parameters.Spine.WidthMM > 0 || spine.Derived,
		DerivedSpineWidth:    spine.Derived,
		PageCountIssue:       spine.PageCountIssue,
		SpineTitleSizePT:     spineTitleSizePT,
		TitleYPercent:        ratioPercent(cover.Reveal.TitleYRatio),
		TitleSizePT:          int(math.Round(cover.Reveal.TitleSizePT)),
		TitleSizeMinPT:       int(covers.MinTitleSizePT),
		TitleSizeMaxPT:       int(covers.MaxTitleSizePT),
		FadeStartPercent:     ratioPercent(cover.Reveal.FadeStartRatio),
		FadeLengthPercent:    ratioPercent(cover.Reveal.FadeLengthRatio),
		FadeStartMinPercent:  ratioPercent(covers.MinFadeStartRatio),
		FadeStartMaxPercent:  ratioPercent(covers.MaxFadeStartRatio),
		FadeLengthMinPercent: ratioPercent(covers.MinFadeLengthRatio),
		FadeLengthMaxPercent: ratioPercent(covers.MaxFadeLengthRatio),
	}
	titleMin, titleMax, ok := printing.PhotoRevealTitleYRange(format)
	if !ok {
		app.serverError(w, r, errors.New("cover format is too short for Photo Reveal"))
		return
	}
	data.TitleMinPercent = int(math.Ceil(titleMin * 100))
	data.TitleMaxPercent = int(math.Floor(titleMax * 100))
	if cover.PhotoID.Valid {
		data.Photo, err = app.photos.Get(project.ID, int(cover.PhotoID.Int64))
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		data.HasPhoto = true
		data.PhotoEligible = covers.PhotoEligible(parameters.PanelWidthMM, parameters.PanelHeightMM, data.Photo.Width, data.Photo.Height)
	}
	data.CoverIssue = coverIssue(cover, data.HasPhoto, data.PhotoEligible, spine.PageCountIssue)
	data.CanExportCover = data.CoverIssue == ""
	if cover.SpineWidthMM.Valid {
		data.SpineTitleSuppressed = cover.Title != "" && !printing.SpineTitleVisible(cover.Title, format, cover.SpineWidthMM.Float64)
	}
	w.Header().Set("Cache-Control", "no-store")
	app.render(w, r, http.StatusOK, "cover.html", data)
}

// coverSave validates and autosaves independently editable cover settings.
func (app *application) coverSave(w http.ResponseWriter, r *http.Request) {
	project, format, _, spine, ok := app.coverContext(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		app.clientError(w, http.StatusBadRequest)
		return
	}
	title := strings.TrimSpace(r.PostForm.Get("title"))
	if len([]rune(title)) > 200 {
		http.Error(w, "Title must be 200 characters or fewer.", http.StatusUnprocessableEntity)
		return
	}
	var spineWidth sql.NullFloat64
	if !spine.Derived {
		if fixedSpineWidth := spine.Geometry.WidthMM; fixedSpineWidth > 0 {
			spineWidth = sql.NullFloat64{Float64: fixedSpineWidth, Valid: true}
		} else {
			var err error
			spineWidth, err = parseSpineWidth(r.PostForm.Get("spine_width_mm"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
		}
	}
	style := r.PostForm.Get("style")
	if !covers.ValidStyle(style) {
		http.Error(w, "Choose a supported cover style.", http.StatusUnprocessableEntity)
		return
	}
	titleFont := r.PostForm.Get("title_font")
	if !covers.ValidFont(titleFont) {
		http.Error(w, "Choose a supported cover font.", http.StatusUnprocessableEntity)
		return
	}
	reveal, err := parseRevealLayout(r, format)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err := app.covers.Save(project.ID, title, style, titleFont, spineWidth, reveal); err != nil {
		app.serverError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" || strings.Contains(r.Header.Get("Accept"), "application/json") {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/projects/%d/cover", project.ID), http.StatusSeeOther)
}

func parseSpineWidth(value string) (sql.NullFloat64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return sql.NullFloat64{}, nil
	}
	width, err := strconv.ParseFloat(value, 64)
	if err != nil || width <= 0 || width > 100 || math.IsNaN(width) || math.IsInf(width, 0) {
		return sql.NullFloat64{}, fmt.Errorf("spine width must be greater than 0 and no more than 100 mm")
	}
	return sql.NullFloat64{Float64: width, Valid: true}, nil
}

// parseRevealLayout converts percentage sliders into validated panel-height ratios.
func parseRevealLayout(r *http.Request, format printing.BookFormat) (covers.RevealLayout, error) {
	titleY, err := parsePercent("Title position", r.PostForm.Get("title_y"))
	if err != nil {
		return covers.RevealLayout{}, err
	}
	fadeStart, err := parsePercent("Fade start", r.PostForm.Get("fade_start"))
	if err != nil {
		return covers.RevealLayout{}, err
	}
	fadeLength, err := parsePercent("Fade softness", r.PostForm.Get("fade_length"))
	if err != nil {
		return covers.RevealLayout{}, err
	}
	titleSize, err := parseTitleSize(r.PostForm.Get("title_size"))
	if err != nil {
		return covers.RevealLayout{}, err
	}
	titleMin, titleMax, ok := printing.PhotoRevealTitleYRange(format)
	if !ok {
		return covers.RevealLayout{}, errors.New("photo reveal is not available for this book format")
	}
	if titleY < titleMin || titleY > titleMax {
		return covers.RevealLayout{}, fmt.Errorf("title position must be between %d%% and %d%%", int(math.Ceil(titleMin*100)), int(math.Floor(titleMax*100)))
	}
	if fadeStart < covers.MinFadeStartRatio || fadeStart > covers.MaxFadeStartRatio {
		return covers.RevealLayout{}, fmt.Errorf("fade start must be between %d%% and %d%%", ratioPercent(covers.MinFadeStartRatio), ratioPercent(covers.MaxFadeStartRatio))
	}
	if fadeLength < covers.MinFadeLengthRatio || fadeLength > covers.MaxFadeLengthRatio {
		return covers.RevealLayout{}, fmt.Errorf("fade softness must be between %d%% and %d%%", ratioPercent(covers.MinFadeLengthRatio), ratioPercent(covers.MaxFadeLengthRatio))
	}
	if fadeStart+fadeLength > 1 {
		return covers.RevealLayout{}, errors.New("fade start plus softness must not exceed 100%")
	}
	return covers.RevealLayout{
		TitleYRatio:     titleY,
		FadeStartRatio:  fadeStart,
		FadeLengthRatio: fadeLength,
		TitleSizePT:     titleSize,
	}, nil
}

func parseTitleSize(value string) (float64, error) {
	size, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(size) || math.IsInf(size, 0) || size < covers.MinTitleSizePT || size > covers.MaxTitleSizePT {
		return 0, fmt.Errorf("title size must be between %d and %d pt", int(covers.MinTitleSizePT), int(covers.MaxTitleSizePT))
	}
	return size, nil
}

func parsePercent(name, value string) (float64, error) {
	percent, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(percent) || math.IsInf(percent, 0) || percent < 0 || percent > 100 {
		return 0, fmt.Errorf("%s must be a number between 0 and 100", name)
	}
	return percent / 100, nil
}

func ratioPercent(value float64) int {
	return int(math.Round(value * 100))
}

// coverIssue reports the first saved-cover constraint blocking rendering.
func coverIssue(cover covers.Cover, hasPhoto, photoEligible bool, pageCountIssue string) string {
	if cover.Style == covers.StylePhotoReveal && !hasPhoto {
		return "Photo Reveal requires a cover photo. Choose one in Import."
	}
	if hasPhoto && !photoEligible {
		return "Choose a cover photo whose aspect ratio is within 15% of the book."
	}
	if cover.Style == covers.StylePhotoReveal && cover.Title == "" {
		return "Photo Reveal requires a title."
	}
	if pageCountIssue != "" {
		return pageCountIssue
	}
	if !cover.SpineWidthMM.Valid {
		return "Enter the printer's spine width to generate the wraparound preview."
	}
	return ""
}

// coverPreview renders saved settings with trim, fold, and safe-area guides.
func (app *application) coverPreview(w http.ResponseWriter, r *http.Request) {
	project, format, cover, spine, ok := app.coverContext(w, r)
	if !ok {
		return
	}
	_, hasPhoto, eligible, err := app.coverPhotoStatus(project.ID, format, cover)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if issue := coverIssue(cover, hasPhoto, eligible, spine.PageCountIssue); issue != "" {
		http.Error(w, issue, http.StatusUnprocessableEntity)
		return
	}
	image, ok := app.coverImage(w, r, project.ID, cover, false)
	if !ok {
		return
	}
	svg, err := app.coverRenderer.RenderCoverPreview(r.Context(), format, printing.BookCover{SpineWidthMM: cover.SpineWidthMM.Float64, FrontImage: image, Title: cover.Title, Style: cover.Style, TitleFont: cover.TitleFont, Reveal: cover.Reveal})
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(svg)
}

// coverExport renders saved settings as a clean, full-resolution cover PDF.
func (app *application) coverExport(w http.ResponseWriter, r *http.Request) {
	project, format, cover, spine, ok := app.coverContext(w, r)
	if !ok {
		return
	}
	_, hasPhoto, eligible, err := app.coverPhotoStatus(project.ID, format, cover)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if issue := coverIssue(cover, hasPhoto, eligible, spine.PageCountIssue); issue != "" {
		http.Error(w, issue, http.StatusUnprocessableEntity)
		return
	}
	image, ok := app.coverImage(w, r, project.ID, cover, true)
	if !ok {
		return
	}
	pdf, err := app.coverRenderer.RenderCover(r.Context(), format, printing.BookCover{SpineWidthMM: cover.SpineWidthMM.Float64, FrontImage: image, Title: cover.Title, Style: cover.Style, TitleFont: cover.TitleFont, Reveal: cover.Reveal})
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": project.Name + "-cover.pdf"})
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pdf)
}

func (app *application) coverPhotoStatus(projectID int, format printing.BookFormat, cover covers.Cover) (photos.Photo, bool, bool, error) {
	if !cover.PhotoID.Valid {
		return photos.Photo{}, false, false, nil
	}
	photo, err := app.photos.Get(projectID, int(cover.PhotoID.Int64))
	if err != nil {
		return photos.Photo{}, false, false, err
	}
	parameters := format.ResolvedParameters().Cover
	return photo, true, covers.PhotoEligible(parameters.PanelWidthMM, parameters.PanelHeightMM, photo.Width, photo.Height), nil
}

func (app *application) coverImage(w http.ResponseWriter, r *http.Request, projectID int, cover covers.Cover, fullResolution bool) ([]byte, bool) {
	if !cover.PhotoID.Valid {
		return nil, true
	}
	var (
		content []byte
		err     error
	)
	if fullResolution {
		content, err = app.photos.FullResolution(projectID, int(cover.PhotoID.Int64))
	} else {
		content, err = app.photos.Thumbnail(projectID, int(cover.PhotoID.Int64))
	}
	if err != nil {
		app.serverError(w, r, err)
		return nil, false
	}
	return content, true
}
