package layouts

import (
	"math"
	"reflect"
	"testing"

	"photobook/internal/photos"
)

// TestGeneratedGeometry verifies all options preserve identity, aspect ratios and printable bounds.
func TestGeneratedGeometry(t *testing.T) {
	for _, count := range []int{0, 1, 2, 3, 5, 8, 20} {
		var pagePhotos []photos.Photo
		for i := 0; i < count; i++ {
			pagePhotos = append(pagePhotos, photos.Photo{ID: i + 1, Width: 200 + i*97, Height: 450, Favorite: i == 0})
		}
		before := append([]photos.Photo(nil), pagePhotos...)
		candidates := Generate(210, 210, pagePhotos)
		if len(candidates) != CandidateCount {
			t.Fatalf("%d photos: got %d options", count, len(candidates))
		}
		if !reflect.DeepEqual(candidates, Generate(210, 210, pagePhotos)) || !reflect.DeepEqual(before, pagePhotos) {
			t.Fatal("generation is not deterministic or mutated inputs")
		}
		for _, candidate := range candidates {
			seen := map[int]bool{}
			for i, placement := range candidate.Placements {
				if seen[placement.PhotoID] {
					t.Fatal("duplicate photo")
				}
				seen[placement.PhotoID] = true
				photo := pagePhotos[placement.PhotoID-1]
				if math.Abs(placement.WidthMM/placement.HeightMM-float64(photo.Width)/float64(photo.Height)) > 1e-9 {
					t.Fatal("photo aspect ratio changed")
				}
				if placement.WidthMM <= 0 || placement.HeightMM <= 0 || placement.XMM < 10-1e-9 || placement.YMM < 10-1e-9 || placement.XMM+placement.WidthMM > 200+1e-9 || placement.YMM+placement.HeightMM > 200+1e-9 {
					t.Fatalf("outside printable bounds: %+v", placement)
				}
				for _, other := range candidate.Placements[:i] {
					if placement.XMM < other.XMM+other.WidthMM-1e-9 && other.XMM < placement.XMM+placement.WidthMM-1e-9 && placement.YMM < other.YMM+other.HeightMM-1e-9 && other.YMM < placement.YMM+placement.HeightMM-1e-9 {
						t.Fatal("photos overlap")
					}
				}
			}
			if len(seen) != count {
				t.Fatal("photos were lost")
			}
		}
		if count > 0 {
			for i := 1; i < len(candidates); i++ {
				if candidates[i].Score > candidates[i-1].Score {
					t.Fatal("options are not ranked")
				}
			}
		}
	}
}
