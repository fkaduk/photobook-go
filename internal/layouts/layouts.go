// Package layouts generates physical, uncropped page geometry and saves selections.
package layouts

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"

	"photobook/internal/photos"
)

const MarginMM = 10.0
const GapMM = 4.0
const CandidateCount = 8
const TargetPrintPPI = 300

var ErrStaleSelection = errors.New("the page changed; review its new layout options")

type Placement struct {
	PhotoID                     int
	XMM, YMM, WidthMM, HeightMM float64
}

type Candidate struct {
	Number     int
	Placements []Placement
	Score      float64
}

type Store struct{ DB *sql.DB }

// PrintPPI reports the resolution when the edited photo fits inside the placement without cropping.
func (placement Placement) PrintPPI(photo photos.Photo) float64 {
	return 25.4 * max(float64(photo.Width)/placement.WidthMM, float64(photo.Height)/placement.HeightMM)
}

// FitSinglePhotoForPrint shrinks a lone low-resolution photo around its existing center.
// Apply it at render time so saved choices and layouts with multiple photos remain unchanged.
func FitSinglePhotoForPrint(candidate Candidate, pagePhotos []photos.Photo) (Candidate, bool) {
	if len(pagePhotos) != 1 || len(candidate.Placements) != 1 {
		return candidate, false
	}
	photo, placement := pagePhotos[0], candidate.Placements[0]
	if photo.ID != placement.PhotoID || photo.Width <= 0 || photo.Height <= 0 || placement.WidthMM <= 0 || placement.HeightMM <= 0 {
		return candidate, false
	}
	scale := placement.PrintPPI(photo) / TargetPrintPPI
	if scale >= 1 {
		return candidate, false
	}
	width, height := placement.WidthMM*scale, placement.HeightMM*scale
	placement.XMM += (placement.WidthMM - width) / 2
	placement.YMM += (placement.HeightMM - height) / 2
	placement.WidthMM, placement.HeightMM = width, height
	candidate.Placements = []Placement{placement}
	return candidate, true
}

// Fingerprint identifies all inputs that influence the candidate geometry.
func Fingerprint(widthMM, heightMM float64, pagePhotos []photos.Photo) string {
	type photoInput struct {
		ID, Width, Height int
		Digest            string
		Favorite          bool
	}
	inputs := make([]photoInput, 0, len(pagePhotos))
	for _, photo := range pagePhotos {
		inputs = append(inputs, photoInput{photo.ID, photo.Width, photo.Height, photo.SHA256Digest, photo.Favorite})
	}
	// Only JSON-safe metadata is included; imported image dimensions are positive integers.
	encoded, _ := json.Marshal(struct {
		Version       int
		Width, Height float64
		Photos        []photoInput
	}{1, widthMM, heightMM, inputs})
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

// Generate returns CandidateCount deterministic options without changing membership, or nil
// when fixed margins and gaps leave no room for all of the page's photos.
// Bounded row/column partitions and cyclic/reversed orders avoid factorial search.
func Generate(widthMM, heightMM float64, pagePhotos []photos.Photo) []Candidate {
	if len(pagePhotos) == 0 {
		candidates := make([]Candidate, CandidateCount)
		for i := range candidates {
			candidates[i].Number = i + 1
		}
		return candidates
	}
	var candidates []Candidate
	seen := map[string]bool{}
	orderCount := min(len(pagePhotos), 8)
	for rotation := 0; rotation < orderCount; rotation++ {
		for _, reverse := range []bool{false, true} {
			orderedPhotos := make([]photos.Photo, len(pagePhotos))
			for i := range orderedPhotos {
				index := (i + rotation) % len(pagePhotos)
				if reverse {
					index = len(pagePhotos) - 1 - index
				}
				orderedPhotos[i] = pagePhotos[index]
			}
			for bands := 1; bands <= min(len(pagePhotos), int(math.Ceil(math.Sqrt(float64(len(pagePhotos)))))*2+2); bands++ {
				for _, columns := range []bool{false, true} {
					candidate := arrange(widthMM, heightMM, orderedPhotos, bands, columns)
					if len(candidate.Placements) != len(pagePhotos) {
						continue
					}
					encoded, _ := json.Marshal(candidate.Placements)
					if !seen[string(encoded)] {
						seen[string(encoded)] = true
						candidates = append(candidates, candidate)
					}
				}
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	// Small memberships have fewer structural choices: add centered inset variants
	// while retaining the physical gap rather than scaling the whole arrangement.
	for len(candidates) < CandidateCount {
		inset := float64(len(candidates)) * 2
		variant := arrange(widthMM-2*inset, heightMM-2*inset, pagePhotos, 1, false)
		for i := range variant.Placements {
			placement := &variant.Placements[i]
			placement.XMM += inset
			placement.YMM += inset
		}
		candidates = append(candidates, variant)
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Score > candidates[j].Score })
	for i := 0; i < CandidateCount; i++ {
		candidates[i].Number = i + 1
	}
	return candidates[:CandidateCount]
}

// arrange fits equal-height rows (or equal-width columns) without cropping photos.
func arrange(widthMM, heightMM float64, pagePhotos []photos.Photo, bands int, columns bool) Candidate {
	usableWidth, usableHeight := widthMM-2*MarginMM, heightMM-2*MarginMM
	if columns {
		usableWidth, usableHeight = usableHeight, usableWidth
	}
	bandHeight := (usableHeight - float64(bands-1)*GapMM) / float64(bands)
	if bandHeight <= 0 || bands > len(pagePhotos) {
		return Candidate{}
	}
	candidate := Candidate{}
	for band := 0; band < bands; band++ {
		start, end := band*len(pagePhotos)/bands, (band+1)*len(pagePhotos)/bands
		aspectSum := 0.0
		for _, photo := range pagePhotos[start:end] {
			aspect := float64(photo.Width) / float64(photo.Height)
			if columns {
				aspect = 1 / aspect
			}
			aspectSum += aspect
		}
		gap := GapMM
		photoHeight := math.Min(bandHeight, (usableWidth-float64(end-start-1)*gap)/aspectSum)
		if photoHeight <= 0 {
			return Candidate{}
		}
		rowWidth := photoHeight*aspectSum + float64(end-start-1)*gap
		x := MarginMM + (usableWidth-rowWidth)/2
		y := MarginMM + float64(band)*(bandHeight+GapMM) + (bandHeight-photoHeight)/2
		for _, photo := range pagePhotos[start:end] {
			aspect := float64(photo.Width) / float64(photo.Height)
			if columns {
				aspect = 1 / aspect
			}
			placement := Placement{photo.ID, x, y, photoHeight * aspect, photoHeight}
			if columns {
				placement.XMM, placement.YMM = y, x
				placement.WidthMM, placement.HeightMM = placement.HeightMM, placement.WidthMM
			}
			candidate.Placements = append(candidate.Placements, placement)
			weight := 1.0
			if photo.Favorite {
				weight = 1.6
			}
			candidate.Score += weight * placement.WidthMM * placement.HeightMM
			x += photoHeight*aspect + gap
		}
	}
	// Reward balanced visible sizes alongside total area and favorite emphasis.
	minimumArea := math.Inf(1)
	for _, placement := range candidate.Placements {
		minimumArea = math.Min(minimumArea, placement.WidthMM*placement.HeightMM)
	}
	candidate.Score += minimumArea * float64(len(pagePhotos)) * 0.2
	return candidate
}

// Selected loads saved geometry only while the page inputs still match.
func (s *Store) Selected(projectID, pageID int, fingerprint string) (Candidate, bool, error) {
	var encoded []byte
	err := s.DB.QueryRow(`SELECT geometry FROM page_layouts WHERE project_id=? AND page_id=? AND fingerprint=?`, projectID, pageID, fingerprint).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return Candidate{}, false, nil
	}
	if err != nil {
		return Candidate{}, false, err
	}
	var candidate Candidate
	err = json.Unmarshal(encoded, &candidate)
	return candidate, err == nil, err
}

// Save validates page inputs inside the write transaction before saving physical geometry.
func (s *Store) Save(projectID, pageID int, fingerprint string, widthMM, heightMM float64, candidate Candidate) (resultErr error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			resultErr = errors.Join(resultErr, err)
		}
	}()
	var currentWidth, currentHeight float64
	err = tx.QueryRow(`SELECT f.width_mm,f.height_mm FROM book_pages b JOIN projects p ON p.id=b.project_id JOIN book_formats f ON f.id=p.book_format_id WHERE b.project_id=? AND b.id=?`, projectID, pageID).Scan(&currentWidth, &currentHeight)
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT p.id,p.hash,coalesce(e.width,p.width),coalesce(e.height,p.height),p.favorite FROM photos p JOIN page_photos pp ON pp.photo_id=p.id AND pp.project_id=p.project_id LEFT JOIN photo_edits e ON e.photo_id=p.id WHERE pp.project_id=? AND pp.page_id=? AND p.excluded=0 ORDER BY p.captured IS NULL,p.captured,p.id`, projectID, pageID)
	if err != nil {
		return err
	}
	var currentPhotos []photos.Photo
	for rows.Next() {
		var photo photos.Photo
		if err := rows.Scan(&photo.ID, &photo.SHA256Digest, &photo.Width, &photo.Height, &photo.Favorite); err != nil {
			rows.Close()
			return err
		}
		currentPhotos = append(currentPhotos, photo)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if currentWidth != widthMM || currentHeight != heightMM || Fingerprint(widthMM, heightMM, currentPhotos) != fingerprint {
		return ErrStaleSelection
	}
	encoded, err := json.Marshal(candidate)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO page_layouts(page_id,project_id,fingerprint,geometry) VALUES(?,?,?,?) ON CONFLICT(page_id) DO UPDATE SET fingerprint=excluded.fingerprint,geometry=excluded.geometry`, pageID, projectID, fingerprint, encoded)
	if err != nil {
		return err
	}
	return tx.Commit()
}
