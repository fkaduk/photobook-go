PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS book_formats (
    id        INTEGER  PRIMARY KEY AUTOINCREMENT,
    slug      TEXT     NOT NULL UNIQUE,
    name      TEXT     NOT NULL,
    width_mm  REAL     NOT NULL CHECK (width_mm > 0),
    height_mm REAL     NOT NULL CHECK (height_mm > 0),
    created   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS projects (
    id                 INTEGER  PRIMARY KEY AUTOINCREMENT,
    name               TEXT     NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    book_format_id     INTEGER  NOT NULL REFERENCES book_formats(id),
    style              TEXT     NOT NULL DEFAULT 'default' CHECK (
        style = 'default'
    ),
    page_count         INTEGER  NOT NULL DEFAULT 0         CHECK (page_count >= 0),
    assignment_density INTEGER  NOT NULL DEFAULT 4         CHECK (
        assignment_density BETWEEN 1 AND 8
    ),
    created            DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated            DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Keep the old format available for existing projects, but not in new setup pickers.
INSERT OR IGNORE INTO book_formats (id, slug, name, width_mm, height_mm)
VALUES (1, 'square-21', 'Square · 21 × 21 cm', 210, 210);

INSERT INTO book_formats (slug, name, width_mm, height_mm)
SELECT
    'cewe-fotobuch-xl-premium-matt' AS slug,
    'CEWE Fotobuch XL 30x30cm · Hardcover · Premium-Matt' AS name,
    290 AS width_mm,
    290 AS height_mm
WHERE NOT EXISTS (
    SELECT 1 FROM book_formats WHERE slug = 'cewe-fotobuch-xl-premium-matt'
);

CREATE TABLE IF NOT EXISTS book_format_parameters (
    book_format_id   INTEGER PRIMARY KEY REFERENCES book_formats(id) ON DELETE CASCADE,
    parameters       BLOB    NOT NULL,
    preset_provider  TEXT,
    preset_selection BLOB,
    CHECK ((preset_provider IS NULL) = (preset_selection IS NULL))
);

CREATE TABLE IF NOT EXISTS photos (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    filename    TEXT    NOT NULL,
    storage_key TEXT    NOT NULL UNIQUE,
    hash        TEXT    NOT NULL,
    format      TEXT    NOT NULL,
    size        INTEGER NOT NULL,
    width       INTEGER NOT NULL,
    height      INTEGER NOT NULL,
    orientation INTEGER NOT NULL DEFAULT 1,
    captured    TEXT,
    latitude    REAL    CHECK (latitude BETWEEN -90 AND 90),
    longitude   REAL    CHECK (longitude BETWEEN -180 AND 180),
    favorite    INTEGER NOT NULL DEFAULT 0,
    excluded    INTEGER NOT NULL DEFAULT 0,
    CHECK ((latitude IS NULL) = (longitude IS NULL)),
    UNIQUE (project_id, hash)
);

CREATE TABLE IF NOT EXISTS photo_thumbnails (
    photo_id INTEGER PRIMARY KEY REFERENCES photos(id) ON DELETE CASCADE,
    content  BLOB    NOT NULL
);

CREATE TABLE IF NOT EXISTS photo_edits (
    photo_id  INTEGER PRIMARY KEY REFERENCES photos(id) ON DELETE CASCADE,
    recipe    BLOB    NOT NULL,
    width     INTEGER NOT NULL    CHECK (width > 0),
    height    INTEGER NOT NULL    CHECK (height > 0),
    thumbnail BLOB    NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS photo_project_identity ON photos (id, project_id);

CREATE TABLE IF NOT EXISTS book_covers (
    project_id        INTEGER  PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    photo_id          INTEGER  REFERENCES photos(id) ON DELETE SET NULL,
    title             TEXT     NOT NULL,
    style             TEXT     NOT NULL    DEFAULT 'default' CHECK (
        style IN ('default', 'photo-reveal')
    ),
    title_font        TEXT     NOT NULL    DEFAULT 'go-bold' CHECK (
        title_font IN ('go-bold', 'go-medium', 'go-regular', 'go-mono')
    ),
    spine_width_mm    REAL     CHECK (
        spine_width_mm IS NULL
        OR spine_width_mm > 0
        AND spine_width_mm <= 100
    ),
    title_y_ratio     REAL     NOT NULL    DEFAULT 0.68      CHECK (
        title_y_ratio BETWEEN 0 AND 1
    ),
    fade_start_ratio  REAL     NOT NULL    DEFAULT 0.42      CHECK (
        fade_start_ratio BETWEEN -1 AND 1
    ),
    fade_length_ratio REAL     NOT NULL    DEFAULT 0.40      CHECK (
        fade_length_ratio > 0
        AND fade_length_ratio <= 1
    ),
    title_size_pt     REAL     NOT NULL    DEFAULT 64        CHECK (
        title_size_pt BETWEEN 24 AND 240
    ),
    updated           DATETIME NOT NULL    DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS book_pages (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    number     INTEGER NOT NULL CHECK (number > 0),
    UNIQUE (project_id, number),
    UNIQUE (id, project_id)
);

CREATE TABLE IF NOT EXISTS page_photos (
    photo_id   INTEGER PRIMARY KEY,
    page_id    INTEGER NOT NULL,
    project_id INTEGER NOT NULL,
    FOREIGN KEY (photo_id, project_id) REFERENCES photos(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (page_id, project_id) REFERENCES book_pages(id, project_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS page_layouts (
    page_id     INTEGER PRIMARY KEY,
    project_id  INTEGER NOT NULL,
    fingerprint TEXT    NOT NULL,
    geometry    BLOB    NOT NULL,
    FOREIGN KEY (page_id, project_id) REFERENCES book_pages(id, project_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS layout_previews (
    digest  TEXT PRIMARY KEY,
    content BLOB NOT NULL
);
