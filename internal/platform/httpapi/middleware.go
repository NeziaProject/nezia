// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/platform/logger"
)

const (
	sessionCookieName = "nezia_session"
	csrfHeaderName    = "X-CSRF-Token"
	maxJSONBodyBytes  = 1 * 1024 * 1024 // 1 MiB
)

type ctxKey string

const (
	actorCtxKey ctxKey = "nezia_actor"
	nodeCtxKey  ctxKey = "nezia_node"
	contourWeb         = "web"
)

// Actor identifies an authenticated admin or service caller.
type Actor struct {
	AdminID   string
	SessionID string
	Contour   string // "web" | "service"
}

func actorFrom(ctx context.Context) Actor {
	if a, ok := ctx.Value(actorCtxKey).(Actor); ok {
		return a
	}
	return Actor{}
}

func nodeFrom(ctx context.Context) *domain.Node {
	if n, ok := ctx.Value(nodeCtxKey).(*domain.Node); ok {
		return n
	}
	return nil
}

var reSafeCorrelationID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func (s *Server) withCorrelation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cid := strings.TrimSpace(r.Header.Get("X-Correlation-ID"))
		if !reSafeCorrelationID.MatchString(cid) {
			cid = uuid.NewString()
		}
		if !strings.HasPrefix(r.URL.Path, "/sub/") && !strings.HasPrefix(r.URL.Path, "/invite/") {
			w.Header().Set("X-Correlation-ID", cid)
		}
		next.ServeHTTP(w, r.WithContext(logger.WithCorrelation(r.Context(), cid)))
	})
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Allow internal service/plugin callers via constant-time X-Service-Token.
		if tok := strings.TrimSpace(r.Header.Get("X-Service-Token")); tok != "" && s.cfg.ServiceToken != "" {
			if auth.EqualConstantTime(tok, s.cfg.ServiceToken) {
				ctx := context.WithValue(r.Context(), actorCtxKey, Actor{AdminID: "service", Contour: "service"})
				next(w, r.WithContext(ctx))
				return
			}
			writeError(w, http.StatusUnauthorized, "invalid service token")
			return
		}

		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		sess, err := s.store.GetSessionByTokenHash(r.Context(), auth.HashToken(cookie.Value))
		if err != nil || time.Now().UTC().After(sess.ExpiresAt) {
			writeError(w, http.StatusUnauthorized, "session expired")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !auth.EqualConstantTime(r.Header.Get(csrfHeaderName), sess.CSRFToken) {
				writeError(w, http.StatusForbidden, "csrf token mismatch")
				return
			}
		}
		_ = s.store.TouchSession(r.Context(), sess.ID, time.Now().UTC())
		ctx := context.WithValue(r.Context(), actorCtxKey, Actor{
			AdminID:   sess.AdminID,
			SessionID: sess.ID,
			Contour:   contourWeb,
		})
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) requireNode(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimSpace(r.Header.Get("X-Node-Token"))
		if tok == "" {
			writeError(w, http.StatusUnauthorized, "missing X-Node-Token")
			return
		}
		node, err := s.store.GetNodeByTokenHash(r.Context(), auth.HashToken(tok))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid node token")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), nodeCtxKey, node)))
	}
}

func decodeJSON(r *http.Request, dst any) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxJSONBodyBytes))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	err := decodeJSON(r, dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrInvalidInput), errors.Is(err, domain.ErrExhaustedIPs):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, domain.ErrUnauthorized), errors.Is(err, domain.ErrTokenExpired):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrReplayDetected):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, domain.ErrInviteInvalid), errors.Is(err, domain.ErrInviteExhausted):
		writeError(w, http.StatusGone, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func clientIP(r *http.Request) string {
	raw := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil && host != "" {
		raw = host
	}
	if addr, err := netip.ParseAddr(raw); err == nil {
		addr = addr.Unmap()
		if addr.Is6() {
			return netip.PrefixFrom(addr, 64).Masked().String()
		}
		return addr.String()
	}
	return raw
}

const maxRateLimiterBuckets = 10000

type rateLimiter struct {
	mu          sync.Mutex
	buckets     map[string][]time.Time
	lastCleanup time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: make(map[string][]time.Time)}
}

func (rl *rateLimiter) allowPerMinute(bucket string, limit int) bool {
	now := time.Now().UTC()
	cutoff := now.Add(-time.Minute)

	rl.mu.Lock()
	defer rl.mu.Unlock()
	if now.Sub(rl.lastCleanup) > 2*time.Minute || len(rl.buckets) > maxRateLimiterBuckets {
		for k, hits := range rl.buckets {
			if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
				delete(rl.buckets, k)
			}
		}
		rl.lastCleanup = now
	}
	hits, exists := rl.buckets[bucket]
	if !exists && len(rl.buckets) >= maxRateLimiterBuckets {
		return false // Fail-closed under flood without wiping existing brute-force buckets (M-26).
	}
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= limit {
		rl.buckets[bucket] = kept
		return false
	}
	rl.buckets[bucket] = append(kept, now)
	return true
}
