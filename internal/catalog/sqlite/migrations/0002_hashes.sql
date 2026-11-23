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
