package web

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/tiofih/PrAssisti/internal/catalog"
)

func (s *Server) queue(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	current, backup, err := s.cat.ListQueue(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("list queue", "error", err)
		http.Error(w, s.bundle.T(locale, "err.load_queue"), http.StatusBadGateway)
		return
	}
	for i := range current {
		current[i].Poster = posterURL(current[i].Poster)
	}
	for i := range backup {
		backup[i].Poster = posterURL(backup[i].Poster)
	}
	flash, undo, kind, position := s.flashFromQuery(locale, r)
	s.render(w, r, "queue", pageData{
		T:         s.bundle.Func(locale),
		Locale:    locale,
		UserID:    s.userIDFor(r),
		Title:     s.bundle.T(locale, "nav.queue"),
		Nav:       "queue",
		Current:   current,
		Backup:    backup,
		Flash:     flash,
		FlashUndo: undo,
		FlashKind: kind,
		FlashPos:  position,
	})
}

// flashFromQuery monta o toast a partir de ?flash=, e o undo quando existe.
func (s *Server) flashFromQuery(locale string, r *http.Request) (string, int64, string, int) {
	q := r.URL.Query()
	switch q.Get("flash") {
	case "queued":
		return s.bundle.T(locale, "flash.queued"), 0, "", 0
	case "saved":
		return s.bundle.T(locale, "flash.saved"), 0, "", 0
	case "resynced":
		return s.bundle.T(locale, "flash.resynced"), 0, "", 0
	case "resync_failed":
		return s.bundle.T(locale, "flash.resync_failed"), 0, "", 0
	case "added":
		return s.bundle.T(locale, "flash.added"), 0, "", 0
	case "list_added":
		return s.bundle.T(locale, "flash.list_added"), 0, "", 0
	case "list_renamed":
		return s.bundle.T(locale, "flash.list_renamed"), 0, "", 0
	case "list_deleted":
		return s.bundle.T(locale, "flash.list_deleted"), 0, "", 0
	case "list_name":
		return s.bundle.T(locale, "lists.name_required"), 0, "", 0
	case "tagged":
		return s.bundle.T(locale, "flash.tagged"), 0, "", 0
	case "password":
		return s.bundle.T(locale, "flash.password_changed"), 0, "", 0
	case "user_created":
		return s.bundle.T(locale, "flash.user_created"), 0, "", 0
	case "tmdb":
		return s.bundle.T(locale, "flash.tmdb_saved"), 0, "", 0
	case "restored":
		return s.bundle.T(locale, "flash.restored"), 0, "", 0
	case "removed":
		kind := q.Get("kind")
		if !catalog.ValidQueueKind(kind) {
			kind = catalog.QueueCurrent
		}
		id, _ := strconv.ParseInt(q.Get("undo"), 10, 64)
		pos, _ := strconv.Atoi(q.Get("pos"))
		return s.bundle.T(locale, "flash.removed"), id, kind, pos
	}
	return "", 0, "", 0
}

func (s *Server) addToQueue(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		http.Error(w, s.bundle.T(s.locale(r), "err.queue_kind"), http.StatusBadRequest)
		return
	}
	if err := s.cat.AddToQueue(r.Context(), s.userIDFor(r), id, kind); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d?flash=queued", id), http.StatusSeeOther)
}

func (s *Server) removeFromQueue(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		kind = catalog.QueueCurrent
	}
	removedKind, position, err := s.cat.RemoveFromQueue(r.Context(), s.userIDFor(r), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if catalog.ValidQueueKind(removedKind) {
		kind = removedKind
	}
	http.Redirect(w, r,
		fmt.Sprintf("/queue?flash=removed&undo=%d&kind=%s&pos=%d", id, kind, position),
		http.StatusSeeOther)
}

// restoreQueueItem desfaz a remoção devolvendo o filme à posição original.
func (s *Server) restoreQueueItem(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		kind = catalog.QueueCurrent
	}
	position, _ := strconv.Atoi(r.FormValue("pos"))
	if err := s.cat.AddToQueueAt(r.Context(), s.userIDFor(r), id, kind, position); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/queue?flash=restored", http.StatusSeeOther)
}

// reorderQueue grava a ordem arrastada na tela. Recebe os ids na ordem final.
func (s *Server) reorderQueue(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	kind := r.FormValue("kind")
	if !catalog.ValidQueueKind(kind) {
		http.Error(w, s.bundle.T(s.locale(r), "err.queue_kind"), http.StatusBadRequest)
		return
	}
	ids, err := parseIDs(r.FormValue("ids"))
	if err != nil || len(ids) == 0 {
		http.Error(w, s.bundle.T(s.locale(r), "err.queue_order"), http.StatusBadRequest)
		return
	}
	if err := s.cat.SetQueueOrder(r.Context(), s.userIDFor(r), kind, ids); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseIDs lê "3,1,7" na ordem em que veio.
func parseIDs(raw string) ([]int64, error) {
	parts := strings.Split(raw, ",")
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("id inválido: %q", p)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *Server) moveQueue(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	dir := 1
	if r.FormValue("dir") == "up" {
		dir = -1
	}
	if err := s.cat.MoveQueueItem(r.Context(), s.userIDFor(r), id, dir); err != nil {
		http.Error(w, s.errText(s.locale(r), err), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/queue", http.StatusSeeOther)
}
