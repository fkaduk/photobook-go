package assignments

import (
	"database/sql"
	"errors"
	"fmt"

	"photobook/internal/photos"
)

var ErrNoRecord = errors.New("assignment record not found")
var ErrOmitted = errors.New("omitted photos cannot be assigned")

type Page struct {
	ID, Number int
	Photos     []photos.Photo
}
type Book struct {
	Pages                 []Page
	UnassignedPhotos      []photos.Photo
	OrdinaryPhotosPerPage int
}

// ReadyForLayout reports whether every included photo is assigned and at least one is on a page.
func (book Book) ReadyForLayout() bool {
	if len(book.UnassignedPhotos) > 0 {
		return false
	}
	for _, page := range book.Pages {
		if len(page.Photos) > 0 {
			return true
		}
	}
	return false
}

type AssignmentStore struct {
	DB         *sql.DB
	PhotoStore *photos.Store
}

// GetPageIDByNumber resolves a user-facing page number within its owning project.
func (s *AssignmentStore) GetPageIDByNumber(projectID, pageNumber int) (int, error) {
	var pageID int
	err := s.DB.QueryRow(`SELECT id FROM book_pages WHERE project_id=? AND number=?`, projectID, pageNumber).Scan(&pageID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoRecord
	}
	return pageID, err
}

// LoadBook reads page membership and included, unassigned photos without loading thumbnail blobs.
func (s *AssignmentStore) LoadBook(projectID int) (Book, error) {
	book := Book{Pages: []Page{}, UnassignedPhotos: []photos.Photo{}}
	err := s.DB.QueryRow(`SELECT assignment_density FROM projects WHERE id=?`, projectID).Scan(&book.OrdinaryPhotosPerPage)
	if errors.Is(err, sql.ErrNoRows) {
		return book, ErrNoRecord
	}
	if err != nil {
		return book, err
	}
	projectPhotos, err := s.PhotoStore.List(projectID)
	if err != nil {
		return book, err
	}
	photosByID := map[int]photos.Photo{}
	for _, photo := range projectPhotos {
		photosByID[photo.ID] = photo
	}
	pageRows, err := s.DB.Query(`SELECT id,number FROM book_pages WHERE project_id=? ORDER BY number`, projectID)
	if err != nil {
		return book, err
	}
	pageIndexByID := map[int]int{}
	for pageRows.Next() {
		var page Page
		if err := pageRows.Scan(&page.ID, &page.Number); err != nil {
			pageRows.Close()
			return book, err
		}
		pageIndexByID[page.ID] = len(book.Pages)
		book.Pages = append(book.Pages, page)
	}
	err = errors.Join(pageRows.Err(), pageRows.Close())
	if err != nil {
		return book, err
	}
	assignmentRows, err := s.DB.Query(`SELECT photo_id,page_id FROM page_photos WHERE project_id=?`, projectID)
	if err != nil {
		return book, err
	}
	assignedPhotoIDs := map[int]bool{}
	for assignmentRows.Next() {
		var photoID, pageID int
		if err := assignmentRows.Scan(&photoID, &pageID); err != nil {
			assignmentRows.Close()
			return book, err
		}
		photo, photoExists := photosByID[photoID]
		pageIndex, pageExists := pageIndexByID[pageID]
		if photoExists && pageExists && !photo.Excluded {
			book.Pages[pageIndex].Photos = append(book.Pages[pageIndex].Photos, photo)
			assignedPhotoIDs[photoID] = true
		}
	}
	err = errors.Join(assignmentRows.Err(), assignmentRows.Close())
	if err != nil {
		return book, err
	}
	for i := range book.Pages {
		sortPhotosChronologically(book.Pages[i].Photos)
	}
	// The input list already has chronological order. Membership order is not an editable layout.
	for _, photo := range projectPhotos {
		if !photo.Excluded && !assignedPhotoIDs[photo.ID] {
			book.UnassignedPhotos = append(book.UnassignedPhotos, photo)
		}
	}
	return book, nil
}

// rollbackTransaction preserves an earlier failure and intentionally ignores completed transactions.
func rollbackTransaction(tx *sql.Tx, operationErr *error) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		*operationErr = errors.Join(*operationErr, err)
	}
}

// AutoAssignIfUnassigned rebuilds an unassigned book when included photos exist, using the saved ordinary-photo limit.
func (s *AssignmentStore) AutoAssignIfUnassigned(projectID int) error {
	return s.rebuildPageAssignments(projectID, true, DefaultOrdinaryPhotosPerPage)
}

// AutoAssign saves the ordinary-photo limit and rebuilds all pages atomically using the current included photos.
func (s *AssignmentStore) AutoAssign(projectID, ordinaryPhotosPerPage int) error {
	return s.rebuildPageAssignments(projectID, false, ordinaryPhotosPerPage)
}

// rebuildPageAssignments checks current membership and replaces pages in one transaction.
func (s *AssignmentStore) rebuildPageAssignments(projectID int, onlyIfUnassigned bool, ordinaryPhotosPerPage int) (resultErr error) {
	if ordinaryPhotosPerPage < MinOrdinaryPhotosPerPage || ordinaryPhotosPerPage > MaxOrdinaryPhotosPerPage {
		return ErrInvalidDensity
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer rollbackTransaction(tx, &resultErr)
	var savedOrdinaryPhotosPerPage int
	err = tx.QueryRow(`SELECT assignment_density FROM projects WHERE id=?`, projectID).Scan(&savedOrdinaryPhotosPerPage)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoRecord
	}
	if err != nil {
		return err
	}
	if onlyIfUnassigned {
		var hasAssignments bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM page_photos WHERE project_id=?)`, projectID).Scan(&hasAssignments); err != nil {
			return err
		}
		if hasAssignments {
			return tx.Commit()
		}
		ordinaryPhotosPerPage = savedOrdinaryPhotosPerPage
	}
	includedPhotoRows, err := tx.Query(`SELECT id,coalesce(captured,''),favorite,latitude,longitude FROM photos WHERE project_id=? AND excluded=0`, projectID)
	if err != nil {
		return err
	}
	includedPhotos := []photos.Photo{}
	for includedPhotoRows.Next() {
		var photo photos.Photo
		if err := includedPhotoRows.Scan(&photo.ID, &photo.Captured, &photo.Favorite, &photo.Latitude, &photo.Longitude); err != nil {
			includedPhotoRows.Close()
			return err
		}
		includedPhotos = append(includedPhotos, photo)
	}
	if err := errors.Join(includedPhotoRows.Err(), includedPhotoRows.Close()); err != nil {
		return err
	}
	if onlyIfUnassigned && len(includedPhotos) == 0 {
		return tx.Commit()
	}
	photoPages, err := GroupPhotosIntoPages(includedPhotos, ordinaryPhotosPerPage)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM book_pages WHERE project_id=?`, projectID); err != nil {
		return err
	}
	for i, page := range photoPages {
		insertResult, err := tx.Exec(`INSERT INTO book_pages(project_id,number) VALUES(?,?)`, projectID, i+1)
		if err != nil {
			return err
		}
		newPageID, err := insertResult.LastInsertId()
		if err != nil {
			return err
		}
		for _, photoID := range page {
			if _, err := tx.Exec(`INSERT INTO page_photos(photo_id,page_id,project_id) VALUES(?,?,?)`, photoID, newPageID, projectID); err != nil {
				return err
			}
		}
	}
	if err := updatePageCount(tx, projectID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE projects SET assignment_density=? WHERE id=?`, ordinaryPhotosPerPage, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// updatePageCount keeps the project picker count owned by actual book pages.
func updatePageCount(tx *sql.Tx, projectID int) error {
	_, err := tx.Exec(`UPDATE projects SET page_count=(SELECT count(*) FROM book_pages WHERE project_id=?),updated=CURRENT_TIMESTAMP WHERE id=?`, projectID, projectID)
	return err
}

// SplitPage inserts a consecutive page and moves the chronological second partition into it.
func (s *AssignmentStore) SplitPage(projectID, pageID int) (resultErr error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer rollbackTransaction(tx, &resultErr)
	var pageNumber, maxPageNumber int
	err = tx.QueryRow(`SELECT number,(SELECT max(number) FROM book_pages WHERE project_id=?) FROM book_pages WHERE project_id=? AND id=?`, projectID, projectID, pageID).Scan(&pageNumber, &maxPageNumber)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoRecord
	}
	if err != nil {
		return err
	}
	photoRows, err := tx.Query(`SELECT p.id,coalesce(p.captured,''),p.latitude,p.longitude FROM page_photos pp JOIN photos p ON p.id=pp.photo_id AND p.project_id=pp.project_id WHERE pp.project_id=? AND pp.page_id=?`, projectID, pageID)
	if err != nil {
		return err
	}
	pagePhotos := []photos.Photo{}
	for photoRows.Next() {
		var photo photos.Photo
		if err := photoRows.Scan(&photo.ID, &photo.Captured, &photo.Latitude, &photo.Longitude); err != nil {
			photoRows.Close()
			return err
		}
		pagePhotos = append(pagePhotos, photo)
	}
	if err := errors.Join(photoRows.Err(), photoRows.Close()); err != nil {
		return err
	}
	photoPartitions := SplitPhotosIntoPages(pagePhotos)

	// Move numbers outside their old range before opening the gap to avoid transient UNIQUE collisions.
	if _, err := tx.Exec(`UPDATE book_pages SET number=number+? WHERE project_id=? AND number>?`, maxPageNumber, projectID, pageNumber); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE book_pages SET number=number-?+1 WHERE project_id=? AND number>?`, maxPageNumber, projectID, maxPageNumber); err != nil {
		return err
	}
	insertResult, err := tx.Exec(`INSERT INTO book_pages(project_id,number) VALUES(?,?)`, projectID, pageNumber+1)
	if err != nil {
		return err
	}
	newPageID, err := insertResult.LastInsertId()
	if err != nil {
		return err
	}
	for _, photoID := range photoPartitions[1] {
		moveResult, err := tx.Exec(`UPDATE page_photos SET page_id=? WHERE project_id=? AND page_id=? AND photo_id=?`, newPageID, projectID, pageID, photoID)
		if err != nil {
			return err
		}
		movedRows, err := moveResult.RowsAffected()
		if err != nil {
			return err
		}
		if movedRows != 1 {
			return fmt.Errorf("move photo %d while splitting page: %w", photoID, ErrNoRecord)
		}
	}
	if err := updatePageCount(tx, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// RemovePage unassigns its photos and compacts subsequent page numbers without reordering them.
func (s *AssignmentStore) RemovePage(projectID, pageID int) (resultErr error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer rollbackTransaction(tx, &resultErr)
	var removedPageNumber, maxPageNumber int
	err = tx.QueryRow(`SELECT number,(SELECT max(number) FROM book_pages WHERE project_id=?) FROM book_pages WHERE project_id=? AND id=?`, projectID, projectID, pageID).Scan(&removedPageNumber, &maxPageNumber)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoRecord
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM book_pages WHERE project_id=? AND id=?`, projectID, pageID); err != nil {
		return err
	}
	// Move numbers outside their old range before compacting to avoid transient UNIQUE collisions.
	if _, err := tx.Exec(`UPDATE book_pages SET number=number+? WHERE project_id=? AND number>?`, maxPageNumber, projectID, removedPageNumber); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE book_pages SET number=number-?-1 WHERE project_id=? AND number>?`, maxPageNumber, projectID, maxPageNumber); err != nil {
		return err
	}
	if err := updatePageCount(tx, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// AssignPhotoToPage places or moves an included photo; manual assignments may exceed the automatic page budget.
func (s *AssignmentStore) AssignPhotoToPage(projectID, pageID, photoID int) (resultErr error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer rollbackTransaction(tx, &resultErr)
	var isExcluded bool
	err = tx.QueryRow(`SELECT excluded FROM photos WHERE project_id=? AND id=?`, projectID, photoID).Scan(&isExcluded)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoRecord
	}
	if err != nil {
		return err
	}
	if isExcluded {
		return ErrOmitted
	}
	var pageExists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM book_pages WHERE project_id=? AND id=?)`, projectID, pageID).Scan(&pageExists); err != nil {
		return err
	}
	if !pageExists {
		return ErrNoRecord
	}
	_, err = tx.Exec(`INSERT INTO page_photos(photo_id,page_id,project_id) VALUES(?,?,?) ON CONFLICT(photo_id) DO UPDATE SET page_id=excluded.page_id`, photoID, pageID, projectID)
	if err != nil {
		return fmt.Errorf("assign photo: %w", err)
	}
	return tx.Commit()
}

// UnassignPhoto returns an included photo to the tray without deleting the photo or empty page.
func (s *AssignmentStore) UnassignPhoto(projectID, photoID int) error {
	deleteResult, err := s.DB.Exec(`DELETE FROM page_photos WHERE project_id=? AND photo_id=?`, projectID, photoID)
	if err != nil {
		return err
	}
	count, err := deleteResult.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNoRecord
	}
	return nil
}
