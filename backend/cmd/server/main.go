package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pulsepoll/backend/internal/auth"
	"github.com/pulsepoll/backend/internal/cache"
	"github.com/pulsepoll/backend/internal/config"
	"github.com/pulsepoll/backend/internal/httpapi"
	"github.com/pulsepoll/backend/internal/polls"
	"github.com/pulsepoll/backend/internal/realtime"
	"github.com/pulsepoll/backend/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// ctx is cancelled on SIGINT/SIGTERM. It is also every request's parent
	// context, so open SSE streams end promptly during shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	st, err := store.Connect(startCtx, cfg.MongoURI, cfg.MongoDB)
	if err != nil {
		return err
	}
	defer st.Close(context.Background())

	rdb, err := cache.Connect(startCtx, cfg.RedisURL)
	if err != nil {
		return err
	}
	defer rdb.Close()

	hub := realtime.NewHub(rdb, log)
	go func() {
		for ctx.Err() == nil {
			if err := hub.Run(ctx); err != nil {
				log.Error("realtime hub", "err", err)
				time.Sleep(time.Second)
			}
		}
	}()

	router, err := httpapi.NewRouter(httpapi.Deps{
		Config:  cfg,
		Log:     log,
		Store:   st,
		Redis:   rdb,
		Polls:   polls.NewService(st, cache.NewTally(rdb), hub, log),
		Hub:     hub,
		Tokens:  auth.NewTokens(cfg.JWTSecret, 7*24*time.Hour),
		Limiter: cache.NewLimiter(rdb),
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: it would cut off long-lived SSE streams.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "env", cfg.Env, "static", cfg.StaticDir != "")
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutCtx, cancelShut := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShut()
	return srv.Shutdown(shutCtx)
}
