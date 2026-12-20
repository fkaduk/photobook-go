package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"photobook/internal/printing"
)

const formatRequestLimit = 64 << 10

type formatCreateRequest struct {
	Name            string                    `json:"name"`
	Parameters      printing.FormatParameters `json:"parameters"`
	PresetProvider  string                    `json:"preset_provider"`
	PresetSelection map[string]string         `json:"preset_selection"`
}

type presetResolveRequest struct {
	Values map[string]string `json:"values"`
}

// formatCreate validates and persists one reusable app-owned format.
func (app *application) formatCreate(w http.ResponseWriter, r *http.Request) {
	var request formatCreateRequest
	if err := decodeJSONRequest(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" {
		writeJSONError(w, http.StatusUnprocessableEntity, "Enter a format name.")
		return
	}
	var selection json.RawMessage
	if request.PresetProvider != "" {
		if len(request.PresetSelection) == 0 {
			writeJSONError(w, http.StatusUnprocessableEntity, "The preset selection is missing.")
			return
		}
		encoded, err := json.Marshal(request.PresetSelection)
		if err != nil {
			app.serverError(w, r, err)
			return
		}
		selection = encoded
	}
	formatID, err := app.formats.Create(printing.BookFormat{
		Name:            request.Name,
		Parameters:      request.Parameters,
		PresetProvider:  request.PresetProvider,
		PresetSelection: selection,
	})
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	format, err := app.formats.Get(formatID)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, format)
}

// formatPresetOptions returns one provider's ordered fields and valid combinations.
func (app *application) formatPresetOptions(w http.ResponseWriter, r *http.Request) {
	provider, ok := app.presets.Get(r.PathValue("provider"))
	if !ok {
		writeJSONError(w, http.StatusNotFound, "Unknown print provider.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           provider.ID(),
		"name":         provider.Name(),
		"fields":       provider.Fields(),
		"combinations": provider.Combinations(),
	})
}

// formatPresetResolve calculates generic parameters from provider-specific values.
func (app *application) formatPresetResolve(w http.ResponseWriter, r *http.Request) {
	provider, ok := app.presets.Get(r.PathValue("provider"))
	if !ok {
		writeJSONError(w, http.StatusNotFound, "Unknown print provider.")
		return
	}
	var request presetResolveRequest
	if err := decodeJSONRequest(w, r, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	parameters, err := provider.Resolve(request.Values)
	if err != nil {
		writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"parameters": parameters})
}

func decodeJSONRequest(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, formatRequestLimit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("Invalid request: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("Invalid request: expected one JSON value")
	}
	return nil
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
