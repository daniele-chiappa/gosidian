package dbschema

import (
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/vault"
)

// maxDatabases caps the database notes read for one project: a project
// keeps a handful, and every write to a row reads them.
const maxDatabases = 50

// ForProject returns the parsed database notes of a project, sorted by path.
// A database note whose schema does not parse is returned in bad with the
// reason, so lint can report it instead of skipping its rows silently.
//
// Every read and write of a row asks it (IMP-248): which notes are the
// databases comes from the index, again only after the index changed, and
// each one is read from its file every time, its YAML parsed once per text.
func ForProject(idx *index.Index, v *vault.Vault, project string) (schemas []*Schema, bad map[string]error, err error) {
	paths, err := databasePaths(idx, project)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range paths {
		note, err := v.Load(p)
		if err != nil {
			continue // stale index entry: the next scan drops it
		}
		s, err := parseCached(p, parser.FrontmatterRawForPath(p, note.Content))
		switch {
		case errors.Is(err, ErrNotDatabase):
			continue
		case err != nil:
			if bad == nil {
				bad = map[string]error{}
			}
			bad[p] = err
		default:
			schemas = append(schemas, s)
		}
	}
	sort.Slice(schemas, func(i, j int) bool { return schemas[i].Path < schemas[j].Path })
	return schemas, bad, nil
}

// Covering returns the schema of the database whose folder of rows holds
// rel (Covers), or nil when no database of its project has rel's folder.
// With rows: whether rel is a row is IsRow's to say.
func Covering(idx *index.Index, v *vault.Vault, rel string) (*Schema, error) {
	project, _, ok := strings.Cut(rel, "/")
	if !ok {
		return nil, nil
	}
	schemas, _, err := ForProject(idx, v, project)
	if err != nil {
		return nil, err
	}
	for _, s := range schemas {
		if s.Covers(rel) {
			return s, nil
		}
	}
	return nil, nil
}

// databasePaths is the paths of the notes type: database of project, by
// path, at most maxDatabases: the index's answer, kept until it changes.
func databasePaths(idx *index.Index, project string) ([]string, error) {
	v, err := idx.Remember("dbschema.databases\x00"+project, func() (any, error) {
		hits, _, err := idx.Query(index.QueryOptions{
			Projects: []string{project},
			Where:    []index.FieldCond{{Field: "type", Op: index.OpEq, Values: []string{"database"}}},
			Sort:     "path",
			Limit:    maxDatabases,
		})
		if err != nil {
			return nil, err
		}
		paths := make([]string, len(hits))
		for k, h := range hits {
			paths[k] = h.Path
		}
		return paths, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]string), nil
}

// The schemas parseCached keeps: past maxParsed of them, or maxParsedBytes
// of keys, they are dropped together; a frontmatter longer than
// maxParsedKey is parsed every time.
const (
	maxParsed      = 512
	maxParsedBytes = 4 << 20
	maxParsedKey   = 64 << 10
)

type parsedSchema struct {
	schema *Schema
	err    error
}

var parsed = struct {
	sync.Mutex
	m     map[string]parsedSchema
	bytes int
}{}

// parseCached is Parse, kept by the database note's path and frontmatter as
// written: the result depends on nothing else, and no caller changes a
// Schema after Parse.
func parseCached(path, frontmatter string) (*Schema, error) {
	key := path + "\x00" + frontmatter
	if len(key) > maxParsedKey {
		return Parse(path, frontmatter)
	}
	parsed.Lock()
	r, ok := parsed.m[key]
	parsed.Unlock()
	if ok {
		return r.schema, r.err
	}
	s, err := Parse(path, frontmatter)
	parsed.Lock()
	if parsed.m == nil || len(parsed.m) >= maxParsed || parsed.bytes+len(key) > maxParsedBytes {
		parsed.m, parsed.bytes = map[string]parsedSchema{}, 0
	}
	if _, ok := parsed.m[key]; !ok {
		parsed.bytes += len(key)
	}
	parsed.m[key] = parsedSchema{schema: s, err: err}
	parsed.Unlock()
	return s, err
}
