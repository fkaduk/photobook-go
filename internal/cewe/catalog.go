// Package cewe reads CEWE Template Generator catalogs and derives production geometry.
package cewe

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"strings"
)

const xmlUnitsPerMM = 10.0

// Binding is the value of tc_fotobook.xml's album binding attribute.
type Binding string

const (
	BindingHardcover Binding = "hardcover"
	BindingSoftcover Binding = "softcover"
)

// Paper is the product paper value used by the Java selection model.
type Paper string

const (
	PaperDigitalPrintStandard Paper = "paper_def"
	PaperDigitalPrintGlossy   Paper = "glossy"
	PaperPhotoMatte           Paper = "fotopaper"
	PaperPhotoGlossy          Paper = "fotopaper-glossy"
	PaperPhotoPremiumMatte    Paper = "fotopaper-matte"
	PaperDigitalPrintMatte    Paper = "matte_paper"
)

// Format is tc_config.xml's albumsize value.
type Format string

const (
	FormatSmallLandscape Format = "small_landscape"
	FormatLandscape      Format = "landscape"
	FormatLargeLandscape Format = "large_landscape"
	FormatSquare         Format = "square"
	FormatLargeSquare    Format = "large_square"
	FormatPortrait       Format = "portrait"
	FormatLargePortrait  Format = "large_portrait"
)

// Catalog joins CEWE's UI mappings, physical products, and FBB template families.
type Catalog struct {
	config       configDocument
	products     map[string]productXML
	productOrder []productXML
	templates    fs.FS
}

// Bleed contains page-edge bleed measurements in millimetres.
type Bleed struct {
	Top     float64
	Bottom  float64
	Inside  float64
	Outside float64
}

// Insets contains page-edge safe-area measurements in millimetres.
type Insets struct {
	Top     float64
	Bottom  float64
	Inside  float64
	Outside float64
}

// Rect is a rectangle measured from the trim area's top-left corner.
type Rect struct {
	Left   float64
	Top    float64
	Right  float64
	Bottom float64
}

// PageSpec contains one document page's trim, bleed, and safe geometry.
type PageSpec struct {
	WidthMM  float64
	HeightMM float64
	Bleed    Bleed
	Safe     Insets
}

// Barcode describes CEWE's reserved cover barcode area in the bleed-inclusive canvas.
type Barcode struct {
	PageNumber int
	LeftMM     float64
	TopMM      float64
	WidthMM    float64
	HeightMM   float64
}

// Selection contains the Template Creator's four effective input values.
type Selection struct {
	Binding   Binding
	Paper     Paper
	Format    Format
	PageCount int
}

// ContentParameters describes the generated normal-page template.
type ContentParameters struct {
	PageCount  int
	PhotoPaper bool
	Page       PageSpec
}

// SpineParameters describes the selected page count's spine variant.
type SpineParameters struct {
	WidthMM         float64
	TextWidthMM     float64
	MaxTextHeightMM float64
}

// CoverParameters describes the generated cover template.
type CoverParameters struct {
	Page          PageSpec
	PanelWidthMM  float64
	PanelHeightMM float64
	Spine         SpineParameters
	HingeWidthMM  float64
	BackSafe      Rect
	FrontSafe     Rect
	Barcode       *Barcode
}

// TemplateParameters contains the structured output of the CEWE Template Creator.
type TemplateParameters struct {
	AlbumID   string
	Selection Selection
	Content   ContentParameters
	Cover     CoverParameters
}

// Product describes one selectable CEWE album and its supported page counts.
type Product struct {
	AlbumID    string
	TitleKey   string
	Format     Format
	Binding    Binding
	Paper      Paper
	PageCounts []int
}

type configDocument struct {
	BasicCoverTemplates []basicCoverTemplateXML `xml:"basic_cover_templates>template"`
	Albums              []configAlbumXML        `xml:"fotobookdefinitions>album"`
}

type basicCoverTemplateXML struct {
	Name       string  `xml:"name,attr"`
	SpineWidth float64 `xml:"spinewidth,attr"`
}

type configAlbumXML struct {
	Name                string `xml:"name,attr"`
	Title               string `xml:"albumtitle,attr"`
	Size                string `xml:"albumsize,attr"`
	Link                string `xml:"albumlink,attr"`
	ContentTemplateLink string `xml:"albumlinkcontent,attr"`
	CoverTemplateLink   string `xml:"albumlinkcover,attr"`
}

type productDocument struct {
	Albums []productXML `xml:"album"`
}

type productXML struct {
	Name                 string        `xml:"name,attr"`
	Paper                string        `xml:"paper,attr"`
	Binding              string        `xml:"binding,attr"`
	SafeMargin           float64       `xml:"safetymargin,attr"`
	BleedMargin          float64       `xml:"bleedmargin,attr"`
	CoverBleedMargin     float64       `xml:"bleedmargincover,attr"`
	CoverBleedHorizontal float64       `xml:"bleedmargincoverhorizontal,attr"`
	CoverBleedVertical   float64       `xml:"bleedmargincoververtical,attr"`
	CoverExtraHorizontal float64       `xml:"coverextrahorizontal,attr"`
	CoverExtraVertical   float64       `xml:"coverextravertical,attr"`
	UsableSize           usableSizeXML `xml:"usablesize"`
	Spines               []spineXML    `xml:"spines>spine"`
	Barcodes             []barcodeXML  `xml:"barcodes>barcode"`
}

type usableSizeXML struct {
	Width  float64 `xml:"width,attr"`
	Height float64 `xml:"height,attr"`
}

type spineXML struct {
	Pages         int     `xml:"pages,attr"`
	Width         float64 `xml:"width,attr"`
	TextWidth     float64 `xml:"spinetextwidth,attr"`
	MaxFontHeight float64 `xml:"maxfontheight,attr"`
}

type barcodeXML struct {
	Left   float64 `xml:"left,attr"`
	Bottom float64 `xml:"bottom,attr"`
	Width  float64 `xml:"width,attr"`
	Height float64 `xml:"height,attr"`
	Page   int     `xml:"pageNr,attr"`
}

// Load parses both CEWE XML documents and retains the FBB filesystem for geometry lookup.
func Load(configReader, productReader io.Reader, templates fs.FS) (*Catalog, error) {
	if templates == nil {
		return nil, errors.New("load CEWE catalog: template filesystem is required")
	}
	var config configDocument
	if err := xml.NewDecoder(configReader).Decode(&config); err != nil {
		return nil, fmt.Errorf("load CEWE generator config: %w", err)
	}
	var products productDocument
	if err := xml.NewDecoder(productReader).Decode(&products); err != nil {
		return nil, fmt.Errorf("load CEWE product catalog: %w", err)
	}
	productByName := make(map[string]productXML, len(products.Albums))
	for _, product := range products.Albums {
		if product.Name == "" {
			continue
		}
		productByName[product.Name] = product
	}
	return &Catalog{config: config, products: productByName, productOrder: products.Albums, templates: templates}, nil
}

// Products returns every physical product that also has a generator template mapping.
func (catalog *Catalog) Products() []Product {
	products := make([]Product, 0, len(catalog.productOrder))
	for _, physical := range catalog.productOrder {
		mapping, ok := catalog.configAlbum(physical.Name)
		if !ok {
			continue
		}
		pageCounts := make([]int, 0, len(physical.Spines))
		for _, spine := range physical.Spines {
			pageCounts = append(pageCounts, spine.Pages)
		}
		products = append(products, Product{
			AlbumID:    physical.Name,
			TitleKey:   mapping.Title,
			Format:     Format(mapping.Size),
			Binding:    Binding(physical.Binding),
			Paper:      effectivePaper(physical.Paper),
			PageCounts: pageCounts,
		})
	}
	return products
}

// ErrUnsupportedPageCount indicates that the selected product has no spine for the requested pages.
var ErrUnsupportedPageCount = errors.New("unsupported CEWE page count")

// SpineForSelection looks up the product's spine without loading interior or cover templates.
func (catalog *Catalog) SpineForSelection(selection Selection) (SpineParameters, error) {
	albumID, err := catalog.resolveSelection(selection)
	if err != nil {
		return SpineParameters{}, err
	}
	spine, _ := catalog.products[albumID].spine(selection.PageCount) // resolveSelection checked this count.
	return spine.parameters(), nil
}

// CreateParameters reproduces the Template Creator's selection and geometry calculations.
func (catalog *Catalog) CreateParameters(selection Selection) (TemplateParameters, error) {
	albumID, err := catalog.resolveSelection(selection)
	if err != nil {
		return TemplateParameters{}, err
	}
	return catalog.createParameters(albumID, selection)
}

func (catalog *Catalog) createParameters(albumID string, selection Selection) (TemplateParameters, error) {
	product, ok := catalog.products[albumID]
	if !ok {
		return TemplateParameters{}, fmt.Errorf("CEWE album %q is not in the product catalog", albumID)
	}
	mapping, ok := catalog.configAlbum(albumID)
	if !ok {
		return TemplateParameters{}, fmt.Errorf("CEWE album %q has no template mapping", albumID)
	}
	spine, ok := product.spine(selection.PageCount)
	if !ok {
		return TemplateParameters{}, fmt.Errorf("CEWE album %q does not support %d pages", albumID, selection.PageCount)
	}
	contentLink := firstNonempty(mapping.ContentTemplateLink, mapping.Link, albumID)
	coverLink := firstNonempty(mapping.CoverTemplateLink, mapping.Link, albumID)
	baselineSpine, ok := catalog.baselineSpine(coverLink)
	if !ok {
		baselineSpine = product.Spines[0].Width
	}
	contentTemplate, err := readContentTemplate(catalog.templates, contentLink+"_Content.fbb")
	if err != nil {
		return TemplateParameters{}, fmt.Errorf("read CEWE content template %q: %w", contentLink, err)
	}
	coverTemplate, err := readCoverTemplate(catalog.templates, coverLink+"_Cover.fbb", baselineSpine/xmlUnitsPerMM)
	if err != nil {
		return TemplateParameters{}, fmt.Errorf("read CEWE cover template %q: %w", coverLink, err)
	}

	photoPaper := strings.Contains(product.Paper, "fotopaper")
	if photoPaper {
		contentTemplate.Page.Safe.Inside = 0
	}
	spineParameters := spine.parameters()
	spineWidthMM := spine.Width / xmlUnitsPerMM
	coverWidthMM := coverTemplate.Page.WidthMM + spineWidthMM - coverTemplate.BaselineSpineMM
	panelWidthMM := (coverWidthMM - spineWidthMM) / 2
	backSafe := Rect{
		Left:   coverTemplate.OuterSafeMM,
		Top:    coverTemplate.TopSafeMM,
		Right:  panelWidthMM - coverTemplate.InnerSafeMM,
		Bottom: coverTemplate.Page.HeightMM - coverTemplate.BottomSafeMM,
	}
	frontSafe := Rect{
		Left:   panelWidthMM + spineWidthMM + coverTemplate.InnerSafeMM,
		Top:    coverTemplate.TopSafeMM,
		Right:  coverWidthMM - coverTemplate.OuterSafeMM,
		Bottom: coverTemplate.Page.HeightMM - coverTemplate.BottomSafeMM,
	}
	parameters := TemplateParameters{
		AlbumID:   albumID,
		Selection: selection,
		Content: ContentParameters{
			PageCount:  selection.PageCount,
			PhotoPaper: photoPaper,
			Page:       contentTemplate.Page,
		},
		Cover: CoverParameters{
			Page:          coverTemplate.Page,
			PanelWidthMM:  panelWidthMM,
			PanelHeightMM: coverTemplate.Page.HeightMM,
			Spine:         spineParameters,
			HingeWidthMM:  coverTemplate.HingeWidthMM,
			BackSafe:      backSafe,
			FrontSafe:     frontSafe,
		},
	}
	parameters.Cover.Page.WidthMM = coverWidthMM
	if len(product.Barcodes) > 0 {
		barcode := product.Barcodes[0]
		parameters.Cover.Barcode = &Barcode{
			PageNumber: barcode.Page,
			LeftMM:     barcode.Left / xmlUnitsPerMM,
			TopMM:      (barcode.Bottom - barcode.Height) / xmlUnitsPerMM,
			WidthMM:    barcode.Width / xmlUnitsPerMM,
			HeightMM:   barcode.Height / xmlUnitsPerMM,
		}
	}
	normalizeTemplateParameters(&parameters)
	return parameters, nil
}

func normalizeTemplateParameters(parameters *TemplateParameters) {
	parameters.Content.Page = normalizedPageSpec(parameters.Content.Page)
	parameters.Cover.Page = normalizedPageSpec(parameters.Cover.Page)
	parameters.Cover.PanelWidthMM = roundMM(parameters.Cover.PanelWidthMM)
	parameters.Cover.PanelHeightMM = roundMM(parameters.Cover.PanelHeightMM)
	parameters.Cover.HingeWidthMM = roundMM(parameters.Cover.HingeWidthMM)
	parameters.Cover.BackSafe = normalizedRect(parameters.Cover.BackSafe)
	parameters.Cover.FrontSafe = normalizedRect(parameters.Cover.FrontSafe)
	if parameters.Cover.Barcode != nil {
		parameters.Cover.Barcode.LeftMM = roundMM(parameters.Cover.Barcode.LeftMM)
		parameters.Cover.Barcode.TopMM = roundMM(parameters.Cover.Barcode.TopMM)
		parameters.Cover.Barcode.WidthMM = roundMM(parameters.Cover.Barcode.WidthMM)
		parameters.Cover.Barcode.HeightMM = roundMM(parameters.Cover.Barcode.HeightMM)
	}
}

func normalizedPageSpec(page PageSpec) PageSpec {
	page.WidthMM = roundMM(page.WidthMM)
	page.HeightMM = roundMM(page.HeightMM)
	page.Bleed = normalizedBleed(page.Bleed)
	page.Safe = normalizedInsets(page.Safe)
	return page
}

func normalizedBleed(bleed Bleed) Bleed {
	return Bleed{Top: roundMM(bleed.Top), Bottom: roundMM(bleed.Bottom), Inside: roundMM(bleed.Inside), Outside: roundMM(bleed.Outside)}
}

func normalizedInsets(insets Insets) Insets {
	return Insets{Top: roundMM(insets.Top), Bottom: roundMM(insets.Bottom), Inside: roundMM(insets.Inside), Outside: roundMM(insets.Outside)}
}

func normalizedRect(rect Rect) Rect {
	return Rect{Left: roundMM(rect.Left), Top: roundMM(rect.Top), Right: roundMM(rect.Right), Bottom: roundMM(rect.Bottom)}
}

func roundMM(value float64) float64 {
	return math.Round(value*1_000_000) / 1_000_000
}

func (catalog *Catalog) resolveSelection(selection Selection) (string, error) {
	if selection.Binding == "" || selection.Paper == "" || selection.Format == "" || selection.PageCount == 0 {
		return "", errors.New("CEWE selection requires binding, paper, format, and page count")
	}

	// The Java selection model keeps the last product matching the first three fields.
	albumID := ""
	for _, product := range catalog.productOrder {
		mapping, ok := catalog.configAlbum(product.Name)
		if !ok {
			continue
		}
		if Binding(product.Binding) == selection.Binding &&
			effectivePaper(product.Paper) == selection.Paper &&
			Format(mapping.Size) == selection.Format {
			albumID = product.Name
		}
	}
	if albumID == "" {
		return "", fmt.Errorf(
			"no CEWE product matches binding %q, paper %q, and format %q",
			selection.Binding,
			selection.Paper,
			selection.Format,
		)
	}
	if _, ok := catalog.products[albumID].spine(selection.PageCount); !ok {
		return "", fmt.Errorf(
			"%w: CEWE product %q does not support %d pages for binding %q, paper %q, and format %q",
			ErrUnsupportedPageCount, albumID,
			selection.PageCount,
			selection.Binding,
			selection.Paper,
			selection.Format,
		)
	}
	return albumID, nil
}

func effectivePaper(value string) Paper {
	if value == "" {
		return PaperDigitalPrintStandard
	}
	return Paper(value)
}

func (catalog *Catalog) configAlbum(name string) (configAlbumXML, bool) {
	for _, album := range catalog.config.Albums {
		if album.Name == name {
			return album, true
		}
	}
	return configAlbumXML{}, false
}

func (catalog *Catalog) baselineSpine(templateName string) (float64, bool) {
	for _, template := range catalog.config.BasicCoverTemplates {
		if template.Name == templateName {
			return template.SpineWidth, true
		}
	}
	return 0, false
}

// parameters converts catalog spine units to normalized millimetres.
func (spine spineXML) parameters() SpineParameters {
	return SpineParameters{
		WidthMM:         roundMM(spine.Width / xmlUnitsPerMM),
		TextWidthMM:     roundMM(spine.TextWidth / xmlUnitsPerMM),
		MaxTextHeightMM: roundMM(spine.MaxFontHeight / xmlUnitsPerMM),
	}
}

func (product productXML) spine(pageCount int) (spineXML, bool) {
	for _, spine := range product.Spines {
		if spine.Pages == pageCount {
			return spine, true
		}
	}
	return spineXML{}, false
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
