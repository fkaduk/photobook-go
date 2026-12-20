package assignments

import (
	"database/sql"
	"errors"
	"math"
	"math/rand"
	"reflect"
	"testing"

	"photobook/internal/photos"
)

// gps constructs an explicitly present GPS component, including valid zero coordinates.
func gps(value float64) sql.NullFloat64 { return sql.NullFloat64{Float64: value, Valid: true} }

// TestSplitPhotosIntoPages verifies the pure manual split rules independently of persistence.
func TestSplitPhotosIntoPages(t *testing.T) {
	tests := []struct {
		name  string
		input []photos.Photo
		want  [2]PagePhotoIDs
	}{
		{"zero photos", nil, [2]PagePhotoIDs{{}, {}}},
		{"one photo", []photos.Photo{{ID: 1}}, [2]PagePhotoIDs{{1}, {}}},
		{"balanced even", []photos.Photo{{ID: 1, Captured: "2026-07-18 09:00:00"}, {ID: 2, Captured: "2026-07-18 09:01:00"}, {ID: 3, Captured: "2026-07-18 09:02:00"}, {ID: 4, Captured: "2026-07-18 09:03:00"}}, [2]PagePhotoIDs{{1, 2}, {3, 4}}},
		{"chronology and odd extra on first", []photos.Photo{{ID: 5}, {ID: 3, Captured: "2026-07-18 09:00:00"}, {ID: 2, Captured: "2026-07-18 09:00:00"}, {ID: 4}, {ID: 1, Captured: "2026-07-18 08:00:00"}}, [2]PagePhotoIDs{{1, 2, 3}, {4, 5}}},
		{"closest event boundary", []photos.Photo{{ID: 1, Captured: "2026-07-17 09:00:00"}, {ID: 2, Captured: "2026-07-18 09:00:00"}, {ID: 3, Captured: "2026-07-18 09:01:00"}, {ID: 4, Captured: "2026-07-18 09:02:00"}, {ID: 5, Captured: "2026-07-19 09:00:00"}, {ID: 6, Captured: "2026-07-19 09:01:00"}}, [2]PagePhotoIDs{{1, 2, 3, 4}, {5, 6}}},
		{"equal event boundaries favor first page", []photos.Photo{{ID: 1, Captured: "2026-07-17 09:00:00"}, {ID: 2, Captured: "2026-07-17 09:01:00"}, {ID: 3, Captured: "2026-07-18 09:00:00"}, {ID: 4, Captured: "2026-07-18 09:01:00"}, {ID: 5, Captured: "2026-07-19 09:00:00"}, {ID: 6, Captured: "2026-07-19 09:01:00"}}, [2]PagePhotoIDs{{1, 2, 3, 4}, {5, 6}}},
		{"dated GPS boundary", []photos.Photo{{ID: 1, Captured: "2026-07-18 09:00:00", Latitude: gps(0), Longitude: gps(0)}, {ID: 2, Captured: "2026-07-18 09:01:00", Latitude: gps(0), Longitude: gps(1)}, {ID: 3, Captured: "2026-07-18 09:02:00"}, {ID: 4, Captured: "2026-07-18 09:03:00"}}, [2]PagePhotoIDs{{1}, {2, 3, 4}}},
		{"undated GPS is not a boundary", []photos.Photo{{ID: 1, Latitude: gps(0), Longitude: gps(0)}, {ID: 2, Latitude: gps(0), Longitude: gps(1)}, {ID: 3}}, [2]PagePhotoIDs{{1, 2}, {3}}},
		{"known to unknown is not a boundary", []photos.Photo{{ID: 1, Captured: "2026-07-18 09:00:00"}, {ID: 2, Captured: "2026-07-18 09:01:00"}, {ID: 3, Captured: "2026-07-18 09:02:00"}, {ID: 4}}, [2]PagePhotoIDs{{1, 2}, {3, 4}}},
		{"flags ignored and preserved", []photos.Photo{{ID: 1, Favorite: true}, {ID: 2, Excluded: true}, {ID: 3, Favorite: true}}, [2]PagePhotoIDs{{1, 2}, {3}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := append([]photos.Photo(nil), test.input...)
			if got := SplitPhotosIntoPages(test.input); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %#v want %#v", got, test.want)
			}
			if !reflect.DeepEqual(test.input, before) {
				t.Fatal("split mutated input")
			}
		})
	}
}

// TestGroupPhotosIntoPages verifies chronology, date/time/location boundaries and stable unknown ordering.
func TestGroupPhotosIntoPages(t *testing.T) {
	tests := []struct {
		name  string
		input []photos.Photo
		want  []PagePhotoIDs
	}{
		{"chronology", []photos.Photo{{ID: 2, Captured: "2026-07-18 10:00:00"}, {ID: 1, Captured: "2026-07-18 09:00:00"}}, []PagePhotoIDs{{1, 2}}},
		{"new day", []photos.Photo{{ID: 1, Captured: "2026-07-18 23:59:59"}, {ID: 2, Captured: "2026-07-19 00:00:00"}}, []PagePhotoIDs{{1}, {2}}},
		{"three hours allowed", []photos.Photo{{ID: 1, Captured: "2026-07-18 09:00:00"}, {ID: 2, Captured: "2026-07-18 12:00:00"}}, []PagePhotoIDs{{1, 2}}},
		{"time gap", []photos.Photo{{ID: 1, Captured: "2026-07-18 09:00:00"}, {ID: 2, Captured: "2026-07-18 12:00:01"}}, []PagePhotoIDs{{1}, {2}}},
		{"GPS jump", []photos.Photo{{ID: 1, Captured: "2026-07-18 09:00:00", Latitude: gps(0), Longitude: gps(0)}, {ID: 2, Captured: "2026-07-18 09:01:00", Latitude: gps(0), Longitude: gps(1)}}, []PagePhotoIDs{{1}, {2}}},
		{"missing GPS does not split", []photos.Photo{{ID: 1, Captured: "2026-07-18 09:00:00", Latitude: gps(0), Longitude: gps(0)}, {ID: 2, Captured: "2026-07-18 09:01:00"}}, []PagePhotoIDs{{1, 2}}},
		{"unknowns last by ID", []photos.Photo{{ID: 4}, {ID: 2}, {ID: 3, Captured: "2026-07-18 09:00:00"}}, []PagePhotoIDs{{3}, {2, 4}}},
		{"omitted", []photos.Photo{{ID: 1, Excluded: true}, {ID: 2, Favorite: true}}, []PagePhotoIDs{{2}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := append([]photos.Photo{}, test.input...)
			got, err := GroupPhotosIntoPages(test.input, DefaultOrdinaryPhotosPerPage)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("got %#v want %#v", got, test.want)
			}
			if !reflect.DeepEqual(test.input, before) {
				t.Fatal("planner mutated input")
			}
		})
	}
}

// TestFavoritePhotosGetDedicatedPages preserves chronology and isolates every favorite.
func TestFavoritePhotosGetDedicatedPages(t *testing.T) {
	input := []photos.Photo{{ID: 1, Favorite: true}, {ID: 2}, {ID: 3}, {ID: 4, Favorite: true}, {ID: 5, Favorite: true}, {ID: 6}}
	want := []PagePhotoIDs{{1}, {2, 3}, {4}, {5}, {6}}
	got, err := GroupPhotosIntoPages(input, MaxOrdinaryPhotosPerPage)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
}

// TestDensityControlsOrdinaryPages verifies supported densities and rejects invalid settings.
func TestDensityControlsOrdinaryPages(t *testing.T) {
	input := []photos.Photo{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}}
	for _, test := range []struct {
		ordinaryPhotosPerPage int
		want                  []PagePhotoIDs
	}{
		{1, []PagePhotoIDs{{1}, {2}, {3}, {4}, {5}}},
		{2, []PagePhotoIDs{{1, 2}, {3, 4}, {5}}},
		{4, []PagePhotoIDs{{1, 2, 3, 4}, {5}}},
		{8, []PagePhotoIDs{{1, 2, 3, 4, 5}}},
	} {
		got, err := GroupPhotosIntoPages(input, test.ordinaryPhotosPerPage)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Fatalf("density %d: got %#v want %#v", test.ordinaryPhotosPerPage, got, test.want)
		}
	}
	for _, ordinaryPhotosPerPage := range []int{-1, 0, 9} {
		if _, err := GroupPhotosIntoPages(input, ordinaryPhotosPerPage); !errors.Is(err, ErrInvalidDensity) {
			t.Fatalf("density %d: expected rejection, got %v", ordinaryPhotosPerPage, err)
		}
	}
}

const (
	testEarthRadiusKM = 6371.0
	maxGreatCircleKM  = math.Pi * testEarthRadiusKM
)

func TestGreatCircleDistanceKM_KnownDistances(t *testing.T) {
	oneDegreeKM := testEarthRadiusKM * math.Pi / 180
	quarterCircleKM := maxGreatCircleKM / 2

	tests := []struct {
		name              string
		lat1, lon1        float64
		lat2, lon2        float64
		wantKM, tolerance float64
	}{
		{"same point at origin", 0, 0, 0, 0, 0, 1e-9},
		{"same nonzero point", 51.5074, -0.1278, 51.5074, -0.1278, 0, 1e-9},
		{"one degree along equator", 0, 0, 0, 1, oneDegreeKM, 1e-9},
		{"one degree along meridian", 0, 0, 1, 0, oneDegreeKM, 1e-9},
		{"quarter equator", 0, 0, 0, 90, quarterCircleKM, 1e-9},
		{"equatorial antipodes", 0, 0, 0, 180, maxGreatCircleKM, 1e-9},
		{"north and south poles", 90, 0, -90, 0, maxGreatCircleKM, 1e-9},
		{"equator to north pole", 0, 42, 90, 42, quarterCircleKM, 1e-9},
		{"longitude irrelevant at north pole", 90, -160, 90, 100, 0, 1e-9},
		{"longitude irrelevant at south pole", -90, -180, -90, 180, 0, 1e-9},
		{"across international date line", 0, 179.5, 0, -179.5, oneDegreeKM, 1e-9},
		{"across prime meridian", 0, -0.5, 0, 0.5, oneDegreeKM, 1e-9},
		{"near pole opposite longitudes", 89.999, 0, 89.999, 180, 0.002 * oneDegreeKM, 1e-7},
		{"New York to London", 40.7128, -74.0060, 51.5074, -0.1278, 5570.22218, 0.01},
		{"Tokyo to Sydney", 35.6762, 139.6503, -33.8688, 151.2093, 7825.81862, 0.01},
		{"San Francisco to Los Angeles", 37.7749, -122.4194, 34.0522, -118.2437, 559.12058, 0.01},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := greatCircleDistanceKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2)
			assertDistanceNear(t, got, tt.wantKM, tt.tolerance)
		})
	}
}

func TestGreatCircleDistanceKM_NearAntipodes(t *testing.T) {
	tests := []struct {
		name       string
		lat1, lon1 float64
		lat2, lon2 float64
	}{
		{"exact non-equatorial antipodes", 12.345, 67.89, -12.345, -112.11},
		{"perturbed by 0.01 degree", 20, 30, -20, -149.99},
		{"perturbed by 0.0001 degree", -45, 60, 45, -119.9999},
		{"perturbed by 0.000001 degree", -17, 107, 17, -72.999999},
		// This pair produces a haversine term > 1 on Go/IEEE-754 float64,
		// so omitting the upper clamp would cause math.Asin to return NaN.
		{"upper-clamp regression", 67.11002814105953, -175.27556724261237, -67.110028105139079, 4.7244323556996148},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := greatCircleDistanceKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2)
			want := referenceGreatCircleKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2)
			assertFiniteAndBounded(t, got)
			// Haversine loses a little precision extremely close to antipodes;
			// 0.5 m absolute error is acceptable for this implementation.
			assertDistanceNear(t, got, want, 5e-4)
		})
	}
}

func TestGreatCircleDistanceKM_NearCoincidentPoints(t *testing.T) {
	tests := []struct {
		name       string
		lat1, lon1 float64
		lat2, lon2 float64
	}{
		{"tiny latitude change", 12.3, 45.6, 12.300000001, 45.6},
		{"tiny longitude change", -35.2, 100.4, -35.2, 100.400000001},
		{"tiny diagonal change", 70, -20, 70.000001, -19.999999},
		{"tiny date-line crossing", 0, 179.999999, 0, -179.999999},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := greatCircleDistanceKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2)
			want := referenceGreatCircleKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2)
			assertFiniteAndBounded(t, got)
			assertDistanceNear(t, got, want, 1e-6) // 1 mm
			if got <= 0 {
				t.Fatalf("distinct nearby points should have positive distance; got %.17g", got)
			}
		})
	}
}

func TestGreatCircleDistanceKM_LongitudePeriodicity(t *testing.T) {
	tests := []struct {
		lat1, lon1, lat2, lon2 float64
	}{
		{0, 179.5, 0, -179.5},
		{10, 20, -30, 140},
		{-73, -160, 60, 150},
	}

	for _, tt := range tests {
		baseline := greatCircleDistanceKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2)
		// Either longitude may be shifted by a complete revolution.
		shiftFirst := greatCircleDistanceKM(tt.lat1, tt.lon1+360, tt.lat2, tt.lon2)
		shiftSecond := greatCircleDistanceKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2-360)
		shiftBoth := greatCircleDistanceKM(tt.lat1, tt.lon1+360, tt.lat2, tt.lon2+360)
		for _, got := range []float64{shiftFirst, shiftSecond, shiftBoth} {
			assertDistanceNear(t, got, baseline, 1e-8)
		}
	}
}

func TestGreatCircleDistanceKM_DeterministicProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(20261014))
	for i := 0; i < 2000; i++ {
		lat1, lon1 := randomCoordinates(rng)
		lat2, lon2 := randomCoordinates(rng)
		lat3, lon3 := randomCoordinates(rng)

		d12 := greatCircleDistanceKM(lat1, lon1, lat2, lon2)
		d21 := greatCircleDistanceKM(lat2, lon2, lat1, lon1)
		d23 := greatCircleDistanceKM(lat2, lon2, lat3, lon3)
		d13 := greatCircleDistanceKM(lat1, lon1, lat3, lon3)
		d11 := greatCircleDistanceKM(lat1, lon1, lat1, lon1)

		for _, distance := range []float64{d12, d21, d23, d13, d11} {
			assertFiniteAndBounded(t, distance)
		}
		assertDistanceNear(t, d11, 0, 1e-9)   // Identity
		assertDistanceNear(t, d12, d21, 1e-9) // Symmetry
		if d13 > d12+d23+1e-8 {               // Triangle inequality
			t.Fatalf("sample %d: d(A,C)=%.12f > d(A,B)+d(B,C)=%.12f", i, d13, d12+d23)
		}
		want := referenceGreatCircleKM(lat1, lon1, lat2, lon2) // Independent formula
		if math.Abs(d12-want) > 5e-4 {
			t.Fatalf("sample %d: haversine %.12f km; independent reference %.12f km", i, d12, want)
		}
	}
}

func TestGreatCircleDistanceKM_NonFiniteInputs(t *testing.T) {
	tests := []struct {
		name       string
		lat1, lon1 float64
		lat2, lon2 float64
	}{
		{"NaN latitude", math.NaN(), 0, 0, 0},
		{"NaN longitude", 0, math.NaN(), 0, 0},
		{"infinite latitude", 0, 0, math.Inf(1), 0},
		{"infinite longitude", 0, 0, 0, math.Inf(-1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := greatCircleDistanceKM(tt.lat1, tt.lon1, tt.lat2, tt.lon2); !math.IsNaN(got) {
				t.Fatalf("expected NaN for non-finite input, got %v", got)
			}
		})
	}
}

func FuzzGreatCircleDistanceKM(f *testing.F) {
	for _, seed := range [][4]float64{
		{0, 0, 0, 0},
		{0, 0, 0, 180},
		{90, 0, -90, 0},
		{0, 179.999, 0, -179.999},
		{40.7128, -74.006, 51.5074, -0.1278},
		{67.11002814105953, -175.27556724261237, -67.110028105139079, 4.7244323556996148},
	} {
		f.Add(seed[0], seed[1], seed[2], seed[3])
	}

	f.Fuzz(func(t *testing.T, lat1, lon1, lat2, lon2 float64) {
		// Restrict fuzz cases to finite geographic coordinates.
		if !validLatitude(lat1) || !validLatitude(lat2) || !validLongitude(lon1) || !validLongitude(lon2) {
			t.Skip()
		}
		got := greatCircleDistanceKM(lat1, lon1, lat2, lon2)
		assertFiniteAndBounded(t, got)
		assertDistanceNear(t, got, greatCircleDistanceKM(lat2, lon2, lat1, lon1), 1e-9)
		assertDistanceNear(t, got, referenceGreatCircleKM(lat1, lon1, lat2, lon2), 5e-4)
	})
}

func BenchmarkGreatCircleDistanceKM(b *testing.B) {
	var distanceKM float64
	for i := 0; i < b.N; i++ {
		distanceKM = greatCircleDistanceKM(40.7128, -74.006, 51.5074, -0.1278)
	}
	benchmarkResultKM = distanceKM // Make the result observable.
}

var benchmarkResultKM float64

func assertDistanceNear(t *testing.T, got, want, absoluteToleranceKM float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > absoluteToleranceKM {
		t.Fatalf("got %.12f km, want %.12f km (absolute tolerance %.12f km)", got, want, absoluteToleranceKM)
	}
}

func assertFiniteAndBounded(t *testing.T, got float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || got < 0 || got > maxGreatCircleKM+1e-9 {
		t.Fatalf("distance must be finite and in [0, %.12f] km, got %.12f km", maxGreatCircleKM, got)
	}
}

func randomCoordinates(rng *rand.Rand) (lat, lon float64) {
	return rng.Float64()*180 - 90, rng.Float64()*360 - 180
}

func validLatitude(lat float64) bool {
	return !math.IsNaN(lat) && !math.IsInf(lat, 0) && lat >= -90 && lat <= 90
}

func validLongitude(lon float64) bool {
	return !math.IsNaN(lon) && !math.IsInf(lon, 0) && lon >= -180 && lon <= 180
}

// Independent spherical-vector reference: angle = atan2(|u cross v|, u dot v).
// Unlike the production code, this does not use the haversine identity.
func referenceGreatCircleKM(lat1, lon1, lat2, lon2 float64) float64 {
	x1, y1, z1 := sphericalUnitVector(lat1, lon1)
	x2, y2, z2 := sphericalUnitVector(lat2, lon2)
	crossX := y1*z2 - z1*y2
	crossY := z1*x2 - x1*z2
	crossZ := x1*y2 - y1*x2
	crossMagnitude := math.Sqrt(crossX*crossX + crossY*crossY + crossZ*crossZ)
	dot := x1*x2 + y1*y2 + z1*z2
	return testEarthRadiusKM * math.Atan2(crossMagnitude, dot)
}

func sphericalUnitVector(lat, lon float64) (x, y, z float64) {
	phi := lat * math.Pi / 180
	lambda := lon * math.Pi / 180
	return math.Cos(phi) * math.Cos(lambda),
		math.Cos(phi) * math.Sin(lambda),
		math.Sin(phi)
}
