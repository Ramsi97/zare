// Package api is the REST API behind the website. It uses the same store,
// matching and digest code as the bot, so a change made in one shows up in
// the other.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ramsi97/zare/internal/digest"
	"github.com/Ramsi97/zare/internal/match"
	"github.com/Ramsi97/zare/internal/store"
	"github.com/Ramsi97/zare/internal/telegram"
)

const (
	CookieName = "zare_session"
	SessionTTL = 30 * 24 * time.Hour
	// LoginMaxAge is how old a Telegram sign-in may be when it reaches us.
	LoginMaxAge = 24 * time.Hour
	maxBody     = 16 << 10
)

type Server struct {
	Store       *store.Store
	Digest      *digest.Service
	BotToken    string
	BotUsername string
	// WebOrigin is the website's origin. Changes coming from any other
	// origin are refused. Empty only in local development.
	WebOrigin string
	// DevLogin allows signing in with just a Telegram ID, for local testing
	// without a public domain. Refused unless WebOrigin is http://localhost.
	DevLogin bool
	Log      *slog.Logger
	Now      func() time.Time
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// DevLoginAllowed reports whether dev sign-in may be turned on.
func DevLoginAllowed(webOrigin string) bool {
	u, err := url.Parse(webOrigin)
	if err != nil || u.Scheme != "http" {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1"
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) })
	mux.HandleFunc("GET /api/options", s.options)
	mux.HandleFunc("POST /api/auth/telegram", s.loginTelegram)
	mux.HandleFunc("POST /api/auth/dev", s.loginDev)
	mux.HandleFunc("POST /api/auth/logout", s.logout)

	mux.HandleFunc("GET /api/me", s.withUser(s.me))
	mux.HandleFunc("DELETE /api/me", s.withUser(s.deleteMe))
	mux.HandleFunc("POST /api/consent", s.withUser(s.consent))
	mux.HandleFunc("PUT /api/profile", s.withConsent(s.saveProfile))
	mux.HandleFunc("PUT /api/pause", s.withConsent(s.setPause))
	mux.HandleFunc("GET /api/channels", s.withConsent(s.channels))
	mux.HandleFunc("PUT /api/channels/{id}/follow", s.withConsent(s.follow(true)))
	mux.HandleFunc("DELETE /api/channels/{id}/follow", s.withConsent(s.follow(false)))
	mux.HandleFunc("GET /api/today", s.withConsent(s.today))
	return s.guard(mux)
}

// guard refuses changes from other websites (CSRF) and limits body size.
// The session cookie is also SameSite=Lax, so this is a second layer.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); s.WebOrigin != "" && o != s.WebOrigin {
				writeErr(w, http.StatusForbidden, "request from another site")
				return
			}
			if r.ContentLength != 0 && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				writeErr(w, http.StatusUnsupportedMediaType, "send JSON")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}
		next.ServeHTTP(w, r)
	})
}

type userHandler func(w http.ResponseWriter, r *http.Request, u store.User)

func (s *Server) withUser(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		u, err := s.Store.SessionUser(r.Context(), c.Value)
		if errors.Is(err, store.ErrNotFound) {
			s.clearCookie(w)
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		h(w, r, u)
	}
}

// withConsent also requires that the user agreed to the privacy terms.
func (s *Server) withConsent(h userHandler) http.HandlerFunc {
	return s.withUser(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if u.ConsentAt == nil {
			writeErr(w, http.StatusForbidden, "consent required")
			return
		}
		h(w, r, u)
	})
}

// --- sign in ---

func (s *Server) loginTelegram(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "could not read request")
		return
	}
	lu, err := telegram.VerifyLogin(s.BotToken, body, s.now(), LoginMaxAge)
	if err != nil {
		s.Log.Info("rejected sign-in", "err", err)
		writeErr(w, http.StatusUnauthorized, "Telegram sign-in could not be verified. Please try again.")
		return
	}
	s.startSession(w, r, lu.ID)
}

func (s *Server) loginDev(w http.ResponseWriter, r *http.Request) {
	if !s.DevLogin || !DevLoginAllowed(s.WebOrigin) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	var req struct {
		TelegramID int64 `json:"telegram_id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.TelegramID <= 0 {
		writeErr(w, http.StatusBadRequest, "telegram_id must be positive")
		return
	}
	s.startSession(w, r, req.TelegramID)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, telegramID int64) {
	u, err := s.Store.EnsureUser(r.Context(), telegramID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	token, err := s.Store.CreateSession(r.Context(), u.ID, SessionTTL)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", MaxAge: int(SessionTTL.Seconds()),
		HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode,
	})
	s.writeMe(w, r, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		if err := s.Store.DeleteSession(r.Context(), c.Value); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) secure() bool { return strings.HasPrefix(s.WebOrigin, "https://") }

func (s *Server) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode})
}

// --- profile ---

type optionsJSON struct {
	Types       []match.Option `json:"types"`
	Fields      []match.Option `json:"fields"`
	Locations   []match.Option `json:"locations"`
	BotUsername string         `json:"bot_username"`
	DevLogin    bool           `json:"dev_login"`
}

func (s *Server) options(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, optionsJSON{
		Types: match.Types, Fields: match.Fields, Locations: match.Locations,
		BotUsername: s.BotUsername, DevLogin: s.DevLogin && DevLoginAllowed(s.WebOrigin),
	})
}

type meJSON struct {
	TelegramID int64    `json:"telegram_id"`
	Consented  bool     `json:"consented"`
	SignedUp   bool     `json:"signed_up"` // finished choosing goals, in the bot or here
	DigestHour int      `json:"digest_hour"`
	Timezone   string   `json:"timezone"`
	Paused     bool     `json:"paused"`
	BotBlocked bool     `json:"bot_blocked"`
	Types      []string `json:"types"`
	Field      string   `json:"field"`
	Location   string   `json:"location"`
}

func (s *Server) writeMe(w http.ResponseWriter, r *http.Request, u store.User) {
	in, err := s.Store.MainInterest(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	types := in.Types
	if types == nil {
		types = []string{}
	}
	writeJSON(w, 200, meJSON{
		TelegramID: u.TelegramID, Consented: u.ConsentAt != nil, SignedUp: u.Step == store.StepDone,
		DigestHour: u.DigestHour, Timezone: u.Timezone, Paused: u.Paused, BotBlocked: u.BlockedAt != nil,
		Types: types, Field: in.Field, Location: in.Location,
	})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, u store.User) { s.writeMe(w, r, u) }

func (s *Server) consent(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.ConsentAt == nil {
		if err := s.Store.SetConsent(r.Context(), u.ID); err != nil {
			s.fail(w, r, err)
			return
		}
		// Bot sign-up continues from the first question, as after the bot's
		// own consent button.
		if u.Step == store.StepConsent {
			if err := s.Store.SetStep(r.Context(), u.ID, store.StepTypes); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	s.reload(w, r, u)
}

func (s *Server) reload(w http.ResponseWriter, r *http.Request, u store.User) {
	u, err := s.Store.UserByID(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeMe(w, r, u)
}

func valid(opts []match.Option, id string) bool {
	return slices.ContainsFunc(opts, func(o match.Option) bool { return o.ID == id })
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Types      []string `json:"types"`
		Field      string   `json:"field"`
		Location   string   `json:"location"`
		DigestHour *int     `json:"digest_hour"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	var types []string
	for _, t := range req.Types {
		if !valid(match.Types, t) {
			writeErr(w, http.StatusBadRequest, "unknown type "+strconv.Quote(t))
			return
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	switch {
	case len(types) == 0:
		writeErr(w, http.StatusBadRequest, "Choose at least one kind of opportunity.")
		return
	case !valid(match.Fields, req.Field):
		writeErr(w, http.StatusBadRequest, "unknown field")
		return
	case !valid(match.Locations, req.Location):
		writeErr(w, http.StatusBadRequest, "unknown location")
		return
	case req.DigestHour == nil || *req.DigestHour < 0 || *req.DigestHour > 23:
		writeErr(w, http.StatusBadRequest, "digest_hour must be 0 to 23")
		return
	}
	err := s.Store.SaveProfile(r.Context(), u.ID, store.Profile{
		Types: types, Field: req.Field, Location: req.Location, DigestHour: *req.DigestHour,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.reload(w, r, u)
}

func (s *Server) setPause(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Paused bool `json:"paused"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Store.SetPaused(r.Context(), u.ID, req.Paused); err != nil {
		s.fail(w, r, err)
		return
	}
	s.reload(w, r, u)
}

func (s *Server) deleteMe(w http.ResponseWriter, r *http.Request, u store.User) {
	if _, err := s.Store.DeleteUser(r.Context(), u.TelegramID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// --- channels ---

type channelJSON struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Username  string `json:"username"`
	Link      string `json:"link"` // empty for private channels
	Following bool   `json:"following"`
	Matches   int    `json:"matches"` // matching opportunities in the past 30 days
}

func (s *Server) channels(w http.ResponseWriter, r *http.Request, u store.User) {
	recs, err := s.Store.RecommendChannels(r.Context(), u.ID, s.now().Add(-store.RecommendWindow))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]channelJSON, len(recs))
	for i, c := range recs {
		out[i] = channelJSON{ID: c.ID, Title: c.Title, Username: c.Username, Following: c.Followed, Matches: c.Matches}
		if c.Username != "" {
			out[i].Link = "https://t.me/" + c.Username
		}
	}
	writeJSON(w, 200, map[string]any{"channels": out})
}

func (s *Server) follow(on bool) userHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad channel id")
			return
		}
		if on {
			err = s.Store.Follow(r.Context(), u.ID, id)
		} else {
			err = s.Store.Unfollow(r.Context(), u.ID, id)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- today ---

type itemJSON struct {
	ID           int64   `json:"id"`
	Type         string  `json:"type"`
	TypeLabel    string  `json:"type_label"`
	Title        string  `json:"title"`
	Organization string  `json:"organization"`
	Location     string  `json:"location"`
	Deadline     *string `json:"deadline"` // YYYY-MM-DD, or null when the post gives none
	DeadlineText string  `json:"deadline_text"`
	Urgent       bool    `json:"urgent"` // closes today or tomorrow
	Link         string  `json:"link"`
}

func (s *Server) today(w http.ResponseWriter, r *http.Request, u store.User) {
	now := s.now()
	local := digest.LocalDate(now, u.Timezone)
	items, more, err := s.Digest.TodayItems(r.Context(), u.ID, local, now)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]itemJSON, len(items))
	for i, o := range items {
		text, urgent := digest.DeadlineLabel(o.Deadline, local)
		out[i] = itemJSON{
			ID: o.ID, Type: o.Type, TypeLabel: match.Label(match.Types, o.Type), Title: o.Title,
			Organization: o.Organization, Location: o.Location, DeadlineText: text, Urgent: urgent, Link: o.Link,
		}
		if o.Deadline != nil {
			d := o.Deadline.Format(time.DateOnly)
			out[i].Deadline = &d
		}
	}
	writeJSON(w, 200, map[string]any{
		"date": local.Format(time.DateOnly), "items": out, "more": more,
		"signed_up": u.Step == store.StepDone, "paused": u.Paused,
	})
}

// --- helpers ---

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.Log.Error("api", "method", r.Method, "path", r.URL.Path, "err", err)
	writeErr(w, http.StatusInternalServerError, "something went wrong")
}
