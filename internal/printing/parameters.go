package printing

import (
	"errors"
	"fmt"
	"math"
)

// FormatParameterVersion is the current persisted parameter schema version.
const FormatParameterVersion = 1

// Edges contains measurements for each physical page edge in millimetres.
type Edges struct {
	Top     float64 `json:"top_mm"`
	Bottom  float64 `json:"bottom_mm"`
	Inside  float64 `json:"inside_mm"`
	Outside float64 `json:"outside_mm"`
}

// PageParameters describes one trimmed content page.
type PageParameters struct {
	WidthMM  float64 `json:"width_mm"`
	HeightMM float64 `json:"height_mm"`
	Bleed    Edges   `json:"bleed"`
	Safe     Edges   `json:"safe"`
}

// SpineParameters describes cover spine geometry and text limits.
type SpineParameters struct {
	WidthMM         float64 `json:"width_mm"`
	TextWidthMM     float64 `json:"text_width_mm"`
	MaxTextHeightMM float64 `json:"max_text_height_mm"`
}

// BarcodeParameters describes an optional reserved cover barcode rectangle.
type BarcodeParameters struct {
	PageNumber int     `json:"page_number"`
	LeftMM     float64 `json:"left_mm"`
	TopMM      float64 `json:"top_mm"`
	WidthMM    float64 `json:"width_mm"`
	HeightMM   float64 `json:"height_mm"`
}

// CoverParameters describes one wraparound cover and its two equal panels.
type CoverParameters struct {
	PanelWidthMM  float64            `json:"panel_width_mm"`
	PanelHeightMM float64            `json:"panel_height_mm"`
	Bleed         Edges              `json:"bleed"`
	Safe          Edges              `json:"safe"`
	Spine         SpineParameters    `json:"spine"`
	HingeWidthMM  float64            `json:"hinge_width_mm"`
	Barcode       *BarcodeParameters `json:"barcode,omitempty"`
}

// FormatParameters is the app-owned print contract populated manually or from a preset.
type FormatParameters struct {
	Version           int             `json:"version"`
	RequiredPageCount int             `json:"required_page_count"`
	Content           PageParameters  `json:"content"`
	Cover             CoverParameters `json:"cover"`
}

// DefaultFormatParameters preserves the app's original generic format behavior.
func DefaultFormatParameters(widthMM, heightMM float64) FormatParameters {
	return FormatParameters{
		Version: FormatParameterVersion,
		Content: PageParameters{
			WidthMM:  widthMM,
			HeightMM: heightMM,
		},
		Cover: CoverParameters{
			PanelWidthMM:  widthMM,
			PanelHeightMM: heightMM,
			Bleed:         Edges{Top: 3, Bottom: 3, Inside: 3, Outside: 3},
			Safe:          Edges{Top: 10, Bottom: 10, Inside: 10, Outside: 10},
			Spine:         SpineParameters{MaxTextHeightMM: 7 * 25.4 / 72},
		},
	}
}

// Validate reports inconsistent or unsafe production geometry.
func (parameters FormatParameters) Validate() error {
	if parameters.Version != FormatParameterVersion {
		return fmt.Errorf("unsupported format parameter version %d", parameters.Version)
	}
	if parameters.RequiredPageCount < 0 {
		return errors.New("required page count cannot be negative")
	}
	if err := validatePage("content", parameters.Content); err != nil {
		return err
	}
	cover := parameters.Cover
	if !positiveFinite(cover.PanelWidthMM) || !positiveFinite(cover.PanelHeightMM) {
		return errors.New("cover panel dimensions must be finite and positive")
	}
	if err := validateEdges("cover bleed", cover.Bleed); err != nil {
		return err
	}
	if err := validateEdges("cover safe area", cover.Safe); err != nil {
		return err
	}
	if cover.Safe.Top+cover.Safe.Bottom >= cover.PanelHeightMM || cover.Safe.Inside+cover.Safe.Outside >= cover.PanelWidthMM {
		return errors.New("cover safe area must leave positive panel space")
	}
	if err := nonnegativeFiniteValues(
		cover.Spine.WidthMM,
		cover.Spine.TextWidthMM,
		cover.Spine.MaxTextHeightMM,
		cover.HingeWidthMM,
	); err != nil {
		return errors.New("spine and hinge measurements must be finite and non-negative")
	}
	if cover.Spine.WidthMM > 100 {
		return errors.New("spine width cannot exceed 100 mm")
	}
	if cover.Barcode != nil {
		barcode := cover.Barcode
		if barcode.PageNumber < 0 || !positiveFinite(barcode.WidthMM) || !positiveFinite(barcode.HeightMM) {
			return errors.New("barcode page and dimensions are invalid")
		}
		if err := nonnegativeFiniteValues(barcode.LeftMM, barcode.TopMM); err != nil {
			return errors.New("barcode position must be finite and non-negative")
		}
	}
	return nil
}

func validatePage(name string, page PageParameters) error {
	if !positiveFinite(page.WidthMM) || !positiveFinite(page.HeightMM) {
		return fmt.Errorf("%s dimensions must be finite and positive", name)
	}
	if err := validateEdges(name+" bleed", page.Bleed); err != nil {
		return err
	}
	if err := validateEdges(name+" safe area", page.Safe); err != nil {
		return err
	}
	if page.Safe.Top+page.Safe.Bottom >= page.HeightMM || page.Safe.Inside+page.Safe.Outside >= page.WidthMM {
		return fmt.Errorf("%s safe area must leave positive page space", name)
	}
	return nil
}

func validateEdges(name string, edges Edges) error {
	if err := nonnegativeFiniteValues(edges.Top, edges.Bottom, edges.Inside, edges.Outside); err != nil {
		return fmt.Errorf("%s measurements must be finite and non-negative", name)
	}
	return nil
}

func nonnegativeFiniteValues(values ...float64) error {
	for _, value := range values {
		if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
			return errors.New("invalid measurement")
		}
	}
	return nil
}

func positiveFinite(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}
