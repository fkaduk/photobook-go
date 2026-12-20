// Package assignments groups photos into book pages and persists manual adjustments.
package assignments

import (
	"errors"
	"math"
	"sort"
	"time"

	"photobook/internal/photos"
)

const eventTimeGapThreshold = 3 * time.Hour
const eventLocationDistanceThresholdKM = 25.0
const DefaultOrdinaryPhotosPerPage = 4
const MinOrdinaryPhotosPerPage = 1
const MaxOrdinaryPhotosPerPage = 8

var ErrInvalidDensity = errors.New("density must be between 1 and 8")

type PagePhotoIDs []int

// GroupPhotosIntoPages fills ordinary pages up to the limit, preserving event boundaries and chronology.
// Every favorite gets its own ordinary book page. Manual editing may override this arrangement.
func GroupPhotosIntoPages(sourcePhotos []photos.Photo, maxOrdinaryPhotosPerPage int) ([]PagePhotoIDs, error) {
	if maxOrdinaryPhotosPerPage < MinOrdinaryPhotosPerPage || maxOrdinaryPhotosPerPage > MaxOrdinaryPhotosPerPage {
		return nil, ErrInvalidDensity
	}
	chronologicalPhotos := make([]photos.Photo, 0, len(sourcePhotos))
	for _, photo := range sourcePhotos {
		if !photo.Excluded {
			chronologicalPhotos = append(chronologicalPhotos, photo)
		}
	}
	sortPhotosChronologically(chronologicalPhotos)
	photoPages := []PagePhotoIDs{}
	var currentPagePhotoIDs PagePhotoIDs
	for i, photo := range chronologicalPhotos {
		startsNewEvent := i > 0 && startsNewPhotoEvent(chronologicalPhotos[i-1], photo)
		if len(currentPagePhotoIDs) > 0 && (startsNewEvent || photo.Favorite || len(currentPagePhotoIDs) >= maxOrdinaryPhotosPerPage) {
			photoPages = append(photoPages, currentPagePhotoIDs)
			currentPagePhotoIDs = nil
		}
		if photo.Favorite {
			photoPages = append(photoPages, PagePhotoIDs{photo.ID})
			continue
		}
		currentPagePhotoIDs = append(currentPagePhotoIDs, photo.ID)
	}
	if len(currentPagePhotoIDs) > 0 {
		photoPages = append(photoPages, currentPagePhotoIDs)
	}
	return photoPages, nil
}

// SplitPhotosIntoPages partitions photos chronologically into exactly two pages.
func SplitPhotosIntoPages(sourcePhotos []photos.Photo) [2]PagePhotoIDs {
	chronologicalPhotos := append([]photos.Photo{}, sourcePhotos...)
	sortPhotosChronologically(chronologicalPhotos)

	splitIndex := (len(chronologicalPhotos) + 1) / 2
	closestBoundaryImbalance := len(chronologicalPhotos) + 1
	for i := 1; i < len(chronologicalPhotos); i++ {
		if !startsNewSplitEvent(chronologicalPhotos[i-1], chronologicalPhotos[i]) {
			continue
		}
		boundaryImbalance := abs(len(chronologicalPhotos) - 2*i)
		if boundaryImbalance < closestBoundaryImbalance || boundaryImbalance == closestBoundaryImbalance && i > splitIndex {
			splitIndex = i
			closestBoundaryImbalance = boundaryImbalance
		}
	}

	photoPages := [2]PagePhotoIDs{{}, {}}
	for i, photo := range chronologicalPhotos {
		pageIndex := 0
		if i >= splitIndex {
			pageIndex = 1
		}
		photoPages[pageIndex] = append(photoPages[pageIndex], photo.ID)
	}
	return photoPages
}

// startsNewSplitEvent considers event metadata only when both photos are dated.
func startsNewSplitEvent(previousPhoto, currentPhoto photos.Photo) bool {
	if previousPhoto.Captured == "" || currentPhoto.Captured == "" {
		return false
	}
	return startsNewPhotoEvent(previousPhoto, currentPhoto)
}

// sortPhotosChronologically orders known capture times first and uses IDs to break ties.
func sortPhotosChronologically(photosToSort []photos.Photo) {
	sort.Slice(photosToSort, func(i, j int) bool {
		firstPhoto, secondPhoto := photosToSort[i], photosToSort[j]
		if (firstPhoto.Captured == "") != (secondPhoto.Captured == "") {
			return firstPhoto.Captured != ""
		}
		if firstPhoto.Captured != secondPhoto.Captured {
			return firstPhoto.Captured < secondPhoto.Captured
		}
		return firstPhoto.ID < secondPhoto.ID
	})
}

// startsNewPhotoEvent uses neighboring camera times and GPS fixes, never guessed timezones.
func startsNewPhotoEvent(previousPhoto, currentPhoto photos.Photo) bool {
	if previousPhoto.Captured == "" || currentPhoto.Captured == "" {
		return (previousPhoto.Captured == "") != (currentPhoto.Captured == "")
	}
	previousCaptureTime, previousTimeErr := time.Parse("2006-01-02 15:04:05", previousPhoto.Captured)
	currentCaptureTime, currentTimeErr := time.Parse("2006-01-02 15:04:05", currentPhoto.Captured)
	if previousTimeErr == nil && currentTimeErr == nil {
		if previousCaptureTime.Format("2006-01-02") != currentCaptureTime.Format("2006-01-02") || currentCaptureTime.Sub(previousCaptureTime) > eventTimeGapThreshold {
			return true
		}
	}
	if previousPhoto.Latitude.Valid && previousPhoto.Longitude.Valid && currentPhoto.Latitude.Valid && currentPhoto.Longitude.Valid {
		return greatCircleDistanceKM(previousPhoto.Latitude.Float64, previousPhoto.Longitude.Float64, currentPhoto.Latitude.Float64, currentPhoto.Longitude.Float64) > eventLocationDistanceThresholdKM
	}
	return false
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// greatCircleDistanceKM computes great-circle distance, clamping roundoff near antipodal points.
func greatCircleDistanceKM(lat1, lon1, lat2, lon2 float64) float64 {
	degreesToRadians := math.Pi / 180
	latitude1Radians, latitude2Radians := lat1*degreesToRadians, lat2*degreesToRadians
	latitudeDeltaRadians, longitudeDeltaRadians := (lat2-lat1)*degreesToRadians, (lon2-lon1)*degreesToRadians
	haversineTerm := math.Pow(math.Sin(latitudeDeltaRadians/2), 2) + math.Cos(latitude1Radians)*math.Cos(latitude2Radians)*math.Pow(math.Sin(longitudeDeltaRadians/2), 2)
	return 6371 * 2 * math.Asin(math.Sqrt(min(1, max(0, haversineTerm))))
}
