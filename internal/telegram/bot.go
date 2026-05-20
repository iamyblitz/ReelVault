package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"reelvault/internal/service"
)

type Bot struct {
	token      string
	service    *service.Service
	httpClient *http.Client
}

type Update struct {
	UpdateID int `json:"update_id"`
	Message  *Message `json:"message"`
}

type Message struct {
	MessageID int `json:"message_id"`
	Chat      struct {
		ID int64 `json:"id"`
	} `json:"chat"`
	From struct {
		ID int64 `json:"id"`
	} `json:"from"`
	Text string `json:"text"`
}

func NewBot(token string, service *service.Service) *Bot {
	return &Bot{
		token:      token,
		service:    service,
		httpClient: &http.Client{Timeout: 20 * time.Second},
	}
}

func (b *Bot) HandleWebhook(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	defer r.Body.Close()

	var update Update
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return err
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))

	if update.Message == nil || strings.TrimSpace(update.Message.Text) == "" {
		return nil
	}

	text := strings.TrimSpace(update.Message.Text)
	var reply string
	var err error
	if strings.HasPrefix(text, "/") {
		parts := strings.SplitN(text, " ", 2)
		command := parts[0]
		args := ""
		if len(parts) == 2 {
			args = parts[1]
		}
		reply, err = b.service.HandleCommand(ctx, update.Message.From.ID, command, args)
	} else {
		reply, err = b.service.HandleIncomingText(ctx, update.Message.From.ID, text)
	}
	if err != nil {
		reply = "Error: " + err.Error()
	}
	return b.SendMessage(ctx, update.Message.Chat.ID, reply)
}

func (b *Bot) SendMessage(ctx context.Context, chatID int64, text string) error {
	payload, err := json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    text,
	})
	if err != nil {
		return err
	}
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", b.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("telegram sendMessage status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}
