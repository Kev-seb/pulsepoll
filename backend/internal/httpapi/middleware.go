package httpapi

import (
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/pulsepoll/backend/internal/auth"
	"github.com/pulsepoll/backend/internal/cache"
	"github.com/pulsepoll/backend/internal/ids"
)

const (
	sessionCookie = "pp_session"
	voterCookie   = "pp_voter"
	ctxClaims     = "claims"
	ctxVoter      = "voterCookie"
)

func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; "+
				"connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		c.Next()
	}
}

func requestLogger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		attrs := []any{
			"method", c.Request.Method,
			"path", c.FullPath(),
			"status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds(),
			"ip", c.ClientIP(),
		}
		if len(c.Errors) > 0 {
			log.Error("request", append(attrs, "err", c.Errors.String())...)
		} else if c.FullPath() != "/api/health" {
			log.Info("request", attrs...)
		}
	}
}

// limitBody caps request bodies so a client can't stream megabytes at us.
func limitBody(n int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, n)
		}
		c.Next()
	}
}

// requireJSON on state-changing requests. Together with SameSite=Lax cookies
// this blocks CSRF: an HTML form on another site can't send application/json,
// and a cross-origin fetch that tries to triggers a CORS preflight we never approve.
func requireJSON() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
			if c.ContentType() != "application/json" {
				fail(c, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
				return
			}
		}
		c.Next()
	}
}

// loadSession reads the session cookie if present. It never rejects a
// request; requireAuth does that.
func loadSession(tokens *auth.Tokens) gin.HandlerFunc {
	return func(c *gin.Context) {
		if raw, err := c.Cookie(sessionCookie); err == nil && raw != "" {
			if claims, err := tokens.Parse(raw); err == nil {
				c.Set(ctxClaims, claims)
			}
		}
		c.Next()
	}
}

func requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if claimsFrom(c) == nil {
			fail(c, http.StatusUnauthorized, "Please log in to continue")
			return
		}
		c.Next()
	}
}

func claimsFrom(c *gin.Context) *auth.Claims {
	v, ok := c.Get(ctxClaims)
	if !ok {
		return nil
	}
	return v.(*auth.Claims)
}

var voterCookieRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ensureVoter gives every browser a random, HttpOnly voter id so anonymous
// audience members can vote once without signing up.
func ensureVoter(secure bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := c.Cookie(voterCookie)
		if err != nil || !voterCookieRe.MatchString(id) {
			id = ids.Hex(16)
			http.SetCookie(c.Writer, &http.Cookie{
				Name: voterCookie, Value: id, Path: "/api/polls",
				MaxAge: 365 * 24 * 3600, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
			})
		}
		c.Set(ctxVoter, id)
		c.Next()
	}
}

// voterID is who is voting: the account if logged in (so clearing cookies
// doesn't grant a second vote), otherwise the anonymous browser cookie.
func voterID(c *gin.Context) string {
	if cl := claimsFrom(c); cl != nil {
		return "u:" + cl.Subject
	}
	return "b:" + c.GetString(ctxVoter)
}

// rateLimit applies a per-IP limit shared across all instances via Redis.
// If Redis is unreachable it fails open: availability beats strictness here.
func rateLimit(l *cache.Limiter, log *slog.Logger, name string, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ok, retry, err := l.Allow(c.Request.Context(), name+":"+c.ClientIP(), limit, window)
		if err != nil {
			log.Warn("rate limiter unavailable", "err", err)
		}
		if !ok {
			c.Header("Retry-After", fmt.Sprint(int(math.Ceil(retry.Seconds()))))
			fail(c, http.StatusTooManyRequests, "Too many requests. Please slow down and try again shortly.")
			return
		}
		c.Next()
	}
}
