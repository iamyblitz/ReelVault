package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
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

	// Process and reply in the background with a fresh context. The HTTP
	// request context is tied to Telegram's connection and is cancelled as
	// soon as we return 200 OK, so it cannot be used for outbound calls.
	go b.process(update.Message)
	return nil
}

func (b *Bot) process(message *Message) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	text := strings.TrimSpace(message.Text)
	var reply string
	var err error
	if strings.HasPrefix(text, "/") {
		parts := strings.SplitN(text, " ", 2)
		command := parts[0]
		args := ""
		if len(parts) == 2 {
			args = parts[1]
		}
		reply, err = b.service.HandleCommand(ctx, message.From.ID, command, args)
	} else {
		reply, err = b.service.HandleIncomingText(ctx, message.From.ID, text)
	}
	if err != nil {
		reply = "Ошибка: " + err.Error()
	}
	if err := b.SendMessage(ctx, message.Chat.ID, reply); err != nil {
		log.Printf("send response: %v", err)
	}
}

func (b *Bot) SendPhoto(ctx context.Context, chatID int64, data []byte, caption string) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	if caption != "" {
		_ = w.WriteField("caption", trimCaption(caption))
	}
	fw, err := w.CreateFormFile("photo", "thumbnail.jpg")
	if err != nil {
		return err
	}
	if _, err := fw.Write(data); err != nil {
		return err
	}
	w.Close()

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendPhoto", b.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("sendPhoto status %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}

// Telegram caption limit is 1024 chars.
func trimCaption(s string) string {
	if len(s) <= 1024 {
		return s
	}
	return s[:1021] + "..."
}

// Notify implements service.Notifier. In Telegram private chats the chat ID
// equals the user's ID, so a saved telegram_user_id doubles as a chat_id.
func (b *Bot) Notify(ctx context.Context, telegramUserID int64, text string) error {
	return b.SendMessage(ctx, telegramUserID, text)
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
