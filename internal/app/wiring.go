package app

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/kkonst40/chat-service/internal/adapter/sso"
	"github.com/kkonst40/chat-service/internal/api"
	"github.com/kkonst40/chat-service/internal/api/handler"
	chathandler "github.com/kkonst40/chat-service/internal/api/handler/chat"
	chatuserhandler "github.com/kkonst40/chat-service/internal/api/handler/chatuser"
	messagehandler "github.com/kkonst40/chat-service/internal/api/handler/message"
	wshandler "github.com/kkonst40/chat-service/internal/api/handler/ws"
	wstickethandler "github.com/kkonst40/chat-service/internal/api/handler/wsticket"
	"github.com/kkonst40/chat-service/internal/api/limit/conntracker"
	"github.com/kkonst40/chat-service/internal/api/limit/ratelimiter"
	"github.com/kkonst40/chat-service/internal/config"
	pb "github.com/kkonst40/chat-service/internal/gen/user"
	"github.com/kkonst40/chat-service/internal/hub"
	chatrepo "github.com/kkonst40/chat-service/internal/repository/chat"
	chatuserrepo "github.com/kkonst40/chat-service/internal/repository/chatuser"
	messagerepo "github.com/kkonst40/chat-service/internal/repository/message"
	"github.com/kkonst40/chat-service/internal/service/auth"
	"github.com/kkonst40/chat-service/internal/service/cache"
	chatservice "github.com/kkonst40/chat-service/internal/service/chat"
	chatuserservice "github.com/kkonst40/chat-service/internal/service/chatuser"
	"github.com/kkonst40/chat-service/internal/service/dispatcher"
	"github.com/kkonst40/chat-service/internal/service/eventbus"
	messageservice "github.com/kkonst40/chat-service/internal/service/message"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func New(cfg *config.Config) (*App, error) {
	db, err := SetupDB(cfg.DB.User, cfg.DB.Password, cfg.DB.Host, cfg.DB.Port, cfg.DB.DBName)
	if err != nil {
		return nil, err
	}
	slog.Info("database_connected")

	redisClient, err := SetupRedis(cfg.Redis.Host, cfg.Redis.Port, cfg.Redis.Password, cfg.Redis.DB)
	if err != nil {
		return nil, err
	}
	slog.Info("redis_connected")

	var (
		chatUserRepo = chatuserrepo.New(db)
		chatRepo     = chatrepo.New(db)
		messageRepo  = messagerepo.New(db)
	)

	slog.Info("repositories_initialized")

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
		dispatcher     = dispatcher.New(wsHub, chatUserRepo)
		tokenValidator = auth.NewTokenValidator(cfg)
		ticketStore    = auth.NewTicketStore(redisClient, time.Duration(cfg.WSTicketTTLSeconds)*time.Second)
		rateLimiter    = ratelimiter.New(cfg)
		connTracker    = conntracker.New(cfg.WSConnsPerIP)
	)

	eventConsumer := eventbus.NewConsumer(cfg, userLoginCache)

	var (
		chatUserService = chatuserservice.New(chatUserRepo, chatRepo, dispatcher, ssoClient, userLoginCache)
		chatService     = chatservice.New(chatRepo, chatUserService, dispatcher)
		messageService  = messageservice.New(messageRepo, chatService, chatUserService, dispatcher, 4096)
	)
	slog.Info("services_initialized")

	var (
		validator       = handler.NewValidatorWithMaxBodyBytes(cfg.MaxRequestBodyBytes)
		chatUserHandler = chatuserhandler.New(chatUserService, validator)
		chatHandler     = chathandler.New(chatService, validator)
		messageHandler  = messagehandler.New(messageService, validator)
		wsHandler       = wshandler.New(wsHub, connTracker)
		wsTicketHandler = wstickethandler.New(ticketStore)
	)
	slog.Info("handlers_initialized")

	router := api.NewRouter(
		chatHandler,
		chatUserHandler,
		messageHandler,
		wsHandler,
		wsTicketHandler,
		tokenValidator,
		ticketStore,
		rateLimiter,
		cfg,
	)

	server := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	slog.Info("http_server_initialized")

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
