-- Version 3. Edited in place until the first tagged release, like 0001.

-- Virtual trees: folders the user makes, holding files and folders of the
-- roots. Unlike entries, they can't be rebuilt by scanning again.
CREATE TABLE trees (
	id         INTEGER PRIMARY KEY,
	name       TEXT    NOT NULL UNIQUE,
	created_ns INTEGER NOT NULL
) STRICT;

-- A tree's nodes, laid out like entries. A node without entry_id is a folder
-- made in the tree; with one, it shows that entry: a file, or a disk folder
-- whose contents are listed live from entries. Deleting a node deletes what
-- it holds.
CREATE TABLE nodes (
	id        INTEGER PRIMARY KEY,
	tree_id   INTEGER NOT NULL REFERENCES trees(id) ON DELETE CASCADE,
	parent_id INTEGER REFERENCES nodes(id) ON DELETE CASCADE, -- NULL for a tree's top folder
	name      TEXT    NOT NULL,                               -- '' for a tree's top folder
	entry_id  INTEGER REFERENCES entries(id),
	added_ns  INTEGER NOT NULL,
	UNIQUE (parent_id, name),
	CHECK (parent_id IS NOT NULL OR (name = '' AND entry_id IS NULL))
) STRICT;

-- As for entries: UNIQUE alone would allow several top folders per tree.
CREATE UNIQUE INDEX nodes_one_top ON nodes (tree_id) WHERE parent_id IS NULL;
