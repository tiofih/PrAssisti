package web

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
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

func sameHost(raw, host string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Host == host {
		return true
	}
	return u.Hostname() == hostOnly(host)
}

func hostOnly(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	if s.auth == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if uid, err := s.auth.UserForSession(r.Context(), c.Value); err == nil {
				ctx := context.WithValue(r.Context(), userIDKey, uid)
				if user, err := s.auth.User(ctx, uid); err == nil {
					ctx = context.WithValue(ctx, userKey, user)
				}
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, s.bundle.T(s.defaultLocale, "err.unauthorized"), http.StatusUnauthorized)
	})
}

// currentUser devolve quem está logado. Sem autenticação configurada (modo
// single-user), devolve um admin — não há ninguém a restringir.
func (s *Server) currentUser(r *http.Request) auth.User {
	if u, ok := r.Context().Value(userKey).(auth.User); ok {
		return u
	}
	if s.auth == nil {
		return auth.User{ID: s.userID, Username: "", IsAdmin: true}
	}
	return auth.User{ID: s.userIDFor(r)}
}

func (s *Server) userIDFor(r *http.Request) int64 {
	if uid, ok := r.Context().Value(userIDKey).(int64); ok {
		return uid
	}
	return s.userID
}

// locale resolve ?lang= → cookie → Accept-Language (por q-value) → padrão.
func (s *Server) locale(r *http.Request) string {
	valid := func(v string) bool { return v == "pt-BR" || v == "en" }

	if lang := r.URL.Query().Get("lang"); valid(lang) {
		return lang
	}
	if c, err := r.Cookie("lang"); err == nil && valid(c.Value) {
		return c.Value
	}
	if lang := negotiateLanguage(r.Header.Get("Accept-Language")); lang != "" {
		return lang
	}
	return s.defaultLocale
}

// negotiateLanguage escolhe pt-BR/en respeitando a ordem e o q-value do header.
func negotiateLanguage(header string) string {
	type entry struct {
		tag string
		q   float64
	}
	var entries []entry
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(part, ";")
		tag := strings.ToLower(strings.TrimSpace(fields[0]))
		if tag == "" {
			continue
		}
		q := 1.0
		for _, f := range fields[1:] {
			f = strings.TrimSpace(f)
			if strings.HasPrefix(f, "q=") {
				if v, err := strconv.ParseFloat(strings.TrimPrefix(f, "q="), 64); err == nil {
					q = v
				}
			}
		}
		entries = append(entries, entry{tag: tag, q: q})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].q > entries[j].q })
	for _, e := range entries {
		if e.q <= 0 {
			continue
		}
		switch {
		case strings.HasPrefix(e.tag, "pt"):
			return "pt-BR"
		case strings.HasPrefix(e.tag, "en"):
			return "en"
		}
	}
	return ""
}
