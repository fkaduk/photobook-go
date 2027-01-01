package presets

import (
	"encoding/json"
	"errors"
	"fmt"

	"photobook/internal/printing"
)

// ErrUnsupportedPageCount indicates that the selected profile has no spine for a page count.
var ErrUnsupportedPageCount = errors.New("unsupported page count")

type spineProvider interface {
	ResolveSpine(values map[string]string, pageCount int) (printing.SpineParameters, error)
}

// SpineResolution is the profile's spine geometry and any page-count constraint on print output.
type SpineResolution struct {
	Geometry       printing.SpineParameters
	Derived        bool
	PageCountIssue string
}

// SpineForPageCount uses the selected profile to resolve the spine for the finished interior.
// A manual format, or a saved preset whose catalog is unavailable, retains its stored print settings.
func (registry *Registry) SpineForPageCount(format printing.BookFormat, pageCount int) (SpineResolution, error) {
	if format.Slug == printing.CEWEXLSlug {
		spine, supported := printing.CEWEXLSpine(pageCount)
		resolution := SpineResolution{Geometry: spine, Derived: true}
		if !supported {
			resolution.PageCountIssue = printing.CEWEXLPageCountHelp
		}
		return resolution, nil
	}

	provider, _ := registry.Get(format.PresetProvider)
	if provider, ok := provider.(spineProvider); ok {
		var selection map[string]string
		if err := json.Unmarshal(format.PresetSelection, &selection); err != nil {
			return SpineResolution{}, fmt.Errorf("decode print profile %q: %w", format.Name, err)
		}
		spine, err := provider.ResolveSpine(selection, pageCount)
		if errors.Is(err, ErrUnsupportedPageCount) {
			return SpineResolution{
				Derived:        true,
				PageCountIssue: fmt.Sprintf("%s does not support %d interior pages. Adjust the page count in Assign.", format.Name, pageCount),
			}, nil
		}
		if err != nil {
			return SpineResolution{}, fmt.Errorf("resolve spine for print profile %q: %w", format.Name, err)
		}
		return SpineResolution{Geometry: spine, Derived: true}, nil
	}

	parameters := format.ResolvedParameters()
	resolution := SpineResolution{Geometry: parameters.Cover.Spine}
	if parameters.RequiredPageCount > 0 && parameters.RequiredPageCount != pageCount {
		resolution.PageCountIssue = fmt.Sprintf("This format requires exactly %d interior pages; the book currently has %d.", parameters.RequiredPageCount, pageCount)
	}
	return resolution, nil
}
