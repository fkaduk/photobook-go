package layouts

import (
	"database/sql"
	"errors"
)

// CachedPreview returns rendered preview content for a digest.
func (s *Store) CachedPreview(digest string) ([]byte, bool, error) {
	var content []byte
	err := s.DB.QueryRow(`SELECT content FROM layout_previews WHERE digest=?`, digest).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return content, err == nil, err
}

// CachePreview saves rendered preview content without replacing an existing entry.
func (s *Store) CachePreview(digest string, content []byte) error {
	_, err := s.DB.Exec(`INSERT OR IGNORE INTO layout_previews(digest,content) VALUES(?,?)`, digest, content)
	return err
}
