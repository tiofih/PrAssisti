package web

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/tiofih/PrAssisti/internal/auth"
	"github.com/tiofih/PrAssisti/internal/tmdb"
)

// settings mostra a conta atual. Blocos de administração entram depois.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	flash, _, _, _ := s.flashFromQuery(locale, r)
	data := pageData{
		T:           s.bundle.Func(locale),
		Locale:      locale,
		UserID:      s.userIDFor(r),
		Title:       s.bundle.T(locale, "settings.title"),
		Nav:         "settings",
		CurrentUser: s.currentUser(r),
		Flash:       flash,
	}
	if s.currentUser(r).IsAdmin && s.auth != nil {
		users, err := s.auth.ListUsers(r.Context())
		if err != nil {
			slog.Error("list users", "error", err)
		}
		data.Users = users
		if s.cfg != nil {
			if key, err := s.cfg.Get(r.Context(), tmdbKeyName); err == nil && key != "" {
				data.TMDBConfigured = true
				data.TMDBHint = maskKey(key)
			}
		}
	}
	s.render(w, r, "settings", data)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	current := r.FormValue("current")
	next := r.FormValue("new")
	if next != r.FormValue("confirm") {
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_mismatch"))
		return
	}
	if len(next) < auth.MinPasswordLength {
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
		return
	}
	if err := s.auth.ChangePassword(r.Context(), s.userIDFor(r), current, next); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_wrong"))
			return
		}
		if errors.Is(err, auth.ErrWeakPassword) {
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
			return
		}
		slog.Error("change password", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
		return
	}
	// A troca derrubou todas as sessões (inclusive esta): devolve uma nova para
	// quem acabou de trocar não cair no login.
	token, err := s.auth.CreateSession(r.Context(), s.userIDFor(r))
	if err != nil {
		slog.Error("recreate session after password change", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
		return
	}
	s.setSessionCookie(w, token)
	http.Redirect(w, r, "/settings?flash=password", http.StatusSeeOther)
}

// createUser cria uma conta (só admin).
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || !s.requireAdmin(w, r) {
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	err := s.auth.CreateUser(r.Context(),
		r.FormValue("username"), r.FormValue("password"), r.FormValue("admin") == "on")
	switch {
	case err == nil:
		http.Redirect(w, r, "/settings?flash=user_created", http.StatusSeeOther)
	case errors.Is(err, auth.ErrUserExists):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.user_exists"))
	case errors.Is(err, auth.ErrWeakPassword):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
	case errors.Is(err, auth.ErrInvalidUsername):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.user_invalid"))
	default:
		slog.Error("create user", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
	}
}

// resetUserPassword redefine a senha de outra conta (só admin).
func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || !s.requireAdmin(w, r) {
		return
	}
	locale := s.locale(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	switch err := s.auth.SetPassword(r.Context(), id, r.FormValue("password")); {
	case err == nil:
		http.Redirect(w, r, "/settings?flash=password", http.StatusSeeOther)
	case errors.Is(err, auth.ErrWeakPassword):
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.password_short"))
	default:
		slog.Error("reset password", "error", err)
		s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
	}
}

// saveTMDBKey valida a chave contra o TMDB antes de gravar. A chave nunca é
// exibida nem registrada em log.
func (s *Server) saveTMDBKey(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || !s.requireAdmin(w, r) {
		return
	}
	locale := s.locale(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(locale, "err.form"), http.StatusBadRequest)
		return
	}
	key := strings.TrimSpace(r.FormValue("key"))

	if key != "" {
		// Valida antes de gravar: chave errada tem que doer agora, não na
		// primeira busca.
		probe := tmdb.New(key)
		if _, err := probe.Search(r.Context(), "matrix", 0); err != nil {
			slog.Warn("chave do TMDB rejeitada", "error", err)
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "settings.tmdb_invalid"))
			return
		}
	}
	if s.cfg != nil {
		if err := s.cfg.Set(r.Context(), tmdbKeyName, key); err != nil {
			slog.Error("save tmdb key", "error", err)
			s.renderSettingsError(w, r, locale, s.bundle.T(locale, "err.generic"))
			return
		}
	}
	if setter, ok := s.search.(KeySetter); ok {
		setter.SetKey(key)
	}
	http.Redirect(w, r, "/settings?flash=tmdb", http.StatusSeeOther)
}

// maskKey mostra só os 4 últimos dígitos.
func maskKey(key string) string {
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

// requireAdmin bloqueia quem não é admin. Responde 403 e devolve false.
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if s.auth == nil {
		// Modo single-user sem autenticação: não há contas para gerenciar.
		http.NotFound(w, r)
		return false
	}
	if s.currentUser(r).IsAdmin {
		return true
	}
	http.Error(w, s.bundle.T(s.locale(r), "err.forbidden"), http.StatusForbidden)
	return false
}

func (s *Server) renderSettingsError(w http.ResponseWriter, r *http.Request, locale, msg string) {
	s.render(w, r, "settings", pageData{
		Status:      http.StatusUnprocessableEntity,
		T:           s.bundle.Func(locale),
		Locale:      locale,
		UserID:      s.userIDFor(r),
		Title:       s.bundle.T(locale, "settings.title"),
		Nav:         "settings",
		CurrentUser: s.currentUser(r),
		Error:       msg,
	})
}
