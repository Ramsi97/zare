package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// AllowedUpdates are the update types Zare asks Telegram to send: channel
// posts from consenting channels, the bot being added or removed, and
// private messages and button presses from students.
var AllowedUpdates = []string{"channel_post", "edited_channel_post", "my_chat_member", "message", "callback_query"}

const DefaultAPIURL = "https://api.telegram.org"

// Client calls Bot API methods.
type Client struct {
	Token   string
	BaseURL string // defaults to https://api.telegram.org; a fake server in tests
	HTTP    *http.Client
}

func NewClient(token string) *Client {
	return &Client{Token: token, BaseURL: DefaultAPIURL, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  *struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// APIError is an error reported by Telegram.
type APIError struct {
	Method      string
	Code        int // e.g. 403 when the user blocked the bot, 429 when sending too fast
	Description string
	RetryAfter  time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
}

// IsBlocked reports whether err means the user blocked the bot or deleted
// their account, so messages to them can stop.
func IsBlocked(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Code == http.StatusForbidden
}

// IsNotModified reports an edit that changed nothing, which is harmless.
func IsNotModified(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Code == http.StatusBadRequest &&
		bytes.Contains([]byte(e.Description), []byte("message is not modified"))
}

// Call invokes a Bot API method with a JSON body and decodes the result into out (if non-nil).
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("%s/bot%s/%s", c.BaseURL, c.Token, method), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// Do not wrap: the URL contains the bot token.
		return fmt.Errorf("telegram %s: request failed", method)
	}
	defer resp.Body.Close()
	var r apiResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return fmt.Errorf("telegram %s: decode response: %w", method, err)
	}
	if !r.OK {
		e := &APIError{Method: method, Code: r.ErrorCode, Description: r.Description}
		if r.Parameters != nil {
			e.RetryAfter = time.Duration(r.Parameters.RetryAfter) * time.Second
		}
		return e
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

// SetWebhook registers url and the secret Telegram must echo in every request.
func (c *Client) SetWebhook(ctx context.Context, url, secret string) error {
	return c.Call(ctx, "setWebhook", map[string]any{
		"url":             url,
		"secret_token":    secret,
		"allowed_updates": AllowedUpdates,
	}, nil)
}

type WebhookInfo struct {
	URL                string   `json:"url"`
	PendingUpdateCount int      `json:"pending_update_count"`
	LastErrorDate      int64    `json:"last_error_date,omitempty"`
	LastErrorMessage   string   `json:"last_error_message,omitempty"`
	AllowedUpdates     []string `json:"allowed_updates,omitempty"`
}

func (c *Client) GetWebhookInfo(ctx context.Context) (WebhookInfo, error) {
	var info WebhookInfo
	err := c.Call(ctx, "getWebhookInfo", struct{}{}, &info)
	return info, err
}

// Messages are sent as HTML with link previews off, so a digest with many
// links stays compact.
func messageParams(text string, kb *InlineKeyboard) map[string]any {
	p := map[string]any{
		"text":                 text,
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if kb != nil {
		p["reply_markup"] = kb
	}
	return p
}

// SendMessage sends HTML text, with optional buttons, to a chat.
func (c *Client) SendMessage(ctx context.Context, chatID int64, text string, kb *InlineKeyboard) error {
	p := messageParams(text, kb)
	p["chat_id"] = chatID
	return c.Call(ctx, "sendMessage", p, nil)
}

// EditMessage replaces the text and buttons of a message the bot sent.
func (c *Client) EditMessage(ctx context.Context, chatID, messageID int64, text string, kb *InlineKeyboard) error {
	p := messageParams(text, kb)
	p["chat_id"] = chatID
	p["message_id"] = messageID
	err := c.Call(ctx, "editMessageText", p, nil)
	if IsNotModified(err) {
		return nil
	}
	return err
}

// AnswerCallback stops the loading spinner on a pressed button.
func (c *Client) AnswerCallback(ctx context.Context, callbackID, text string) error {
	return c.Call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": callbackID, "text": text}, nil)
}

// SetCommands sets the command menu shown in the chat.
func (c *Client) SetCommands(ctx context.Context, cmds []BotCommand) error {
	return c.Call(ctx, "setMyCommands", map[string]any{"commands": cmds}, nil)
}

type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}
