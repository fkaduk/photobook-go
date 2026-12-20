package cewe

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"
	"testing/fstest"
)

func testFBB(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, content := range files {
		file, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func testPreferences(widthMM, heightMM, topBleedMM, bottomBleedMM, insideBleedMM, outsideBleedMM float64) string {
	return fmt.Sprintf(`<Root><DocumentPreference PageHeight="%f" PageWidth="%f" DocumentBleedTopOffset="%f" DocumentBleedBottomOffset="%f" DocumentBleedInsideOrLeftOffset="%f" DocumentBleedOutsideOrRightOffset="%f"/></Root>`,
		heightMM*pointsPerMM, widthMM*pointsPerMM, topBleedMM*pointsPerMM, bottomBleedMM*pointsPerMM, insideBleedMM*pointsPerMM, outsideBleedMM*pointsPerMM)
}

func testFrame(story, fill, transform string, left, top, right, bottom float64) string {
	return fmt.Sprintf(`<TextFrame ParentStory="%s" FillColor="%s" ItemTransform="%s"><Properties><PathGeometry><GeometryPathType><PathPointArray>
<PathPointType Anchor="%f %f"/><PathPointType Anchor="%f %f"/><PathPointType Anchor="%f %f"/><PathPointType Anchor="%f %f"/>
</PathPointArray></GeometryPathType></PathGeometry></Properties></TextFrame>`, story, fill, transform, left, top, right, top, right, bottom, left, bottom)
}

func near(want, got float64) bool {
	difference := want - got
	return difference > -0.000001 && difference < 0.000001
}

// TestCatalogCreateParameters reproduces the generator's ALB100 selection and geometry transformation.
func TestCatalogCreateParameters(t *testing.T) {
	config := `<tcconfig>
<basic_cover_templates><template name="XL_Hard" spinewidth="75"/></basic_cover_templates>
<fotobookdefinitions><album name="ALB100" albumsize="large_square" albumlinkcontent="XL" albumlinkcover="XL_Hard"/></fotobookdefinitions>
</tcconfig>`
	products := `<fotobookdefinitions><album name="ALB100" paper="fotopaper-matte" binding="hardcover">
<barcodes><barcode left="1410" bottom="3020" width="330" height="121" pageNr="0"/></barcodes>
<spines><spine pages="30" width="90" spinetextwidth="90" maxfontheight="20"/></spines>
</album></fotobookdefinitions>`
	contentFBB := testFBB(t, map[string]string{
		"Resources/Preferences.xml": testPreferences(290, 290, 3, 3, 0, 3),
		"Spreads/Spread_0203.xml":   `<Spread><MarginPreference Top="25.5118110236" Bottom="25.5118110236" Left="34.0157480315" Right="25.5118110236"/></Spread>`,
	})
	identity := "1 0 0 1 0 0"
	coverSpread := `<Spread>` +
		testFrame("back", "Color/Paper", identity, -290.75*pointsPerMM, -139*pointsPerMM, -12.75*pointsPerMM, 139*pointsPerMM) +
		testFrame("front", "Color/Paper", identity, 12.75*pointsPerMM, -139*pointsPerMM, 290.75*pointsPerMM, 139*pointsPerMM) +
		testFrame("crease-left", "Swatch/None", identity, -12.75*pointsPerMM, -100, -3.75*pointsPerMM, 100) +
		testFrame("crease-right", "Swatch/None", identity, 3.75*pointsPerMM, -100, 12.75*pointsPerMM, 100) +
		`</Spread>`
	coverFBB := testFBB(t, map[string]string{
		"Resources/Preferences.xml": testPreferences(599.5, 296, 10, 10, 10, 10),
		"Spreads/Spread_cover.xml":  coverSpread,
		"Stories/crease-left.xml":   `<Root><Story Self="crease-left"><Content>%$creasetext$%</Content></Story></Root>`,
		"Stories/crease-right.xml":  `<Root><Story Self="crease-right"><Content>%$creasetext$%</Content></Story></Root>`,
	})
	templates := fstest.MapFS{
		"XL_Content.fbb":    &fstest.MapFile{Data: contentFBB},
		"XL_Hard_Cover.fbb": &fstest.MapFile{Data: coverFBB},
	}
	catalog, err := Load(bytes.NewBufferString(config), bytes.NewBufferString(products), templates)
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := catalog.CreateParameters(Selection{
		Binding:   BindingHardcover,
		Paper:     PaperPhotoPremiumMatte,
		Format:    FormatLargeSquare,
		PageCount: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	if parameters.AlbumID != "ALB100" {
		t.Fatalf("want ALB100, got %q", parameters.AlbumID)
	}
	for name, measurement := range map[string]struct{ want, got float64 }{
		"content width":         {290, parameters.Content.Page.WidthMM},
		"content outside safe":  {9, parameters.Content.Page.Safe.Outside},
		"content inside safe":   {0, parameters.Content.Page.Safe.Inside},
		"cover width":           {601, parameters.Cover.Page.WidthMM},
		"cover height":          {296, parameters.Cover.Page.HeightMM},
		"cover panel":           {296, parameters.Cover.PanelWidthMM},
		"spine width":           {9, parameters.Cover.Spine.WidthMM},
		"spine text width":      {9, parameters.Cover.Spine.TextWidthMM},
		"spine max text height": {2, parameters.Cover.Spine.MaxTextHeightMM},
		"hinge":                 {9, parameters.Cover.HingeWidthMM},
		"back safe left":        {9, parameters.Cover.BackSafe.Left},
		"front safe left":       {314, parameters.Cover.FrontSafe.Left},
		"barcode top":           {289.9, parameters.Cover.Barcode.TopMM},
	} {
		if !near(measurement.want, measurement.got) {
			t.Errorf("%s: want %v, got %v", name, measurement.want, measurement.got)
		}
	}
}

// TestCatalogCreateParametersRejectsUnsupportedPages avoids the Java generator's zero-width fallback.
func TestCatalogCreateParametersRejectsUnsupportedPages(t *testing.T) {
	catalog, err := Load(
		bytes.NewBufferString(`<tcconfig><fotobookdefinitions><album name="ALB1" albumsize="square"/></fotobookdefinitions></tcconfig>`),
		bytes.NewBufferString(`<fotobookdefinitions><album name="ALB1" binding="hardcover"><spines><spine pages="26" width="75"/></spines></album></fotobookdefinitions>`),
		fstest.MapFS{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.CreateParameters(Selection{
		Binding:   BindingHardcover,
		Paper:     PaperDigitalPrintStandard,
		Format:    FormatSquare,
		PageCount: 30,
	}); err == nil {
		t.Fatal("unsupported page count was accepted")
	}
}

// TestCatalogResolveSelectionMatchesJavaProductOrder covers default paper and duplicate resolution.
func TestCatalogResolveSelectionMatchesJavaProductOrder(t *testing.T) {
	catalog, err := Load(
		bytes.NewBufferString(`<tcconfig><fotobookdefinitions>
<album name="ALB2" albumsize="square"/><album name="ALB1" albumsize="square"/>
</fotobookdefinitions></tcconfig>`),
		bytes.NewBufferString(`<fotobookdefinitions>
<album name="ALB1" binding="hardcover"><spines><spine pages="30"/><spine pages="26"/></spines></album>
<album name="ALB2" binding="hardcover"><spines><spine pages="30"/></spines></album>
</fotobookdefinitions>`),
		fstest.MapFS{},
	)
	if err != nil {
		t.Fatal(err)
	}
	selection := Selection{
		Binding:   BindingHardcover,
		Paper:     PaperDigitalPrintStandard,
		Format:    FormatSquare,
		PageCount: 30,
	}
	albumID, err := catalog.resolveSelection(selection)
	if err != nil {
		t.Fatal(err)
	}
	if albumID != "ALB2" {
		t.Fatalf("want last product ALB2, got %q", albumID)
	}
	products := catalog.Products()
	if products[0].Paper != PaperDigitalPrintStandard {
		t.Fatalf("want default paper %q, got %q", PaperDigitalPrintStandard, products[0].Paper)
	}
	if products[0].PageCounts[0] != 30 || products[0].PageCounts[1] != 26 {
		t.Fatalf("page counts were reordered: %v", products[0].PageCounts)
	}
}
