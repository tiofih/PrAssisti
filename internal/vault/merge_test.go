package vault

import "testing"

func TestMergeFieldsDisjoint(t *testing.T) {
	base := Fields{Title: "Filme", Year: 2000, Synopsis: "base", Poster: "p.jpg", Kind: "filmes", Tags: []string{"filme"}}
	file := base
	file.Synopsis = "arquivo"
	db := base
	db.Poster = "novo.jpg"

	merged, conflicts := MergeFields(base, file, db)
	if len(conflicts) != 0 {
		t.Fatalf("conflitos inesperados: %v", conflicts)
	}
	if merged.Synopsis != "arquivo" || merged.Poster != "novo.jpg" {
		t.Fatalf("merge = %+v", merged)
	}
}

func TestMergeFieldsConflict(t *testing.T) {
	base := Fields{Title: "Filme", Year: 2000, Synopsis: "base", Kind: "filmes"}
	file := base
	file.Synopsis = "arquivo"
	db := base
	db.Synopsis = "banco"

	_, conflicts := MergeFields(base, file, db)
	if len(conflicts) != 1 || conflicts[0] != "sinopse" {
		t.Fatalf("conflitos = %v, want [sinopse]", conflicts)
	}
}

func TestMergeFieldsSameChange(t *testing.T) {
	base := Fields{Title: "Filme", Year: 2000, Synopsis: "base", Kind: "filmes"}
	file := base
	file.Synopsis = "igual"
	db := base
	db.Synopsis = "igual"

	merged, conflicts := MergeFields(base, file, db)
	if len(conflicts) != 0 || merged.Synopsis != "igual" {
		t.Fatalf("merge = %+v conflicts=%v", merged, conflicts)
	}
}

func TestMergeNotes(t *testing.T) {
	base := []byte("---\ntipo: filmes\nano: \"2000\"\nposter: \"p.jpg\"\nassistido: false\n---\n\n# Filme (2000)\n\n![poster](p.jpg)\n\nbase\n")
	file := []byte("---\ntipo: filmes\nano: \"2000\"\nposter: \"p.jpg\"\nassistido: false\n---\n\n# Filme (2000)\n\n![poster](p.jpg)\n\narquivo\n")
	db := []byte("---\ntipo: filmes\nano: \"2000\"\nposter: \"novo.jpg\"\nassistido: true\n---\n\n# Filme (2000)\n\n![poster](novo.jpg)\n\nbase\n")

	merged, conflicts, err := MergeNotes(base, file, db)
	if err != nil {
		t.Fatalf("MergeNotes: %v", err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("conflitos: %v", conflicts)
	}
	f, err := ParseNote("Filmes/Filme (2000).md", merged)
	if err != nil {
		t.Fatalf("ParseNote: %v", err)
	}
	if f.Synopsis != "arquivo" || f.Poster != "novo.jpg" || !f.Assisted {
		t.Fatalf("merged = %+v", f)
	}
}
