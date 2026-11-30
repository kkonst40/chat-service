package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kkonst40/chat-service/internal/api"
	"github.com/kkonst40/chat-service/internal/api/handler"
	chathandler "github.com/kkonst40/chat-service/internal/api/handler/chat"
	messagehandler "github.com/kkonst40/chat-service/internal/api/handler/message"
	userhandler "github.com/kkonst40/chat-service/internal/api/handler/user"
	wshandler "github.com/kkonst40/chat-service/internal/api/handler/ws"
	"github.com/kkonst40/chat-service/internal/api/limit/conntracker"
	"github.com/kkonst40/chat-service/internal/api/limit/ratelimiter"
	"github.com/kkonst40/chat-service/internal/config"
	pb "github.com/kkonst40/chat-service/internal/gen/user"
	"github.com/kkonst40/chat-service/internal/hub"
	"github.com/kkonst40/chat-service/internal/repository/postgres"
	"github.com/kkonst40/chat-service/internal/service/auth"
	"github.com/kkonst40/chat-service/internal/service/cache"
	chatservice "github.com/kkonst40/chat-service/internal/service/chat"
	"github.com/kkonst40/chat-service/internal/service/dispatcher"
	"github.com/kkonst40/chat-service/internal/service/eventbus"
	"github.com/kkonst40/chat-service/internal/service/integration/sso"
	messageservice "github.com/kkonst40/chat-service/internal/service/message"
	userservice "github.com/kkonst40/chat-service/internal/service/user"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type App struct {
	server        *http.Server
	eventConsumer *eventbus.Consumer
	consumerDone  chan struct{}
	wsHub         *hub.Hub
	rateLimiter   *ratelimiter.IPRateLimiter
	redisClient   *redis.Client
	grpcConn      *grpc.ClientConn
	db            *pgxpool.Pool
}

func New(cfg *config.Config) (*App, error) {
	db, err := SetupDB(cfg.DB.User, cfg.DB.Password, cfg.DB.Host, cfg.DB.Port, cfg.DB.DBName)
	if err != nil {
		return nil, err
	}
	slog.Info("Successful connection to the database")

	redisClient, err := SetupRedis(cfg.Redis.Host, cfg.Redis.Port, cfg.Redis.Password, cfg.Redis.DB)
	if err != nil {
		return nil, err
	}
	slog.Info("Successful connection to the Redis")

	var (
		userRepo    = postgres.NewUserRepository(db)
		chatRepo    = postgres.NewChatRepository(db)
		messageRepo = postgres.NewMessageRepository(db)
	)

	slog.Info("Repositories are initialized")

	conn, err := grpc.NewClient(
		cfg.SSOAddress,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, err
	}

	var (
		userLoginCache = cache.NewRedisUserLoginCache(redisClient, time.Duration(cfg.LoginCacheTTLHours)*time.Hour)
		ssoClient      = sso.NewClient(pb.NewUserServiceClient(conn))
		wsHub          = hub.NewHub()
		dispatcher     = dispatcher.New(wsHub, userRepo)
		tokenValidator = auth.NewTokenValidator(cfg)
		rateLimiter    = ratelimiter.New(cfg)
		connTracker    = conntracker.New(cfg.WSConnsPerIP)
	)

	eventConsumer := eventbus.NewConsumer(cfg, userLoginCache)

	var (
		userService    = userservice.New(userRepo, chatRepo, dispatcher, ssoClient, userLoginCache)
		chatService    = chatservice.New(chatRepo, userService, dispatcher)
		messageService = messageservice.New(messageRepo, chatService, userService, dispatcher, 4096)
	)
	slog.Info("Services are initialized")

	var (
		validator      = handler.NewValidator()
		userHandler    = userhandler.New(userService, validator)
		chatHandler    = chathandler.New(chatService, validator)
		messageHandler = messagehandler.New(messageService, validator)
		wsHandler      = wshandler.New(wsHub, connTracker)
	)
	slog.Info("Handlers are initialized")

	router := api.NewRouter(
		chatHandler,
		userHandler,
		messageHandler,
		wsHandler,
		tokenValidator,
		rateLimiter,
		cfg,
	)

	server := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	slog.Info("HTTP server is initialized")

	return &App{
		server:        server,
		eventConsumer: eventConsumer,
		consumerDone:  make(chan struct{}),
		wsHub:         wsHub,
		rateLimiter:   rateLimiter,
		redisClient:   redisClient,
		grpcConn:      conn,
		db:            db,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	go func() {
		defer close(a.consumerDone)
		a.eventConsumer.Run(ctx)
	}()

	if err := a.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("HTTP serve error: %w", err)
	}

	return nil
}

func (a *App) Shutdown(ctx context.Context) {
	if err := a.server.Shutdown(ctx); err != nil {
		slog.Error("server_shutdown_failed", "error", err)
	}

	if err := a.wsHub.Shutdown(ctx); err != nil {
		slog.Error("websocket_shutdown_failed", "error", err)
	}

	select {
	case <-a.consumerDone:
	case <-ctx.Done():
		slog.Error("event_consumer_shutdown_failed", "error", ctx.Err())
	}

	a.rateLimiter.Stop()

	if err := a.redisClient.Close(); err != nil {
		slog.Error("redis_close_failed", "error", err)
	}

	if err := a.grpcConn.Close(); err != nil {
		slog.Error("grpc_connection_close_failed", "error", err)
	}

	a.db.Close()
}

func SetupDB(user, pwd, host, port, dbName string) (*pgxpool.Pool, error) {
	dbUrl := fmt.Sprintf("postgres://%s:%s@%s:%s/%s",
		user, pwd, host, port, dbName)

	poolCfg, err := pgxpool.ParseConfig(dbUrl)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", sanitizeConnectionError(err, pwd))
	}

	poolCfg.MaxConns = 25
	poolCfg.MinConns = 5
	poolCfg.MaxConnLifetime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(context.Background(), poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create database client: %w", sanitizeConnectionError(err, pwd))
	}

	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		return nil, fmt.Errorf(
			"connect to database %s:%s/%s: %w",
			host,
			port,
			dbName,
			sanitizeConnectionError(err, pwd),
		)
	}

	return pool, nil
}

func SetupRedis(host, port, password string, db int) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%s", host, port),
		Password: password,
		DB:       db,
	})
	if err := client.Ping(context.Background()).Err(); err != nil {
		return nil, fmt.Errorf(
			"connect to redis %s:%s: %w",
			host,
			port,
			sanitizeConnectionError(err, password),
		)
	}

	return client, nil
}

func sanitizeConnectionError(err error, secret string) error {
	if err == nil {
		return nil
	}

	message := err.Error()
	for _, secretVariant := range secretVariants(secret) {
		message = strings.ReplaceAll(message, secretVariant, "[REDACTED]")
	}

	return errors.New(message)
}

func secretVariants(secret string) []string {
	if secret == "" {
		return nil
	}

	variants := []string{
		secret,
		url.QueryEscape(secret),
		url.PathEscape(secret),
	}

	unique := make([]string, 0, len(variants))
	seen := make(map[string]struct{}, len(variants))
	for _, variant := range variants {
		if variant == "" {
			continue
		}
		if _, ok := seen[variant]; ok {
			continue
		}
		seen[variant] = struct{}{}
		unique = append(unique, variant)
	}

	return unique
}
