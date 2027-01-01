package printing

const CEWEXLSlug = "cewe-fotobuch-xl-premium-matt"

const CEWEXLPageCountHelp = "No CEWE XL Premium-Matt spine size is available. The interior must have at least one page and no more than 130 pages."

// ceweXLParameters contains the page-count-independent geometry of CEWE ALB100.
func ceweXLParameters() FormatParameters {
	return FormatParameters{
		Version: FormatParameterVersion,
		Content: PageParameters{
			WidthMM: 290, HeightMM: 290,
			Bleed: Edges{Top: 3, Bottom: 3, Outside: 3},
			Safe:  Edges{Top: 9, Bottom: 9, Outside: 9},
		},
		Cover: CoverParameters{
			PanelWidthMM: 296, PanelHeightMM: 296,
			Bleed:        Edges{Top: 10, Bottom: 10, Inside: 10, Outside: 10},
			Safe:         Edges{Top: 9, Bottom: 9, Inside: 9, Outside: 9},
			HingeWidthMM: 9,
			Barcode:      &BarcodeParameters{PageNumber: 0, LeftMM: 141, TopMM: 289.9, WidthMM: 33, HeightMM: 12.1},
		},
	}
}

// CEWEXLSpine sizes the spine using the smallest ALB100 page option that fits the interior.
func CEWEXLSpine(pageCount int) (SpineParameters, bool) {
	const minOption, maxOption, optionStep = 26, 130, 4
	if pageCount < 1 || pageCount > maxOption {
		return SpineParameters{}, false
	}
	// Options are spaced four pages apart. Adjacent options can share the same spine thickness.
	optionIndex := (max(pageCount, minOption) - minOption + optionStep - 1) / optionStep
	thicknessStep := optionIndex / 2
	widthMM := 9 + 1.5*float64(thicknessStep)
	maxTextHeightMM := [...]float64{2, 2.4, 2.6, 2.8, 3.2, 3.6, 3.6, 3.6, 4.8, 4.8, 6, 6, 6, 7.2}
	return SpineParameters{WidthMM: widthMM, TextWidthMM: widthMM, MaxTextHeightMM: maxTextHeightMM[thicknessStep]}, true
}
