package printing

const CEWEXLSlug = "cewe-fotobuch-xl-premium-matt"

const CEWEXLPageCountHelp = "CEWE Fotobuch XL Premium-Matt supports 26 to 130 interior pages in steps of four. Adjust the page count in Assign."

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

// CEWEXLSpine returns the ALB100 spine geometry for an actual interior page count.
func CEWEXLSpine(pageCount int) (SpineParameters, bool) {
	if pageCount < 26 || pageCount > 130 || (pageCount-26)%4 != 0 {
		return SpineParameters{}, false
	}
	// Each thickness serves two successive page counts, except the largest.
	thicknessStep := (pageCount - 26) / 8
	widthMM := 9 + 1.5*float64(thicknessStep)
	maxTextHeightMM := [...]float64{2, 2.4, 2.6, 2.8, 3.2, 3.6, 3.6, 3.6, 4.8, 4.8, 6, 6, 6, 7.2}
	return SpineParameters{WidthMM: widthMM, TextWidthMM: widthMM, MaxTextHeightMM: maxTextHeightMM[thicknessStep]}, true
}
