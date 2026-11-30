package web

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/tiofih/PrAssisti/internal/importer"
)

const (
	// O upload tem teto: histórico de streaming é grande, mas o request não
	// pode virar um vetor de memória. Acima disso, use o CLI (cmd/import).
	maxImportBytes   = 4 << 20
	maxImportEntries = 500
)

// importView é o que o template mostra depois do upload.
type importView struct {
	Source    string
	Read      int
	Truncated bool
	Report    importer.Report
	Lines     []importLineView
}

type importLineView struct {
	Title   string
	Matched string
	Status  string
	Class   string
	Detail  string
}

// canImportTMDB evita o nome tmdbConfigured para não colidir com o helper da
// ficha do filme (PRs independentes).
func (s *Server) canImportTMDB(ctx context.Context) bool {
	if s.search == nil || s.cfg == nil {
		return false
	}
	key, err := s.cfg.Get(ctx, tmdbKeyName)
	return err == nil && key != ""
}

func (s *Server) importForm(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	flash, _, _, _ := s.flashFromQuery(locale, r)
	s.render(w, r, "import", pageData{
		T:              s.bundle.Func(locale),
		Locale:         locale,
		UserID:         s.userIDFor(r),
		Title:          s.bundle.T(locale, "import.title"),
		Nav:            "import",
		TMDBConfigured: s.canImportTMDB(r.Context()),
		Flash:          flash,
	})
}

func (s *Server) importUpload(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if !s.canImportTMDB(r.Context()) {
		s.renderImportError(w, r, locale, s.bundle.T(locale, "import.no_tmdb"))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
	if err := r.ParseMultipartForm(maxImportBytes); err != nil {
		s.renderImportError(w, r, locale, s.bundle.T(locale, "import.invalid_file"))
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		s.renderImportError(w, r, locale, s.bundle.T(locale, "import.invalid_file"))
		return
	}
	defer file.Close()

	source, entries, skipped, err := importer.Parse(file)
	if err != nil {
		slog.Warn("import parse", "error", err)
		s.renderImportError(w, r, locale, s.bundle.T(locale, "import.invalid_file"))
		return
	}
	if len(entries) == 0 && len(skipped) == 0 {
		s.renderImportError(w, r, locale, s.bundle.T(locale, "import.empty"))
		return
	}

	truncated := false
	total := len(entries) + len(skipped)
	if len(entries) > maxImportEntries {
		entries = entries[:maxImportEntries]
		truncated = true
	}

	// O import faz uma busca (e um detalhe) por título: 500 entradas passam
	// do WriteTimeout global de 30s. Estende só este request.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(2 * time.Minute))

	report := importer.Runner{
		Cat:     s.cat,
		Search:  s.search,
		Locale:  locale,
		Workers: 6,
		Write:   true,
	}.Run(r.Context(), s.userIDFor(r), entries)

	view := &importView{Source: string(source), Read: total, Truncated: truncated, Report: report}
	for _, line := range report.Lines {
		view.Lines = append(view.Lines, importLineView{
			Title:   line.Title,
			Matched: line.Matched,
			Status:  s.importStatus(locale, line.Status),
			Class:   string(line.Status),
			Detail:  line.Detail,
		})
	}

	s.render(w, r, "import", pageData{
		T:              s.bundle.Func(locale),
		Locale:         locale,
		UserID:         s.userIDFor(r),
		Title:          s.bundle.T(locale, "import.title"),
		Nav:            "import",
		TMDBConfigured: true,
		Import:         view,
	})
}

func (s *Server) renderImportError(w http.ResponseWriter, r *http.Request, locale, msg string) {
	s.render(w, r, "import", pageData{
		Status:         http.StatusUnprocessableEntity,
		T:              s.bundle.Func(locale),
		Locale:         locale,
		UserID:         s.userIDFor(r),
		Title:          s.bundle.T(locale, "import.title"),
		Nav:            "import",
		TMDBConfigured: s.canImportTMDB(r.Context()),
		Error:          msg,
	})
}

func (s *Server) importStatus(locale string, status importer.Status) string {
	key := "import.status_failed"
	switch status {
	case importer.StatusImported:
		key = "import.status_imported"
	case importer.StatusWouldImport:
		key = "import.status_would_import"
	case importer.StatusSkipped:
		key = "import.status_skipped"
	case importer.StatusNotFound:
		key = "import.status_not_found"
	}
	return s.bundle.T(locale, key)
}
