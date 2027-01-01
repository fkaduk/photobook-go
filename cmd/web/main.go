package main

import (
	"bytes"
	"context"
	"flag"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"photobook/internal/assignments"
	"photobook/internal/cewe"
	"photobook/internal/covers"
	"photobook/internal/db"
	"photobook/internal/layouts"
	"photobook/internal/photos"
	"photobook/internal/presets"
	"photobook/internal/printing"
	"photobook/internal/projects"
)

type workflowStep string

const (
	stepSetup  workflowStep = "setup"
	stepImport workflowStep = "import"
	stepEdit   workflowStep = "edit"
	stepAssign workflowStep = "assign"
	stepLayout workflowStep = "layout"
	stepCover  workflowStep = "cover"
)

type pagePreviewer interface {
	RenderPage(ctx context.Context, format printing.BookFormat) ([]byte, error)
}

type coverRenderer interface {
	RenderCoverPreview(context.Context, printing.BookFormat, printing.BookCover) ([]byte, error)
	RenderCover(context.Context, printing.BookFormat, printing.BookCover) ([]byte, error)
}

type application struct {
	logger         *slog.Logger
	projects       *projects.Projects
	formats        *printing.BookFormats
	previewer      pagePreviewer
	templates      map[string]*template.Template
	photos         *photos.Store
	assignments    *assignments.AssignmentStore
	layouts        *layouts.Store
	covers         *covers.Store
	layoutRenderer layoutPreviewer
	coverRenderer  coverRenderer
	presets        *presets.Registry
}

// main initializes application dependencies and starts the HTTP server.
func main() {
	addr := flag.String("addr", "127.0.0.1:4000", "HTTP network address")
	dsn := flag.String("dsn", "photobook.db", "SQLite database path")
	ceweData := flag.String("cewe-data", os.Getenv("CEWE_TEMPLATE_DATA_DIR"), "directory containing CEWE tc_config.xml, tc_fotobook.xml, and Templates")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	database, err := db.Open(*dsn)
	if err != nil {
		logger.Error("failed to open database", slog.Any("error", err))
		os.Exit(1)
	}
	defer database.Close()

	typstRenderer, err := printing.NewTypstRenderer("typst")
	if err != nil {
		logger.Error("failed to initialize preview renderer", slog.Any("error", err))
		os.Exit(1)
	}

	templateCache, err := newTemplateCache()
	if err != nil {
		logger.Error("failed to parse templates", slog.Any("error", err))
		os.Exit(1)
	}
	presetRegistry, err := loadPresetRegistry(*ceweData)
	if err != nil {
		logger.Error("failed to initialize print presets", slog.Any("error", err))
		os.Exit(1)
	}

	app := &application{
		logger:    logger,
		projects:  &projects.Projects{DB: database},
		formats:   &printing.BookFormats{DB: database},
		previewer: typstRenderer,
		templates: templateCache,
		photos:    &photos.Store{DB: database, PhotoStorageDirectory: filepath.Join(filepath.Dir(*dsn), "photos")},
		presets:   presetRegistry,
	}
	app.assignments = &assignments.AssignmentStore{DB: database, PhotoStore: app.photos}
	app.layouts = &layouts.Store{DB: database}
	app.covers = &covers.Store{DB: database}
	app.layoutRenderer = typstRenderer
	app.coverRenderer = typstRenderer

	server := &http.Server{
		Addr:         *addr,
		Handler:      app.routes(),
		IdleTimeout:  time.Minute,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 2 * time.Minute,
	}

	logger.Info("starting server", slog.String("addr", *addr))
	if err := server.ListenAndServe(); err != nil {
		logger.Error("server stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// loadPresetRegistry loads optional provider catalogs without coupling them to app formats.
func loadPresetRegistry(ceweData string) (*presets.Registry, error) {
	if ceweData == "" {
		return presets.NewRegistry()
	}
	config, err := os.ReadFile(filepath.Join(ceweData, "tc_config.xml"))
	if err != nil {
		return nil, err
	}
	products, err := os.ReadFile(filepath.Join(ceweData, "tc_fotobook.xml"))
	if err != nil {
		return nil, err
	}
	catalog, err := cewe.Load(bytes.NewReader(config), bytes.NewReader(products), os.DirFS(filepath.Join(ceweData, "Templates")))
	if err != nil {
		return nil, err
	}
	provider, err := presets.NewCEWE(catalog)
	if err != nil {
		return nil, err
	}
	return presets.NewRegistry(provider)
}
