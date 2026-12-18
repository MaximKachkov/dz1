package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"users-api/internal/core/config"
	"users-api/internal/core/password"
	"users-api/internal/core/repository/postgres"
	"users-api/internal/core/token"
	"users-api/internal/core/transport/http/middleware"
	"users-api/internal/core/transport/http/server"
	authpostgres "users-api/internal/features/auth/repository/postgres"
	authservice "users-api/internal/features/auth/service"
	"users-api/internal/features/auth/transport/http"
	userspostgres "users-api/internal/features/users/repository/postgres"
	usersservice "users-api/internal/features/users/service"
	usershttp "users-api/internal/features/users/transport/http"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, slog.Default())
	stop()
	if err != nil {
		slog.Error("API stopped with an error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	startup, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	pool, err := pgxpool.New(startup, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("create PostgreSQL pool: %w", err)
	}
	defer pool.Close()
	if err := postgres.Migrate(startup, pool); err != nil {
		return fmt.Errorf("prepare PostgreSQL: %w", err)
	}

	gin.SetMode(gin.ReleaseMode)
	router := newRouter(pool, token.Settings{
		AccessSecret: cfg.AccessSecret, RefreshSecret: cfg.RefreshSecret,
		AccessTTL: cfg.AccessTTL, RefreshTTL: cfg.RefreshTTL,
	}, logger)
	httpServer := server.New(router)
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on HTTP address: %w", err)
	}
	cleanupCtx, stopCleanup := context.WithCancel(ctx)
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		cleanExpiredSessions(cleanupCtx, logger, sessionCleanupInterval, authpostgres.NewStore(pool).DeleteExpiredSessions)
	}()
	defer func() {
		stopCleanup()
		<-cleanupDone
	}()
	logger.Info("API listening", "address", listener.Addr().String())
	return server.Serve(ctx, httpServer, listener)
}

func newRouter(pool *pgxpool.Pool, tokens token.Settings, logger *slog.Logger) *gin.Engine {
	router := server.NewRouter()
	tokenManager := token.NewManager(tokens)
	auth := authservice.NewService(authpostgres.NewStore(pool), tokenManager, password.Hasher{})
	authhttp.RegisterRoutes(router, auth, logger)
	authhttp.RegisterLoginRoute(router, auth, logger)
	authhttp.RegisterRefreshRoute(router, auth, logger)
	authhttp.RegisterLogoutRoute(router, auth, logger)
	userStore := userspostgres.NewStore(pool, authpostgres.DeleteUserSessions)
	users := usersservice.NewService(userStore)
	requireAccess := middleware.RequireAccess(tokenManager.VerifyAccessToken)
	usershttp.RegisterRoutes(router, users, requireAccess, logger)
	usershttp.RegisterUpdateProfileRoute(router, users, requireAccess, logger)
	usershttp.RegisterDeleteProfileRoute(router, users, requireAccess, logger)
	usershttp.RegisterSearchRoute(router, usersservice.NewSearchService(userStore), requireAccess, logger)
	return router
}
