package web

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/tiofih/PrAssisti/internal/catalog"
)

// lists mostra as listas curadas do usuário.
func (s *Server) lists(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	lists, err := s.cat.Lists(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("list lists", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	flash, _, _, _ := s.flashFromQuery(locale, r)
	s.render(w, r, "lists", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Title:  s.bundle.T(locale, "lists.title"),
		Nav:    "lists",
		Lists:  lists,
		Flash:  flash,
	})
}

// createList cria uma lista e abre ela.
func (s *Server) createList(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	id, err := s.cat.CreateList(r.Context(), s.userIDFor(r), r.FormValue("name"))
	if errors.Is(err, catalog.ErrEmptyListName) {
		http.Redirect(w, r, "/lists?flash=list_name", http.StatusSeeOther)
		return
	}
	if err != nil {
		slog.Error("create list", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/lists/%d", id), http.StatusSeeOther)
}

// list mostra uma lista com os filmes dela.
func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	list, err := s.cat.GetList(r.Context(), locale, s.userIDFor(r), id)
	if errors.Is(err, catalog.ErrListNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("get list", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	for i := range list.Items {
		list.Items[i].Poster = posterURL(list.Items[i].Poster)
	}
	s.render(w, r, "list", pageData{
		T:      s.bundle.Func(locale),
		Locale: locale,
		UserID: s.userIDFor(r),
		Title:  list.Name,
		Nav:    "lists",
		List:   list,
	})
}

func (s *Server) renameList(w http.ResponseWriter, r *http.Request) {
	id, ok := s.listIDFromPath(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	if err := s.cat.RenameList(r.Context(), s.userIDFor(r), id, r.FormValue("name")); err != nil {
		if errors.Is(err, catalog.ErrEmptyListName) || errors.Is(err, catalog.ErrListNotFound) {
			http.Redirect(w, r, "/lists", http.StatusSeeOther)
			return
		}
		slog.Error("rename list", "error", err)
		http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/lists/%d?flash=list_renamed", id), http.StatusSeeOther)
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request) {
	id, ok := s.listIDFromPath(w, r)
	if !ok {
		return
	}
	if err := s.cat.DeleteList(r.Context(), s.userIDFor(r), id); err != nil && !errors.Is(err, catalog.ErrListNotFound) {
		slog.Error("delete list", "error", err)
		http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, "/lists?flash=list_deleted", http.StatusSeeOther)
}

// addToList põe o filme numa lista escolhida no formulário da página dele.
func (s *Server) addToList(w http.ResponseWriter, r *http.Request) {
	movieID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.FormValue("list_id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	if err := s.cat.AddToList(r.Context(), s.userIDFor(r), id, movieID); err != nil {
		if errors.Is(err, catalog.ErrListNotFound) {
			http.NotFound(w, r)
			return
		}
		slog.Error("add to list", "error", err)
		http.Error(w, s.bundle.T(locale, "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/movies/%d?flash=list_added", movieID), http.StatusSeeOther)
}

func (s *Server) removeFromList(w http.ResponseWriter, r *http.Request) {
	id, ok := s.listIDFromPath(w, r)
	if !ok {
		return
	}
	movieID, err := strconv.ParseInt(r.PathValue("movie"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.cat.RemoveFromList(r.Context(), s.userIDFor(r), id, movieID); err != nil {
		slog.Error("remove from list", "error", err)
		http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/lists/%d", id), http.StatusSeeOther)
}

func (s *Server) listIDFromPath(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}
