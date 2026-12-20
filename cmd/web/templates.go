package main

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"photobook/ui"
)

var projectTemplateFunctions = template.FuncMap{
	"dict": func(values ...any) (map[string]any, error) {
		if len(values)%2 != 0 {
			return nil, fmt.Errorf("dict requires key-value pairs")
		}
		result := make(map[string]any, len(values)/2)
		for index := 0; index < len(values); index += 2 {
			key, ok := values[index].(string)
			if !ok {
				return nil, fmt.Errorf("dict key must be a string")
			}
			result[key] = values[index+1]
		}
		return result, nil
	},
	"photoControl":    newPhotoControlData,
	"bookPage":        newBookPageData,
	"assignmentPhoto": newAssignmentPhotoData,
	"photoDate": func(value string) string {
		if value == "" {
			return "Unknown"
		}
		date, err := time.Parse("2006-01-02 15:04:05", value)
		if err != nil {
			return "Unknown"
		}
		return date.Format("2 Jan 2006")
	},
	"fileSize": func(size int64) string {
		if size < 1<<20 {
			return fmt.Sprintf("%.0f KiB", float64(size)/1024)
		}
		return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
	},
	"initial": func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return "N"
		}
		return strings.ToUpper(string([]rune(value)[0]))
	},
	"pages": func(count int) string {
		if count == 1 {
			return "1 page"
		}
		return fmt.Sprintf("%d pages", count)
	},
}

// newTemplateCache parses every page with the shared base and partial templates.
func newTemplateCache() (map[string]*template.Template, error) {
	cache := make(map[string]*template.Template)
	pageTemplatePaths, err := fs.Glob(ui.Files, "html/pages/*.html")
	if err != nil {
		return nil, err
	}
	for _, pageTemplatePath := range pageTemplatePaths {
		pageTemplateName := filepath.Base(pageTemplatePath)
		if pageTemplateName == "base.html" {
			continue
		}
		templateSet, err := template.New(pageTemplateName).Funcs(projectTemplateFunctions).ParseFS(
			ui.Files,
			"html/pages/base.html",
			"html/partials/*.html",
			pageTemplatePath,
		)
		if err != nil {
			return nil, err
		}
		cache[pageTemplateName] = templateSet
	}
	return cache, nil
}

// render executes a cached page template into a buffer before writing a response.
func (app *application) render(w http.ResponseWriter, r *http.Request, responseStatus int, pageTemplateName string, templateData any) {
	app.renderTemplate(w, r, responseStatus, pageTemplateName, "base", templateData)
}

// renderTemplate buffers a named page or fragment before sending its HTML response.
func (app *application) renderTemplate(w http.ResponseWriter, r *http.Request, responseStatus int, pageTemplateName, templateName string, templateData any) {
	templateSet, ok := app.templates[pageTemplateName]
	if !ok {
		app.serverError(w, r, fmt.Errorf("template %q not found", pageTemplateName))
		return
	}

	buffer := new(bytes.Buffer)
	if err := templateSet.ExecuteTemplate(buffer, templateName, templateData); err != nil {
		app.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(responseStatus)
	buffer.WriteTo(w)
}
