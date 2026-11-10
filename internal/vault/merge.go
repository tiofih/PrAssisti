package vault

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/tiofih/PrAssisti/internal/markdown"
)

// Fields é a visão comparável de uma nota para merge 3-way.
type Fields struct {
	Title       string
	Year        int
	Poster      string
	Synopsis    string
	SourceLabel string
	SourceURL   string
	Assisted    bool
	Kind        string
	Tags        []string
}

func fieldsFromNote(n markdown.Note) Fields {
	f := Fields{
		Title:       n.Title,
		Year:        n.Year(),
		Poster:      n.Poster,
		Synopsis:    n.Synopsis,
		SourceLabel: n.SourceLabel,
		SourceURL:   n.SourceURL,
		Assisted:    n.Assisted(),
		Kind:        stringField(n.Frontmatter, "tipo"),
		Tags:        stringSliceField(n.Frontmatter, "tags"),
	}
	if m := yearSuffixRe.FindStringSubmatch(f.Title); m != nil {
		f.Title = m[1]
		if f.Year == 0 {
			f.Year, _ = strconv.Atoi(m[2])
		}
	}
	if f.Kind == "" {
		f.Kind = "filmes"
	}
	return f
}

func (f Fields) note() markdown.Note {
	fm := map[string]any{
		"tags":      toAnySlice(f.Tags),
		"tipo":      f.Kind,
		"poster":    f.Poster,
		"assistido": f.Assisted,
	}
	if f.Year > 0 {
		fm["ano"] = strconv.Itoa(f.Year)
	}
	title := f.Title
	if f.Year > 0 {
		title = fmt.Sprintf("%s (%d)", f.Title, f.Year)
	}
	return markdown.Note{
		Frontmatter: fm,
		Title:       title,
		Poster:      f.Poster,
		Synopsis:    f.Synopsis,
		SourceLabel: f.SourceLabel,
		SourceURL:   f.SourceURL,
	}
}

func toAnySlice(in []string) []any {
	out := make([]any, 0, len(in))
	for _, s := range in {
		out = append(out, s)
	}
	return out
}

func mergeStr(name, base, file, db string, conflicts *[]string) string {
	switch {
	case file == db:
		return file
	case file == base:
		return db
	case db == base:
		return file
	default:
		*conflicts = append(*conflicts, name)
		return db
	}
}

func mergeInt(name string, base, file, db int, conflicts *[]string) int {
	switch {
	case file == db:
		return file
	case file == base:
		return db
	case db == base:
		return file
	default:
		*conflicts = append(*conflicts, name)
		return db
	}
}

func mergeBool(name string, base, file, db bool, conflicts *[]string) bool {
	switch {
	case file == db:
		return file
	case file == base:
		return db
	case db == base:
		return file
	default:
		*conflicts = append(*conflicts, name)
		return db
	}
}

func sameTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	ac := append([]string(nil), a...)
	bc := append([]string(nil), b...)
	sort.Strings(ac)
	sort.Strings(bc)
	for i := range ac {
		if ac[i] != bc[i] {
			return false
		}
	}
	return true
}

func mergeTags(name string, base, file, db []string, conflicts *[]string) []string {
	switch {
	case sameTags(file, db):
		return file
	case sameTags(file, base):
		return db
	case sameTags(db, base):
		return file
	default:
		*conflicts = append(*conflicts, name)
		return db
	}
}

// MergeFields faz o merge campo a campo. Conflitos listam os campos em que os
// dois lados mudaram para valores diferentes.
func MergeFields(base, file, db Fields) (Fields, []string) {
	var conflicts []string
	merged := Fields{
		Title:       mergeStr("título", base.Title, file.Title, db.Title, &conflicts),
		Year:        mergeInt("ano", base.Year, file.Year, db.Year, &conflicts),
		Poster:      mergeStr("pôster", base.Poster, file.Poster, db.Poster, &conflicts),
		Synopsis:    mergeStr("sinopse", base.Synopsis, file.Synopsis, db.Synopsis, &conflicts),
		SourceLabel: mergeStr("fonte", base.SourceLabel, file.SourceLabel, db.SourceLabel, &conflicts),
		SourceURL:   mergeStr("fonte_url", base.SourceURL, file.SourceURL, db.SourceURL, &conflicts),
		Assisted:    mergeBool("assistido", base.Assisted, file.Assisted, db.Assisted, &conflicts),
		Kind:        mergeStr("tipo", base.Kind, file.Kind, db.Kind, &conflicts),
		Tags:        mergeTags("tags", base.Tags, file.Tags, db.Tags, &conflicts),
	}
	return merged, conflicts
}

// MergeNotes faz o merge 3-way das notas. Devolve o Markdown e os campos em
// conflito; o chamador só deve gravar se a lista de conflitos estiver vazia.
func MergeNotes(baseData, fileData, dbData []byte) ([]byte, []string, error) {
	bn, err := markdown.Parse(baseData)
	if err != nil {
		return nil, nil, fmt.Errorf("base: %w", err)
	}
	fn, err := markdown.Parse(fileData)
	if err != nil {
		return nil, nil, fmt.Errorf("arquivo: %w", err)
	}
	dn, err := markdown.Parse(dbData)
	if err != nil {
		return nil, nil, fmt.Errorf("banco: %w", err)
	}
	merged, conflicts := MergeFields(fieldsFromNote(bn), fieldsFromNote(fn), fieldsFromNote(dn))
	data, err := merged.note().Render()
	if err != nil {
		return nil, conflicts, err
	}
	return data, conflicts, nil
}
