package covers_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"photobook/internal/covers"
	"photobook/internal/db"
)

// TestCoverPhotoSelection owns one photo at a time and returns the old photo to the tray.
func TestCoverPhotoSelection(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "cover.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Exec(`INSERT INTO projects(id,name,book_format_id) VALUES(1,'Book',1),(2,'Other',1)`); err != nil {
		t.Fatal(err)
	}
	for id, projectID := range []int{1, 1, 2} {
		if _, err := database.Exec(`INSERT INTO photos(id,project_id,filename,storage_key,hash,format,size,width,height) VALUES(?,?,?,?,?,'png',1,10,10)`, id+1, projectID, "photo", "key"+string(rune('a'+id)), "hash"+string(rune('a'+id))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Exec(`INSERT INTO book_pages(id,project_id,number) VALUES(1,1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO page_photos(photo_id,page_id,project_id) VALUES(1,1,1)`); err != nil {
		t.Fatal(err)
	}

	store := &covers.Store{DB: database}
	if err := store.SelectPhoto(1, 3, "Book"); err == nil {
		t.Fatal("selected another project's photo")
	}
	if err := store.SelectPhoto(1, 1, "Book"); err != nil {
		t.Fatal(err)
	}
	assertPhotoState(t, database, 1, true, false)
	if err := store.SelectPhoto(1, 2, "Book"); err != nil {
		t.Fatal(err)
	}
	assertPhotoState(t, database, 1, false, false)
	assertPhotoState(t, database, 2, true, false)
	if err := store.ClearPhoto(1); err != nil {
		t.Fatal(err)
	}
	assertPhotoState(t, database, 2, false, false)
}

func assertPhotoState(t *testing.T, database *sql.DB, photoID int, excluded, assigned bool) {
	t.Helper()
	var gotExcluded, gotAssigned bool
	if err := database.QueryRow(`SELECT excluded, EXISTS(SELECT 1 FROM page_photos WHERE photo_id=?) FROM photos WHERE id=?`, photoID, photoID).Scan(&gotExcluded, &gotAssigned); err != nil {
		t.Fatal(err)
	}
	if gotExcluded != excluded || gotAssigned != assigned {
		t.Fatalf("photo %d state=(excluded %t, assigned %t), want (%t, %t)", photoID, gotExcluded, gotAssigned, excluded, assigned)
	}
}

// TestRevealLayoutPersistence keeps default geometry and saves custom composition.
func TestRevealLayoutPersistence(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "reveal.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Exec(`INSERT INTO projects(id,name,book_format_id) VALUES(1,'Book',1)`); err != nil {
		t.Fatal(err)
	}
	store := &covers.Store{DB: database}
	cover, err := store.Get(1, "Book")
	if err != nil {
		t.Fatal(err)
	}
	if cover.Reveal != covers.DefaultRevealLayout() || cover.TitleFont != covers.FontGoBold {
		t.Fatalf("default cover = %#v, font %q", cover.Reveal, cover.TitleFont)
	}

	reveal := covers.RevealLayout{TitleYRatio: 0.55, FadeStartRatio: 0.30, FadeLengthRatio: 0.25, TitleSizePT: 72}
	if err := store.Save(1, "Book", covers.StylePhotoReveal, covers.FontGoMono, sql.NullFloat64{Float64: 12, Valid: true}, reveal); err != nil {
		t.Fatal(err)
	}
	cover, err = store.Get(1, "Book")
	if err != nil {
		t.Fatal(err)
	}
	if cover.Reveal != reveal || cover.TitleFont != covers.FontGoMono {
		t.Fatalf("saved reveal layout = %#v, font = %q", cover.Reveal, cover.TitleFont)
	}
}

// TestPhotoEligible applies the relative tolerance at both cover-ratio boundaries.
func TestPhotoEligible(t *testing.T) {
	for _, test := range []struct {
		width, height int
		eligible      bool
	}{
		{85, 100, true},
		{115, 100, true},
		{84, 100, false},
		{116, 100, false},
		{0, 100, false},
	} {
		if got := covers.PhotoEligible(210, 210, test.width, test.height); got != test.eligible {
			t.Fatalf("PhotoEligible(%d,%d)=%t, want %t", test.width, test.height, got, test.eligible)
		}
	}
}
