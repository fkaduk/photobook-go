package layouts

import (
	"bytes"
	"path/filepath"
	"testing"

	"photobook/internal/db"
)

// TestPreviewCache preserves cache misses, round trips, and first-writer wins behavior.
func TestPreviewCache(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store := Store{DB: database}

	if content, found, err := store.CachedPreview("missing"); err != nil || found || content != nil {
		t.Fatalf("cache miss: %q %t %v", content, found, err)
	}
	first := []byte("first")
	if err := store.CachePreview("digest", first); err != nil {
		t.Fatal(err)
	}
	if err := store.CachePreview("digest", []byte("replacement")); err != nil {
		t.Fatal(err)
	}
	content, found, err := store.CachedPreview("digest")
	if err != nil || !found || !bytes.Equal(content, first) {
		t.Fatalf("cache hit: %q %t %v", content, found, err)
	}
}
