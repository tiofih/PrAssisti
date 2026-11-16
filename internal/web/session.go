package web

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/tiofih/PrAssisti/internal/auth"
)

func (s *Server) setLang(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if code != "pt-BR" && code != "en" {
		http.NotFound(w, r)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "lang",
		Value:    code,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		SameSite: http.SameSiteLaxMode,
	})
	target := "/movies"
	if ref := r.Header.Get("Referer"); ref != "" {
		if u, err := url.Parse(ref); err == nil && sameHost(ref, r.Host) {
			target = u.RequestURI()
		}
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	s.render(w, r, "login", pageData{T: s.bundle.Func(locale), Locale: locale, Title: s.bundle.T(locale, "login.title")})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	locale := s.locale(r)
	if s.auth == nil {
		http.Redirect(w, r, "/movies", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.bundle.T(s.locale(r), "err.form"), http.StatusBadRequest)
		return
	}
	username := r.FormValue("username")
	key := hostOnly(r.RemoteAddr) + "|" + strings.ToLower(username)
	if !s.loginLimiter.Allowed(key) {
		s.render(w, r, "login", pageData{Status: http.StatusTooManyRequests, T: s.bundle.Func(locale), Locale: locale, Error: s.bundle.T(locale, "err.too_many")})
		return
	}
	uid, err := s.auth.Authenticate(r.Context(), username, r.FormValue("password"))
	if err != nil {
		s.loginLimiter.Fail(key)
		s.render(w, r, "login", pageData{Status: http.StatusUnauthorized, T: s.bundle.Func(locale), Locale: locale, Error: s.bundle.T(locale, "err.invalid_credentials")})
		return
	}
	s.loginLimiter.Reset(key)
	token, err := s.auth.CreateSession(r.Context(), uid)
	if err != nil {
		http.Error(w, s.bundle.T(locale, "err.session"), http.StatusInternalServerError)
		return
	}
	s.setSessionCookie(w, token)
	http.Redirect(w, r, "/movies", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if c, err := r.Cookie(sessionCookie); err == nil {
			_ = s.auth.DeleteSession(r.Context(), c.Value)
		}
	}
	s.clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// changePassword troca a senha do próprio usuário.
// setSessionCookie grava o cookie de sessão. É o único cookie com o token.
func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure,
		MaxAge:   int(auth.SessionDuration.Seconds()),
	})
}

// clearSessionCookie expira o cookie no browser.
func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure,
	})
}

// logoutAll derruba todas as sessões do usuário, inclusive a atual.
func (s *Server) logoutAll(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if err := s.auth.DeleteUserSessions(r.Context(), s.userIDFor(r)); err != nil {
			slog.Error("logout all", "error", err)
			http.Error(w, s.bundle.T(s.locale(r), "err.generic"), http.StatusBadGateway)
			return
		}
	}
	s.clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
