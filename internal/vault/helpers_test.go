package vault

import "github.com/gosidian/gosidian/internal/index"

// The calls the tests make that production makes with more arguments.

// ListBases is ListBasesAndCanvases' bases alone.
func (v *Vault) ListBases(project string) ([]string, error) {
	return v.listFiles(project, IsBaseFile)
}

// RenameNote rewrites the links of every note.
func (v *Vault) RenameNote(idx *index.Index, from, to string) ([]string, error) {
	return v.RenameNoteRewriting(idx, from, to, nil, nil)
}

// MoveNote keeps the note's folder and rewrites the links of every note.
func (v *Vault) MoveNote(idx *index.Index, from, toProject string) ([]string, error) {
	return v.MoveNoteRewriting(idx, from, toProject, "", nil, nil)
}

// RenameProject rewrites no reference.
func (v *Vault) RenameProject(idx *index.Index, from, to string) error {
	_, err := v.RenameProjectRewriting(idx, from, to, nil)
	return err
}

// Len is how many notes the cache holds.
func (c *loadCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lru.Len()
}
