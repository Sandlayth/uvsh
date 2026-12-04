-- Version 2. Edited in place until the first tagged release, like 0001.

-- One row: settings chosen once per catalog.
CREATE TABLE settings (
	id           INTEGER PRIMARY KEY CHECK (id = 1),
	partial_size INTEGER NOT NULL CHECK (partial_size > 0) -- bytes behind hashes.partial_digest
) STRICT;
INSERT INTO settings (id, partial_size) VALUES (1, 65536);

-- A file's hash per algorithm. It is valid while size and mtime_ns, as seen
-- when the file was read, equal its entry's: a rescan that sees the file
-- change makes it stale, and the next hash run replaces it. Entries marked
-- missing keep theirs. A hash run computes one digest or the other.
CREATE TABLE hashes (
	entry_id       INTEGER NOT NULL REFERENCES entries(id),
	algo           TEXT    NOT NULL,
	partial_digest BLOB,    -- of the first partial_size bytes
	full_digest    BLOB,    -- of the whole file
	size           INTEGER NOT NULL,
	mtime_ns       INTEGER NOT NULL,
	PRIMARY KEY (entry_id, algo),
	CHECK ((partial_digest IS NULL) != (full_digest IS NULL))
) STRICT, WITHOUT ROWID;

-- Files with the same content, one seek away. Each index also orders by
-- entry_id, the primary key, so a page of matches needs no sort.
CREATE INDEX hashes_full ON hashes (algo, full_digest) WHERE full_digest IS NOT NULL;
CREATE INDEX hashes_partial ON hashes (algo, size, partial_digest) WHERE partial_digest IS NOT NULL;

-- One row per hash run of a root. The counts are NULL until it finishes;
-- complete is 1 only when it went through every file it had to.
CREATE TABLE hash_runs (
	id          INTEGER PRIMARY KEY,
	root_id     INTEGER NOT NULL REFERENCES roots(id),
	dir         TEXT    NOT NULL, -- what was hashed, relative to the root: '.' for all of it
	algo        TEXT    NOT NULL,
	full        INTEGER NOT NULL CHECK (full IN (0, 1)),
	workers     INTEGER NOT NULL,
	started_ns  INTEGER NOT NULL,
	finished_ns INTEGER,          -- NULL while running, or if the process died
	complete    INTEGER NOT NULL DEFAULT 0 CHECK (complete IN (0, 1)),
	hashed      INTEGER,
	changed     INTEGER,
	failed      INTEGER,
	bytes       INTEGER
) STRICT;
