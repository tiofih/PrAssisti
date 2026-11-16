// Package poster normaliza o campo de pôster das obras.
//
// Só duas origens são aceitas: arquivo servido pela própria app (/posters/...)
// e imagem do TMDB (https://image.tmdb.org/...). Qualquer outra coisa —
// inclusive URL protocol-relative (//evil.tld/x.jpg) e esquemas como
// javascript: ou data: — é recusada, para nunca terminar num <img src>.
package poster

import "strings"

const (
	// InternalPrefix é a rota servida pela app para pôster do vault.
	InternalPrefix = "/posters/"
	// legacyPrefix é o caminho relativo ao vault gravado pelo sync.
	legacyPrefix = "Projetos/assets/posters/"
	tmdbPrefix   = "https://image.tmdb.org/"
)

// Valid diz se o valor é uma das origens aceitas, sem converter nada. Use na
// escrita (formulário, sync do vault) para não guardar lixo no banco.
func Valid(raw string) bool {
	p := strings.TrimSpace(raw)
	if p == "" || strings.ContainsRune(p, '\\') {
		return false
	}
	rest, ok := strings.CutPrefix(p, tmdbPrefix)
	if !ok {
		rest, ok = strings.CutPrefix(p, legacyPrefix)
	}
	if !ok {
		rest, ok = strings.CutPrefix(p, InternalPrefix)
	}
	if !ok {
		return false
	}
	return rest != "" && !strings.HasPrefix(rest, "/") && !hasDotDot(rest)
}

// Normalize valida e converte para a forma servida pela app: caminho do vault
// vira /posters/..., TMDB fica como está, o resto vira "". Idempotente.
func Normalize(raw string) string {
	p := strings.TrimSpace(raw)
	if !Valid(p) {
		return ""
	}
	if rest, ok := strings.CutPrefix(p, tmdbPrefix); ok {
		return tmdbPrefix + rest
	}
	if rest, ok := strings.CutPrefix(p, legacyPrefix); ok {
		return InternalPrefix + rest
	}
	rest, _ := strings.CutPrefix(p, InternalPrefix)
	return InternalPrefix + rest
}

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
