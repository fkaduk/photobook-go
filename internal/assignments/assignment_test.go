package assignments

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"photobook/internal/db"
	"photobook/internal/photos"
)

func newTestBook(t *testing.T) *AssignmentStore {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "book.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Exec(`INSERT INTO projects(name,book_format_id) VALUES('Book',1),('Other',1)`); err != nil {
		t.Fatal(err)
	}
	return &AssignmentStore{DB: database, PhotoStore: &photos.Store{DB: database, PhotoStorageDirectory: filepath.Join(t.TempDir(), "photos")}}
}

// TestBookReadyForLayout requires assigned content and an empty tray.
func TestBookReadyForLayout(t *testing.T) {
	assignedPhoto := photos.Photo{ID: 1}
	tests := []struct {
		name  string
		book  Book
		ready bool
	}{
		{"empty", Book{}, false},
		{"empty page", Book{Pages: []Page{{ID: 1}}}, false},
		{"assigned", Book{Pages: []Page{{ID: 1, Photos: []photos.Photo{assignedPhoto}}}}, true},
		{"unassigned remains", Book{Pages: []Page{{ID: 1, Photos: []photos.Photo{assignedPhoto}}}, UnassignedPhotos: []photos.Photo{{ID: 2}}}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.book.ReadyForLayout(); got != test.ready {
				t.Fatalf("ReadyForLayout()=%t, want %t", got, test.ready)
			}
		})
	}
}

// importEvents imports the actual generated time/GPS fixtures used by the browser.
func importEvents(t *testing.T, store *AssignmentStore) {
	t.Helper()
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range samples {
		if err := store.PhotoStore.Import(1, sample.Name, bytes.NewReader(sample.Data)); err != nil {
			t.Fatal(err)
		}
	}
}

// membership compares logical page allocation independently of regenerated database IDs.
func membership(book Book) [][]int {
	pagePhotoIDs := make([][]int, len(book.Pages))
	for i, page := range book.Pages {
		pagePhotoIDs[i] = []int{}
		for _, photo := range page.Photos {
			pagePhotoIDs[i] = append(pagePhotoIDs[i], photo.ID)
		}
	}
	return pagePhotoIDs
}

// insertEmptyTestPage creates setup-only empty pages without exposing a user-facing model operation.
func insertEmptyTestPage(t *testing.T, store *AssignmentStore, projectID int) int {
	t.Helper()
	result, err := store.DB.Exec(`INSERT INTO book_pages(project_id,number) SELECT ?,coalesce(max(number),0)+1 FROM book_pages WHERE project_id=?`, projectID, projectID)
	if err != nil {
		t.Fatal(err)
	}
	pageID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE projects SET page_count=(SELECT count(*) FROM book_pages WHERE project_id=?) WHERE id=?`, projectID, projectID); err != nil {
		t.Fatal(err)
	}
	return int(pageID)
}

// TestInitialAssignmentAndRebuild exercises demo events, partial-book preservation and deterministic replacement.
func TestInitialAssignmentAndRebuild(t *testing.T) {
	store := newTestBook(t)
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	empty, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Pages) != 0 {
		t.Fatal("empty project unexpectedly generated pages")
	}
	importEvents(t, store)
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	book, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]int{{1, 2, 3, 4}, {5, 6, 7, 8}, {9, 10, 11, 12}, {13, 14, 15, 16}, {17, 18, 19, 20}}
	if len(book.UnassignedPhotos) != 0 || !reflect.DeepEqual(membership(book), want) {
		t.Fatalf("unexpected event pages: %#v", membership(book))
	}
	if err := store.UnassignPhoto(1, 1); err != nil {
		t.Fatal(err)
	}
	if err := store.SplitPage(1, book.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 6 || len(book.UnassignedPhotos) != 1 {
		t.Fatal("revisit overwrote manual edits")
	}
	if err := store.AutoAssign(1, DefaultOrdinaryPhotosPerPage); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(membership(book), want) {
		t.Fatalf("rebuild is not deterministic: %#v", membership(book))
	}
	var count int
	if err := store.DB.QueryRow(`SELECT page_count FROM projects WHERE id=1`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 5 {
		t.Fatalf("incorrect picker count %d", count)
	}
}

// TestManualOperationsAndOmission verifies moves, isolation, empty pages and reversible inclusion.
func TestManualOperationsAndOmission(t *testing.T) {
	store := newTestBook(t)
	importEvents(t, store)
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	book, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	first, second := book.Pages[0].ID, book.Pages[1].ID
	if err := store.AssignPhotoToPage(2, second, 1); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("cross-project placement: %v", err)
	}
	if err := store.AssignPhotoToPage(1, second, 1); err != nil {
		t.Fatal(err)
	}
	if err := store.PhotoStore.SetFlag(1, 1, "favorite", true); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages[1].Photos) != 5 || !book.Pages[1].Photos[0].Favorite {
		t.Fatal("favorite change altered manual placement or lost the flag")
	}
	if err := store.PhotoStore.SetFlag(1, 1, "excluded", true); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.UnassignedPhotos) != 0 || len(book.Pages[1].Photos) != 4 {
		t.Fatal("omitted photo remained assigned or in tray")
	}
	if err := store.AssignPhotoToPage(1, first, 1); !errors.Is(err, ErrOmitted) {
		t.Fatalf("omitted placement: %v", err)
	}
	if _, err := store.DB.Exec(`INSERT INTO page_photos(photo_id,page_id,project_id) VALUES(1,?,2)`, first); err == nil {
		t.Fatal("schema accepted cross-project assignment")
	}
	if err := store.PhotoStore.SetFlag(1, 1, "excluded", false); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.UnassignedPhotos) != 1 {
		t.Fatal("re-included photo did not return to tray")
	}
	if err := store.RemovePage(1, second); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 4 || len(book.UnassignedPhotos) != 5 {
		t.Fatalf("page deletion lost photos: %#v", book)
	}
	for i, page := range book.Pages {
		if page.Number != i+1 {
			t.Fatalf("page numbering gap: %#v", book.Pages)
		}
	}
	for _, id := range []int{2, 3, 4} {
		if err := store.UnassignPhoto(1, id); err != nil {
			t.Fatal(err)
		}
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 4 || len(book.Pages[0].Photos) != 0 {
		t.Fatal("empty page was removed")
	}
}

// TestSplitPage verifies insertion, ownership, stable page identities and assignment preservation.
func TestSplitPage(t *testing.T) {
	store := newTestBook(t)
	importEvents(t, store)
	if err := store.AutoAssign(1, 2); err != nil {
		t.Fatal(err)
	}
	if err := store.PhotoStore.SetFlag(1, 1, "favorite", true); err != nil {
		t.Fatal(err)
	}
	book, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	originalPageIDs := make([]int, len(book.Pages))
	for i, page := range book.Pages {
		originalPageIDs[i] = page.ID
	}
	middlePageID := book.Pages[4].ID
	if err := store.SplitPage(1, middlePageID); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 11 || book.Pages[4].ID != middlePageID || book.Pages[4].Photos[0].ID != 9 || book.Pages[5].Photos[0].ID != 10 {
		t.Fatalf("middle split was not inserted in place: %#v", membership(book))
	}
	for i, originalPageID := range originalPageIDs {
		newIndex := i
		if i > 4 {
			newIndex++
		}
		if book.Pages[newIndex].ID != originalPageID {
			t.Fatalf("page ID %d moved to a replacement row", originalPageID)
		}
	}
	if err := store.SplitPage(1, book.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SplitPage(1, book.Pages[len(book.Pages)-1].ID); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	seenPhotoIDs := map[int]bool{}
	for i, page := range book.Pages {
		if page.Number != i+1 {
			t.Fatalf("page %d has number %d", i, page.Number)
		}
		for _, photo := range page.Photos {
			if seenPhotoIDs[photo.ID] {
				t.Fatalf("photo %d was duplicated", photo.ID)
			}
			seenPhotoIDs[photo.ID] = true
		}
	}
	if len(book.Pages) != 13 || len(seenPhotoIDs) != 20 || book.OrdinaryPhotosPerPage != 2 || !seenPhotoIDs[1] {
		t.Fatalf("split lost state: %d pages, %d photos, density %d", len(book.Pages), len(seenPhotoIDs), book.OrdinaryPhotosPerPage)
	}
	photo, err := store.PhotoStore.Get(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !photo.Favorite || photo.Excluded {
		t.Fatal("split changed photo flags")
	}
	var pageCount int
	if err := store.DB.QueryRow(`SELECT page_count FROM projects WHERE id=1`).Scan(&pageCount); err != nil {
		t.Fatal(err)
	}
	if pageCount != len(book.Pages) {
		t.Fatalf("picker count %d, want %d", pageCount, len(book.Pages))
	}
	if err := store.SplitPage(2, book.Pages[0].ID); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("cross-project split: %v", err)
	}
	if err := store.SplitPage(1, 999999); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("missing-page split: %v", err)
	}
}

// TestSplitPageSupportsEmptyAndSinglePhotoPages verifies edge cases and repeat splitting.
func TestSplitPageSupportsEmptyAndSinglePhotoPages(t *testing.T) {
	store := newTestBook(t)
	importEvents(t, store)
	if err := store.AutoAssign(1, 1); err != nil {
		t.Fatal(err)
	}
	book, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SplitPage(1, book.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages[0].Photos) != 1 || len(book.Pages[1].Photos) != 0 {
		t.Fatalf("single-photo split: %#v", membership(book)[:2])
	}
	if err := store.SplitPage(1, book.Pages[1].ID); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages[1].Photos) != 0 || len(book.Pages[2].Photos) != 0 {
		t.Fatalf("empty split gained photos: %#v", membership(book)[:3])
	}
	if err := store.SplitPage(1, book.Pages[1].ID); err != nil {
		t.Fatal(err)
	}
}

// TestSplitPageRollback verifies every write stage is part of the transaction.
func TestSplitPageRollback(t *testing.T) {
	for _, test := range []struct {
		name    string
		trigger string
	}{
		{"renumbering", `CREATE TRIGGER fail_split BEFORE UPDATE OF number ON book_pages BEGIN SELECT RAISE(ABORT,'test renumber failure'); END`},
		{"insertion", `CREATE TRIGGER fail_split BEFORE INSERT ON book_pages BEGIN SELECT RAISE(ABORT,'test insert failure'); END`},
		{"movement", `CREATE TRIGGER fail_split BEFORE UPDATE OF page_id ON page_photos BEGIN SELECT RAISE(ABORT,'test movement failure'); END`},
		{"count update", `CREATE TRIGGER fail_split BEFORE UPDATE OF page_count ON projects BEGIN SELECT RAISE(ABORT,'test count failure'); END`},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := newTestBook(t)
			importEvents(t, store)
			if err := store.AutoAssignIfUnassigned(1); err != nil {
				t.Fatal(err)
			}
			before, err := store.LoadBook(1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.DB.Exec(test.trigger); err != nil {
				t.Fatal(err)
			}
			if err := store.SplitPage(1, before.Pages[0].ID); err == nil {
				t.Fatal("expected split failure")
			}
			after, err := store.LoadBook(1)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("failed split changed the book")
			}
			var pageCount int
			if err := store.DB.QueryRow(`SELECT page_count FROM projects WHERE id=1`).Scan(&pageCount); err != nil {
				t.Fatal(err)
			}
			if pageCount != len(before.Pages) {
				t.Fatalf("failed split changed page count to %d", pageCount)
			}
		})
	}
}

// TestRebuildRollback verifies a failing rebuild preserves the entire previous book.
func TestRebuildRollback(t *testing.T) {
	store := newTestBook(t)
	importEvents(t, store)
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	before, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`CREATE TRIGGER fail_page BEFORE INSERT ON book_pages BEGIN SELECT RAISE(ABORT,'test page failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssign(1, 2); err == nil {
		t.Fatal("expected rebuild failure")
	}
	after, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed rebuild changed saved book")
	}
	if _, err := store.DB.Exec(`DROP TRIGGER fail_page; CREATE TRIGGER fail_density BEFORE UPDATE OF assignment_density ON projects BEGIN SELECT RAISE(ABORT,'test density failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssign(1, 2); err == nil {
		t.Fatal("expected density saving failure")
	}
	after, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("density failure did not roll back page replacement")
	}
}

// TestDensityPersistenceAndManualOverride verifies saved settings, isolation and freedom to share a favorite's page.
func TestDensityPersistenceAndManualOverride(t *testing.T) {
	store := newTestBook(t)
	importEvents(t, store)
	if err := store.AutoAssign(1, 2); err != nil {
		t.Fatal(err)
	}
	book, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if book.OrdinaryPhotosPerPage != 2 || len(book.Pages) != 10 {
		t.Fatalf("unexpected density result: %d, %d pages", book.OrdinaryPhotosPerPage, len(book.Pages))
	}
	if err := store.PhotoStore.SetFlag(1, 1, "favorite", true); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssign(1, 2); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 11 || len(book.Pages[0].Photos) != 1 || book.Pages[0].Photos[0].ID != 1 {
		t.Fatal("favorite was not alone")
	}
	if err := store.AssignPhotoToPage(1, book.Pages[0].ID, 2); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if book.OrdinaryPhotosPerPage != 2 || len(book.Pages[0].Photos) != 2 {
		t.Fatal("manual override was lost")
	}
	before := book
	if err := store.AutoAssign(1, 9); !errors.Is(err, ErrInvalidDensity) {
		t.Fatalf("invalid density: %v", err)
	}
	after, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("invalid density changed settings or pages")
	}
	if err := store.AutoAssign(2, 8); err != nil {
		t.Fatal(err)
	}
	other, err := store.LoadBook(2)
	if err != nil {
		t.Fatal(err)
	}
	if other.OrdinaryPhotosPerPage != 8 || len(other.Pages) != 0 {
		t.Fatal("empty project settings not saved correctly")
	}
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PhotoStore.Import(2, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssignIfUnassigned(2); err != nil {
		t.Fatal(err)
	}
	other, err = store.LoadBook(2)
	if err != nil {
		t.Fatal(err)
	}
	if other.OrdinaryPhotosPerPage != 8 || len(other.Pages) != 1 {
		t.Fatal("initialization ignored saved density")
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if book.OrdinaryPhotosPerPage != 2 {
		t.Fatal("density leaked between projects")
	}
}

// TestOmissionRollback verifies failed unassignment cannot leave an assigned photo marked omitted.
func TestOmissionRollback(t *testing.T) {
	store := newTestBook(t)
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PhotoStore.Import(1, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	before, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	// A dependent row blocks assignment deletion through an ordinary foreign key.
	if _, err := store.DB.Exec(`CREATE TABLE deletion_guard(photo_id INTEGER PRIMARY KEY REFERENCES page_photos(photo_id) ON DELETE RESTRICT); INSERT INTO deletion_guard(photo_id) VALUES(1)`); err != nil {
		t.Fatal(err)
	}
	if err := store.PhotoStore.SetFlag(1, 1, "excluded", true); err == nil {
		t.Fatal("expected unassignment failure")
	}
	photo, err := store.PhotoStore.Get(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if photo.Excluded {
		t.Fatal("omission flag committed despite failed unassignment")
	}
	after, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed omission changed the book")
	}
	if _, err := store.DB.Exec(`DROP TABLE deletion_guard`); err != nil {
		t.Fatal(err)
	}
	if err := store.PhotoStore.SetFlag(1, 1, "excluded", true); err != nil {
		t.Fatal(err)
	}
	after, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Pages) != 1 || len(after.Pages[0].Photos) != 0 || len(after.UnassignedPhotos) != 0 {
		t.Fatal("omission lost the empty page or kept the photo assigned")
	}
}

// TestUnassignedBookRebuildsOnEntry verifies both removed pages and empty retained pages permit regeneration.
func TestUnassignedBookRebuildsOnEntry(t *testing.T) {
	store := newTestBook(t)
	insertEmptyTestPage(t, store, 1)
	book, err := store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RemovePage(1, book.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	samples, err := photos.GenerateDemoPhotos()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PhotoStore.Import(1, samples[0].Name, bytes.NewReader(samples[0].Data)); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 1 || len(book.UnassignedPhotos) != 0 || book.OrdinaryPhotosPerPage != 4 {
		t.Fatalf("revisit did not rebuild an unassigned book: %#v", book)
	}
	if err := store.AutoAssign(1, 2); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UnassignPhoto(1, book.Pages[0].Photos[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SplitPage(1, book.Pages[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AutoAssignIfUnassigned(1); err != nil {
		t.Fatal(err)
	}
	book, err = store.LoadBook(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Pages) != 1 || len(book.UnassignedPhotos) != 0 || book.OrdinaryPhotosPerPage != 2 {
		t.Fatal("retained empty pages blocked regeneration or saved density was lost")
	}
}
