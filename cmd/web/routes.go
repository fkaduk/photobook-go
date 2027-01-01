package main

import "net/http"

import "photobook/ui"

// routes registers application endpoints and wraps them in shared middleware.
func (app *application) routes() http.Handler {
	mux := http.NewServeMux()
	static := http.FileServer(http.FS(ui.Files))

	mux.Handle("GET /static/", static)
	mux.HandleFunc("GET /{$}", app.home)
	mux.HandleFunc("GET /projects/new", app.projectNew)
	mux.HandleFunc("POST /projects", app.projectCreate)
	mux.HandleFunc("GET /projects/{id}", app.projectView)
	mux.HandleFunc("POST /projects/{id}", app.projectUpdate)
	mux.HandleFunc("GET /setup/preview.svg", app.setupPreview)
	mux.HandleFunc("POST /formats", app.formatCreate)
	mux.HandleFunc("GET /format-presets/{provider}", app.formatPresetOptions)
	mux.HandleFunc("POST /format-presets/{provider}/resolve", app.formatPresetResolve)
	mux.HandleFunc("GET /projects/{id}/import", app.importView)
	mux.HandleFunc("POST /projects/{id}/photos", app.photoUpload)
	mux.HandleFunc("POST /projects/{id}/demo", app.photoDemo)
	mux.HandleFunc("POST /projects/{id}/photos/{photoID}/{action}", app.photoAction)
	mux.HandleFunc("GET /projects/{id}/photos/{photoID}/thumbnail", app.photoThumbnail)
	mux.HandleFunc("GET /projects/{id}/edit", app.editView)
	mux.HandleFunc("POST /projects/{id}/edit/{photoID}", app.editPhotoAction)
	mux.HandleFunc("GET /projects/{id}/edit/{photoID}/original.png", app.editOriginal)
	mux.HandleFunc("GET /projects/{id}/assign", app.assignView)
	mux.HandleFunc("POST /projects/{id}/assign/initialize", app.assignInitialize)
	mux.HandleFunc("POST /projects/{id}/assign/auto", app.assignAuto)
	mux.HandleFunc("POST /projects/{id}/assign/pages/{pageID}/{action}", app.assignPageAction)
	mux.HandleFunc("POST /projects/{id}/assign/photos/{photoID}/{action}", app.assignPhotoAction)
	mux.HandleFunc("GET /projects/{id}/layout", app.layoutView)
	mux.HandleFunc("POST /projects/{id}/layout/pages/{pageID}/select", app.layoutSelect)
	mux.HandleFunc("GET /projects/{id}/layout/pages/{pageID}/preview.svg", app.layoutPreview)
	mux.HandleFunc("GET /projects/{id}/export.pdf", app.bookExport)
	mux.HandleFunc("GET /projects/{id}/cover", app.coverView)
	mux.HandleFunc("POST /projects/{id}/cover", app.coverSave)
	mux.HandleFunc("GET /projects/{id}/cover/preview.svg", app.coverPreview)
	mux.HandleFunc("GET /projects/{id}/cover.pdf", app.coverExport)

	return app.recoverPanic(app.logRequest(app.commonHeaders(app.requireSameOrigin(mux))))
}
