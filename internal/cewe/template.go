package cewe

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"sort"
	"strconv"
	"strings"
)

const pointsPerMM = 72.0 / 25.4

type contentTemplate struct {
	Page PageSpec
}

type coverTemplate struct {
	Page            PageSpec
	BaselineSpineMM float64
	OuterSafeMM     float64
	InnerSafeMM     float64
	TopSafeMM       float64
	BottomSafeMM    float64
	HingeWidthMM    float64
}

type preferencesXML struct {
	Document documentPreferenceXML `xml:"DocumentPreference"`
}

type documentPreferenceXML struct {
	PageHeight   float64 `xml:"PageHeight,attr"`
	PageWidth    float64 `xml:"PageWidth,attr"`
	BleedTop     float64 `xml:"DocumentBleedTopOffset,attr"`
	BleedBottom  float64 `xml:"DocumentBleedBottomOffset,attr"`
	BleedInside  float64 `xml:"DocumentBleedInsideOrLeftOffset,attr"`
	BleedOutside float64 `xml:"DocumentBleedOutsideOrRightOffset,attr"`
}

type marginPreferenceXML struct {
	Top    float64 `xml:"Top,attr"`
	Bottom float64 `xml:"Bottom,attr"`
	Left   float64 `xml:"Left,attr"`
	Right  float64 `xml:"Right,attr"`
}

type frameXML struct {
	ParentStory   string `xml:"ParentStory,attr"`
	FillColor     string `xml:"FillColor,attr"`
	ItemTransform string `xml:"ItemTransform,attr"`
	Properties    struct {
		PathGeometry struct {
			GeometryPath struct {
				Points struct {
					Items []pathPointXML `xml:"PathPointType"`
				} `xml:"PathPointArray"`
			} `xml:"GeometryPathType"`
		} `xml:"PathGeometry"`
	} `xml:"Properties"`
}

type pathPointXML struct {
	Anchor string `xml:"Anchor,attr"`
}

type bounds struct {
	left, top, right, bottom float64
}

func readContentTemplate(templateFS fs.FS, filename string) (contentTemplate, error) {
	archive, err := openTemplate(templateFS, filename)
	if err != nil {
		return contentTemplate{}, err
	}
	page, err := readPageSpec(archive)
	if err != nil {
		return contentTemplate{}, err
	}
	spread, err := readArchiveFile(archive, "Spreads/Spread_0203.xml")
	if err != nil {
		return contentTemplate{}, err
	}
	var margin marginPreferenceXML
	if err := decodeFirstElement(spread, "MarginPreference", &margin); err != nil {
		return contentTemplate{}, fmt.Errorf("read content safe margins: %w", err)
	}
	page.Safe = Insets{
		Top:     margin.Top / pointsPerMM,
		Bottom:  margin.Bottom / pointsPerMM,
		Inside:  margin.Left / pointsPerMM,
		Outside: margin.Right / pointsPerMM,
	}
	return contentTemplate{Page: page}, nil
}

func readCoverTemplate(templateFS fs.FS, filename string, baselineSpineMM float64) (coverTemplate, error) {
	archive, err := openTemplate(templateFS, filename)
	if err != nil {
		return coverTemplate{}, err
	}
	page, err := readPageSpec(archive)
	if err != nil {
		return coverTemplate{}, err
	}
	spread, err := readArchiveFile(archive, "Spreads/Spread_cover.xml")
	if err != nil {
		return coverTemplate{}, err
	}
	stories, err := readStories(archive)
	if err != nil {
		return coverTemplate{}, err
	}
	frames, err := readPageItems(spread)
	if err != nil {
		return coverTemplate{}, err
	}
	pageBounds := bounds{left: -page.WidthMM / 2, top: -page.HeightMM / 2, right: page.WidthMM / 2, bottom: page.HeightMM / 2}
	paperBounds := make([]bounds, 0, 2)
	hingeWidths := make([]float64, 0, 2)
	for _, frame := range frames {
		frameBounds, err := transformedBounds(frame)
		if err != nil {
			return coverTemplate{}, err
		}
		frameBounds = pointsBoundsToMM(frameBounds)
		if frame.FillColor == "Color/Paper" {
			paperBounds = append(paperBounds, frameBounds)
		}
		if strings.Contains(stories[frame.ParentStory], "%$creasetext$%") {
			hingeWidths = append(hingeWidths, frameBounds.right-frameBounds.left)
		}
	}
	if len(paperBounds) < 2 {
		return coverTemplate{}, errors.New("cover template has fewer than two paper-filled safe areas")
	}
	sort.Slice(paperBounds, func(i, j int) bool {
		return boundsArea(paperBounds[i]) > boundsArea(paperBounds[j])
	})
	paperBounds = paperBounds[:2]
	sort.Slice(paperBounds, func(i, j int) bool {
		return paperBounds[i].left < paperBounds[j].left
	})
	backSafe, frontSafe := paperBounds[0], paperBounds[1]
	spineLeft := -baselineSpineMM / 2
	spineRight := baselineSpineMM / 2
	template := coverTemplate{
		Page:            page,
		BaselineSpineMM: baselineSpineMM,
		OuterSafeMM:     average(backSafe.left-pageBounds.left, pageBounds.right-frontSafe.right),
		InnerSafeMM:     average(spineLeft-backSafe.right, frontSafe.left-spineRight),
		TopSafeMM:       average(backSafe.top-pageBounds.top, frontSafe.top-pageBounds.top),
		BottomSafeMM:    average(pageBounds.bottom-backSafe.bottom, pageBounds.bottom-frontSafe.bottom),
	}
	if len(hingeWidths) > 0 {
		template.HingeWidthMM = average(hingeWidths...)
	}
	template.Page.Safe = Insets{
		Top:     template.TopSafeMM,
		Bottom:  template.BottomSafeMM,
		Inside:  template.InnerSafeMM,
		Outside: template.OuterSafeMM,
	}
	return template, nil
}

func openTemplate(templateFS fs.FS, filename string) (*zip.Reader, error) {
	content, err := fs.ReadFile(templateFS, filename)
	if err != nil {
		return nil, err
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("open FBB archive: %w", err)
	}
	return archive, nil
}

func readPageSpec(archive *zip.Reader) (PageSpec, error) {
	content, err := readArchiveFile(archive, "Resources/Preferences.xml")
	if err != nil {
		return PageSpec{}, err
	}
	var preferences preferencesXML
	if err := xml.Unmarshal(content, &preferences); err != nil {
		return PageSpec{}, fmt.Errorf("decode IDML preferences: %w", err)
	}
	document := preferences.Document
	return PageSpec{
		WidthMM:  document.PageWidth / pointsPerMM,
		HeightMM: document.PageHeight / pointsPerMM,
		Bleed: Bleed{
			Top:     document.BleedTop / pointsPerMM,
			Bottom:  document.BleedBottom / pointsPerMM,
			Inside:  document.BleedInside / pointsPerMM,
			Outside: document.BleedOutside / pointsPerMM,
		},
	}, nil
}

func readArchiveFile(archive *zip.Reader, name string) ([]byte, error) {
	for _, file := range archive.File {
		if file.Name != name {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return nil, err
		}
		content, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		return content, nil
	}
	return nil, fmt.Errorf("FBB entry %q not found", name)
}

func decodeFirstElement(content []byte, localName string, destination any) error {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("element %q not found", localName)
		}
		if err != nil {
			return err
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != localName {
			continue
		}
		return decoder.DecodeElement(destination, &start)
	}
}

func readPageItems(content []byte) ([]frameXML, error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	frames := []frameXML{}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return frames, nil
		}
		if err != nil {
			return nil, fmt.Errorf("decode cover spread: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "TextFrame" && start.Name.Local != "Rectangle" {
			continue
		}
		var frame frameXML
		if err := decoder.DecodeElement(&frame, &start); err != nil {
			return nil, fmt.Errorf("decode cover text frame: %w", err)
		}
		frames = append(frames, frame)
	}
}

func readStories(archive *zip.Reader) (map[string]string, error) {
	stories := map[string]string{}
	for _, file := range archive.File {
		if !strings.HasPrefix(file.Name, "Stories/") || !strings.HasSuffix(file.Name, ".xml") {
			continue
		}
		content, err := readArchiveFile(archive, file.Name)
		if err != nil {
			return nil, err
		}
		decoder := xml.NewDecoder(bytes.NewReader(content))
		storyID := ""
		var text strings.Builder
		for {
			token, err := decoder.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("decode story %q: %w", file.Name, err)
			}
			switch token := token.(type) {
			case xml.StartElement:
				if token.Name.Local == "Story" {
					storyID = attribute(token.Attr, "Self")
				}
				if token.Name.Local == "Content" {
					var value string
					if err := decoder.DecodeElement(&value, &token); err != nil {
						return nil, err
					}
					text.WriteString(value)
				}
			}
		}
		if storyID != "" {
			stories[storyID] = text.String()
		}
	}
	return stories, nil
}

func transformedBounds(frame frameXML) (bounds, error) {
	matrix, err := parseNumbers(frame.ItemTransform, 6)
	if err != nil {
		return bounds{}, fmt.Errorf("parse frame transform: %w", err)
	}
	result := bounds{left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1)}
	for _, point := range frame.Properties.PathGeometry.GeometryPath.Points.Items {
		coordinates, err := parseNumbers(point.Anchor, 2)
		if err != nil {
			return bounds{}, fmt.Errorf("parse frame anchor: %w", err)
		}
		x := matrix[0]*coordinates[0] + matrix[2]*coordinates[1] + matrix[4]
		y := matrix[1]*coordinates[0] + matrix[3]*coordinates[1] + matrix[5]
		result.left = min(result.left, x)
		result.right = max(result.right, x)
		result.top = min(result.top, y)
		result.bottom = max(result.bottom, y)
	}
	if math.IsInf(result.left, 0) {
		return bounds{}, errors.New("frame has no path points")
	}
	return result, nil
}

func parseNumbers(value string, count int) ([]float64, error) {
	fields := strings.Fields(value)
	if len(fields) != count {
		return nil, fmt.Errorf("expected %d numbers, got %d", count, len(fields))
	}
	values := make([]float64, count)
	for index, field := range fields {
		value, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return nil, err
		}
		values[index] = value
	}
	return values, nil
}

func pointsBoundsToMM(value bounds) bounds {
	return bounds{
		left:   value.left / pointsPerMM,
		top:    value.top / pointsPerMM,
		right:  value.right / pointsPerMM,
		bottom: value.bottom / pointsPerMM,
	}
}

func boundsArea(value bounds) float64 {
	return (value.right - value.left) * (value.bottom - value.top)
}

func average(values ...float64) float64 {
	if len(values) == 0 {
		return 0
	}
	total := 0.0
	for _, value := range values {
		total += value
	}
	return total / float64(len(values))
}

func attribute(attributes []xml.Attr, name string) string {
	for _, attribute := range attributes {
		if attribute.Name.Local == name {
			return attribute.Value
		}
	}
	return ""
}
