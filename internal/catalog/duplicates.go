package catalog

// DuplicateSpec says what makes two files duplicates. The file searched for
// sets the level: with a full hash, files with the same full digest; with a
// partial one, files of the same size with the same partial digest. Empty
// files have none: they hold no content.
type DuplicateSpec struct {
	Algo     string
	SameName bool // the base names must be equal too
}

type Duplicate struct {
	ID       int64
	Path     string // absolute
	Same     bool   // by full digest; otherwise only the size and first bytes match
	Internal bool   // in the same root as the file searched for
}
