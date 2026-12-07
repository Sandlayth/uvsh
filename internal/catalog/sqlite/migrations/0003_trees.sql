-- Version 3. Edited in place until the first tagged release, like 0001.

-- Virtual trees: folders the user makes, holding files and folders of the
-- roots. Unlike entries, they can't be rebuilt by scanning again.
CREATE TABLE trees (
	id         INTEGER PRIMARY KEY,
	name       TEXT    NOT NULL UNIQUE,
	created_ns INTEGER NOT NULL
) STRICT;

-- A tree's nodes. A node without entry_id is a folder; with one, it shows
-- that file. Adding a disk folder makes a folder and adds what it holds.
-- Deleting a node deletes what it holds.
CREATE TABLE nodes (
	id        INTEGER PRIMARY KEY,
	tree_id   INTEGER NOT NULL REFERENCES trees(id) ON DELETE CASCADE,
	parent_id INTEGER REFERENCES nodes(id) ON DELETE CASCADE, -- NULL for a tree's top folder
	name      TEXT    NOT NULL,                               -- '' for a tree's top folder
	entry_id  INTEGER REFERENCES entries(id),
	added_ns  INTEGER NOT NULL,
	CHECK (parent_id IS NOT NULL OR (name = '' AND entry_id IS NULL))
) STRICT;

-- As for entries, a tree has one top folder.
CREATE UNIQUE INDEX nodes_one_top ON nodes (tree_id) WHERE parent_id IS NULL;

-- A folder's contents in name order. Files from different places can share
-- a name, with each other and with a folder, so the id breaks ties.
CREATE INDEX nodes_children ON nodes (parent_id, name, id);

-- A folder's name is unique among the folders next to it, and a file is in
-- a folder at most once.
CREATE UNIQUE INDEX nodes_folder_names ON nodes (parent_id, name) WHERE entry_id IS NULL;
CREATE UNIQUE INDEX nodes_files ON nodes (parent_id, entry_id) WHERE entry_id IS NOT NULL;
