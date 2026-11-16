package web

import (
	"log/slog"
	"net/http"

	"github.com/tiofih/PrAssisti/internal/catalog"
)

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	st, err := s.cat.Stats(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("stats", "error", err)
		http.Error(w, s.bundle.T(locale, "err.load_stats"), http.StatusBadGateway)
		return
	}
	for i := range st.TopRated {
		st.TopRated[i].Poster = posterURL(st.TopRated[i].Poster)
	}
	s.render(w, r, "stats", pageData{
		T:         s.bundle.Func(locale),
		Locale:    locale,
		UserID:    s.userIDFor(r),
		Title:     s.bundle.T(locale, "stats.title"),
		Nav:       "stats",
		Stats:     st,
		MaxDecade: maxCount(st.ByDecade),
		MaxKind:   maxCount(st.ByKind),
		MaxRating: maxCount(st.Ratings),
	})
}

// maxCount devolve o maior Count da série, usado para escalar as barras.
func maxCount(rows []catalog.StatCount) int {
	max := 0
	for _, row := range rows {
		if row.Count > max {
			max = row.Count
		}
	}
	return max
}
