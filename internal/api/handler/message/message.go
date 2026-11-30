package message

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/api/dto"
	"github.com/kkonst40/chat-service/internal/api/handler"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/service/auth"
)

type Handler struct {
	messageService MessageService
	validate       *validator.Validate
}

type MessageService interface {
	GetChatMessages(ctx context.Context, chatID uuid.UUID, from uuid.UUID, count int64, requesterID uuid.UUID) ([]model.Message, error)
	CreateMessage(ctx context.Context, userID uuid.UUID, chatID uuid.UUID, text string, replyToMessageID *uuid.UUID) (*model.Message, error)
	ForwardMessage(ctx context.Context, requesterID, targetChatID, sourceMessageID uuid.UUID) (*model.Message, error)
	UpdateMessage(ctx context.Context, msgID uuid.UUID, text string, requesterID uuid.UUID) error
	DeleteMessage(ctx context.Context, msgID uuid.UUID, requesterID uuid.UUID) error
}

func New(newMessageService MessageService, validate *validator.Validate) *Handler {
	return &Handler{
		messageService: newMessageService,
		validate:       validate,
	}
}

var defaultFrom = uuid.Nil

const (
	defaultCount int64 = 20
	maxCount     int64 = 100
)

func (h *Handler) GetChatMessages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requesterID := auth.GetUserID(ctx)

	var (
		from  uuid.UUID
		count int64
	)

	chatID, err := uuid.Parse(r.PathValue("chatId"))
	if err != nil {
		handler.WriteError(ctx, w, fmt.Errorf("%w: chat ID format", errs.ErrInvalidRequest))
		return
	}

	from, err = uuid.Parse(r.URL.Query().Get("from"))
	if err != nil {
		from = defaultFrom
	}

	count, err = strconv.ParseInt(r.URL.Query().Get("count"), 10, 64)
	if err != nil {
		count = defaultCount
	}

	if count > maxCount {
		count = maxCount
	}

	messages, err := h.messageService.GetChatMessages(ctx, chatID, from, count, requesterID)
	if err != nil {
		handler.WriteError(ctx, w, err)
		return
	}

	slog.DebugContext(ctx, "chat messages retrieved", "chatID", chatID)

	resp := dto.GetMessagesResponse{
		Messages: make([]dto.GetMessageResponse, 0, len(messages)),
	}

	for _, message := range messages {
		var replyTo *dto.ReplyToMessageResponse
		if message.ReplyTo != nil {
			replyTo = &dto.ReplyToMessageResponse{
				ID:       message.ReplyTo.ID,
				UserID:   message.ReplyTo.UserID,
				UserName: message.ReplyTo.UserName,
				Text:     message.ReplyTo.Text,
			}
		}

		var forwardedFrom *dto.ForwardedFromResponse
		if message.ForwardedFrom != nil {
			forwardedFrom = &dto.ForwardedFromResponse{
				UserID:   message.ForwardedFrom.UserID,
				UserName: message.ForwardedFrom.UserName,
			}
		}

		resp.Messages = append(resp.Messages, dto.GetMessageResponse{
			ID:            message.ID,
			UserID:        message.UserID,
			UserName:      message.UserName,
			ChatID:        message.ChatID,
			Text:          message.Text,
			CreatedAt:     message.CreatedAt,
			ReplyTo:       replyTo,
			ForwardedFrom: forwardedFrom,
		})
	}

	handler.WriteJSON(ctx, w, http.StatusOK, resp)
}

func (h *Handler) CreateMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requesterID := auth.GetUserID(ctx)

	chatID, err := uuid.Parse(r.PathValue("chatId"))
	if err != nil {
		handler.WriteError(ctx, w, fmt.Errorf("%w: chat ID format", errs.ErrInvalidRequest))
		return
	}

	var req dto.CreateMessageRequest
	if err := handler.BindJSON(r, &req, h.validate); err != nil {
		handler.WriteError(ctx, w, handler.HandleValidationErr(err))
		return
	}

	if _, err := h.messageService.CreateMessage(ctx, requesterID, chatID, req.Text, req.ReplyToMessageID); err != nil {
		handler.WriteError(ctx, w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ForwardMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requesterID := auth.GetUserID(ctx)

	chatID, err := uuid.Parse(r.PathValue("chatId"))
	if err != nil {
		handler.WriteError(ctx, w, fmt.Errorf("%w: chat ID format", errs.ErrInvalidRequest))
		return
	}

	var req dto.ForwardMessageRequest
	if err := handler.BindJSON(r, &req, h.validate); err != nil {
		handler.WriteError(ctx, w, handler.HandleValidationErr(err))
		return
	}
	if req.MessageID == nil {
		handler.WriteError(ctx, w, fmt.Errorf("%w: message ID is required", errs.ErrInvalidRequest))
		return
	}

	if _, err := h.messageService.ForwardMessage(ctx, requesterID, chatID, *req.MessageID); err != nil {
		handler.WriteError(ctx, w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) UpdateMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requesterID := auth.GetUserID(ctx)

	msgID, err := uuid.Parse(r.PathValue("msgId"))
	if err != nil {
		handler.WriteError(ctx, w, fmt.Errorf("%w: message ID format", errs.ErrInvalidRequest))
		return
	}

	var req dto.UpdateMessageRequest
	if err := handler.BindJSON(r, &req, h.validate); err != nil {
		handler.WriteError(ctx, w, handler.HandleValidationErr(err))
		return
	}

	if err := h.messageService.UpdateMessage(ctx, msgID, req.Text, requesterID); err != nil {
		handler.WriteError(ctx, w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requesterID := auth.GetUserID(ctx)

	msgID, err := uuid.Parse(r.PathValue("msgId"))
	if err != nil {
		handler.WriteError(ctx, w, fmt.Errorf("%w: message ID format", errs.ErrInvalidRequest))
		return
	}

	if err := h.messageService.DeleteMessage(ctx, msgID, requesterID); err != nil {
		handler.WriteError(ctx, w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
