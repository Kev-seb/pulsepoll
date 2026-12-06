// Package httpapi is the Gin HTTP layer: routing, middleware and handlers.
// Handlers only parse, validate and shape responses; logic lives in polls.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/redis/go-redis/v9"

	"github.com/pulsepoll/backend/internal/auth"
	"github.com/pulsepoll/backend/internal/cache"
	"github.com/pulsepoll/backend/internal/config"
	"github.com/pulsepoll/backend/internal/polls"
	"github.com/pulsepoll/backend/internal/realtime"
	"github.com/pulsepoll/backend/internal/store"
)

type API struct {
	cfg     *config.Config
	log     *slog.Logger
	store   *store.Store
	rdb     *redis.Client
	polls   *polls.Service
	hub     *realtime.Hub
	tokens  *auth.Tokens
	limiter *cache.Limiter
}

type Deps struct {
	Config  *config.Config
	Log     *slog.Logger
	Store   *store.Store
	Redis   *redis.Client
	Polls   *polls.Service
	Hub     *realtime.Hub
	Tokens  *auth.Tokens
	Limiter *cache.Limiter
}

func NewRouter(d Deps) (*gin.Engine, error) {
	a := &API{
		cfg: d.Config, log: d.Log, store: d.Store, rdb: d.Redis, polls: d.Polls,
		hub: d.Hub, tokens: d.Tokens, limiter: d.Limiter,
	}

	if a.cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}
	// Reject JSON with fields we don't expect instead of silently ignoring them.
	binding.EnableDecoderDisallowUnknownFields = true

	r := gin.New()
	if err := r.SetTrustedProxies(a.cfg.TrustedProxies); err != nil {
		return nil, err
	}
	r.Use(gin.Recovery(), requestLogger(a.log), securityHeaders())

	api := r.Group("/api", limitBody(32<<10), requireJSON(), loadSession(a.tokens))
	api.GET("/health", a.health)

	authLimit := rateLimit(a.limiter, a.log, "auth", 10, time.Minute)
	ag := api.Group("/auth")
	ag.POST("/signup", authLimit, a.signup)
	ag.POST("/login", authLimit, a.login)
	ag.POST("/logout", a.logout)
	ag.GET("/me", requireAuth(), a.me)

	api.GET("/me/polls", requireAuth(), a.myPolls)
	api.POST("/polls", requireAuth(), rateLimit(a.limiter, a.log, "create", 20, time.Minute), a.createPoll)

	pg := api.Group("/polls/:id", ensureVoter(a.cfg.CookieSecure))
	pg.GET("", a.getPoll)
	pg.GET("/stream", rateLimit(a.limiter, a.log, "stream", 120, time.Minute), a.stream)
	pg.POST("/vote", rateLimit(a.limiter, a.log, "vote", 30, time.Minute), a.vote)
	pg.PATCH("", requireAuth(), a.setStatus)
	pg.DELETE("", requireAuth(), a.deletePoll)

	if a.cfg.StaticDir != "" {
		a.serveFrontend(r, a.cfg.StaticDir)
	} else {
		r.NoRoute(func(c *gin.Context) { fail(c, http.StatusNotFound, "Not found") })
	}
	return r, nil
}

func (a *API) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	status := gin.H{"mongo": "ok", "redis": "ok", "streams": a.hub.LocalSubscribers()}
	code := http.StatusOK
	if err := a.store.Ping(ctx); err != nil {
		status["mongo"], code = "down", http.StatusServiceUnavailable
	}
	if err := a.rdb.Ping(ctx).Err(); err != nil {
		status["redis"], code = "down", http.StatusServiceUnavailable
	}
	c.JSON(code, status)
}

// serveFrontend serves the built React app from the same origin as the API.
// One origin means no CORS, and cookies work everywhere, Safari included.
func (a *API) serveFrontend(r *gin.Engine, dir string) {
	index := filepath.Join(dir, "index.html")
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/api" {
			fail(c, http.StatusNotFound, "Not found")
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			fail(c, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		// path.Clean on a rooted path can't climb above dir.
		file := filepath.Join(dir, filepath.FromSlash(path.Clean("/"+p)))
		if fi, err := os.Stat(file); err == nil && !fi.IsDir() {
			if strings.HasPrefix(p, "/assets/") {
				// Vite fingerprints these filenames, so they can be cached forever.
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			}
			c.File(file)
			return
		}
		// Client-side route (e.g. /p/abc12345): let React Router handle it.
		c.Header("Cache-Control", "no-cache")
		c.File(index)
	})
}
