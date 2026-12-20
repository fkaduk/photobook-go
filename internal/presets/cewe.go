package presets

import (
	"fmt"
	"strconv"

	"photobook/internal/cewe"
	"photobook/internal/printing"
)

// CEWE adapts the reverse-engineered CEWE catalog without leaking it into app formats.
type CEWE struct {
	catalog *cewe.Catalog
}

// NewCEWE constructs a CEWE preset provider from an already loaded catalog.
func NewCEWE(catalog *cewe.Catalog) (*CEWE, error) {
	if catalog == nil {
		return nil, fmt.Errorf("create CEWE preset provider: catalog is required")
	}
	return &CEWE{catalog: catalog}, nil
}

// ID returns the stable provider identifier.
func (provider *CEWE) ID() string { return "cewe" }

// Name returns the provider's UI label.
func (provider *CEWE) Name() string { return "CEWE" }

// Fields returns the Java Template Creator's selection order.
func (provider *CEWE) Fields() []Field {
	return []Field{
		{Name: "binding", Label: "Binding"},
		{Name: "paper", Label: "Paper type"},
		{Name: "format", Label: "Format"},
		{Name: "pages", Label: "Number of pages"},
	}
}

// Combinations returns every valid CEWE product and page-count selection.
func (provider *CEWE) Combinations() []Combination {
	products := provider.catalog.Products()
	combinations := make([]Combination, 0, len(products))
	for _, product := range products {
		for _, pages := range product.PageCounts {
			pageValue := strconv.Itoa(pages)
			combinations = append(combinations, Combination{
				Values: map[string]string{
					"binding": string(product.Binding),
					"paper":   string(product.Paper),
					"format":  string(product.Format),
					"pages":   pageValue,
				},
				Labels: map[string]string{
					"binding": bindingLabel(product.Binding),
					"paper":   paperLabel(product.Paper),
					"format":  formatLabel(product.Format),
					"pages":   pageValue + " pages",
				},
			})
		}
	}
	return combinations
}

// Resolve calculates generic parameters from the four CEWE input values.
func (provider *CEWE) Resolve(values map[string]string) (printing.FormatParameters, error) {
	pages, err := strconv.Atoi(values["pages"])
	if err != nil || pages < 1 {
		return printing.FormatParameters{}, fmt.Errorf("CEWE page count %q is invalid", values["pages"])
	}
	parameters, err := provider.catalog.CreateParameters(cewe.Selection{
		Binding:   cewe.Binding(values["binding"]),
		Paper:     cewe.Paper(values["paper"]),
		Format:    cewe.Format(values["format"]),
		PageCount: pages,
	})
	if err != nil {
		return printing.FormatParameters{}, err
	}
	result := printing.FormatParameters{
		Version:           printing.FormatParameterVersion,
		RequiredPageCount: parameters.Content.PageCount,
		Content: printing.PageParameters{
			WidthMM:  parameters.Content.Page.WidthMM,
			HeightMM: parameters.Content.Page.HeightMM,
			Bleed:    mapEdges(parameters.Content.Page.Bleed.Top, parameters.Content.Page.Bleed.Bottom, parameters.Content.Page.Bleed.Inside, parameters.Content.Page.Bleed.Outside),
			Safe:     mapEdges(parameters.Content.Page.Safe.Top, parameters.Content.Page.Safe.Bottom, parameters.Content.Page.Safe.Inside, parameters.Content.Page.Safe.Outside),
		},
		Cover: printing.CoverParameters{
			PanelWidthMM:  parameters.Cover.PanelWidthMM,
			PanelHeightMM: parameters.Cover.PanelHeightMM,
			Bleed:         mapEdges(parameters.Cover.Page.Bleed.Top, parameters.Cover.Page.Bleed.Bottom, parameters.Cover.Page.Bleed.Inside, parameters.Cover.Page.Bleed.Outside),
			Safe:          mapEdges(parameters.Cover.Page.Safe.Top, parameters.Cover.Page.Safe.Bottom, parameters.Cover.Page.Safe.Inside, parameters.Cover.Page.Safe.Outside),
			Spine: printing.SpineParameters{
				WidthMM:         parameters.Cover.Spine.WidthMM,
				TextWidthMM:     parameters.Cover.Spine.TextWidthMM,
				MaxTextHeightMM: parameters.Cover.Spine.MaxTextHeightMM,
			},
			HingeWidthMM: parameters.Cover.HingeWidthMM,
		},
	}
	if parameters.Cover.Barcode != nil {
		result.Cover.Barcode = &printing.BarcodeParameters{
			PageNumber: parameters.Cover.Barcode.PageNumber,
			LeftMM:     parameters.Cover.Barcode.LeftMM,
			TopMM:      parameters.Cover.Barcode.TopMM,
			WidthMM:    parameters.Cover.Barcode.WidthMM,
			HeightMM:   parameters.Cover.Barcode.HeightMM,
		}
	}
	if err := result.Validate(); err != nil {
		return printing.FormatParameters{}, fmt.Errorf("map CEWE parameters: %w", err)
	}
	return result, nil
}

func mapEdges(top, bottom, inside, outside float64) printing.Edges {
	return printing.Edges{Top: top, Bottom: bottom, Inside: inside, Outside: outside}
}

func bindingLabel(value cewe.Binding) string {
	if value == cewe.BindingSoftcover {
		return "Softcover"
	}
	return "Hardcover"
}

func paperLabel(value cewe.Paper) string {
	labels := map[cewe.Paper]string{
		cewe.PaperDigitalPrintStandard: "Digital print standard",
		cewe.PaperDigitalPrintGlossy:   "Digital print glossy",
		cewe.PaperPhotoMatte:           "Photo paper matte",
		cewe.PaperPhotoGlossy:          "Photo paper glossy",
		cewe.PaperPhotoPremiumMatte:    "Photo paper premium matte",
		cewe.PaperDigitalPrintMatte:    "Digital print premium matte",
	}
	if label := labels[value]; label != "" {
		return label
	}
	return string(value)
}

func formatLabel(value cewe.Format) string {
	labels := map[cewe.Format]string{
		cewe.FormatSmallLandscape: "Small landscape",
		cewe.FormatLandscape:      "Landscape",
		cewe.FormatLargeLandscape: "Large landscape",
		cewe.FormatSquare:         "Square",
		cewe.FormatLargeSquare:    "Large square",
		cewe.FormatPortrait:       "Portrait",
		cewe.FormatLargePortrait:  "Large portrait",
	}
	if label := labels[value]; label != "" {
		return label
	}
	return string(value)
}
