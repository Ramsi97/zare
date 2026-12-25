// Package telegram holds the small subset of the Bot API that Zare uses.
package telegram

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Update is an incoming Bot API update. Only the fields Zare reads are decoded.
type Update struct {
	UpdateID          int64              `json:"update_id"`
	ChannelPost       *Message           `json:"channel_post,omitempty"`
	EditedChannelPost *Message           `json:"edited_channel_post,omitempty"`
	MyChatMember      *ChatMemberUpdated `json:"my_chat_member,omitempty"`
	Message           *Message           `json:"message,omitempty"`        // private messages to the bot
	CallbackQuery     *CallbackQuery     `json:"callback_query,omitempty"` // button presses
}

// CallbackQuery is a press on an inline button.
type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message,omitempty"`
	Data    string   `json:"data,omitempty"`
}

// InlineKeyboard is a grid of buttons under a message.
type InlineKeyboard struct {
	Rows [][]Button `json:"inline_keyboard"`
}

type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data,omitempty"` // at most 64 bytes
	URL  string `json:"url,omitempty"`
}

type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from,omitempty"`
	Date      int64  `json:"date"`
	EditDate  int64  `json:"edit_date,omitempty"`
	Chat      Chat   `json:"chat"`
	Text      string `json:"text,omitempty"`
	Caption   string `json:"caption,omitempty"`
}

// Body returns the message text, or the media caption when there is no text.
func (m *Message) Body() string {
	if m.Text != "" {
		return m.Text
	}
	return m.Caption
}

func (m *Message) PostedAt() time.Time { return time.Unix(m.Date, 0).UTC() }

func (m *Message) EditedAt() time.Time {
	if m.EditDate == 0 {
		return m.PostedAt()
	}
	return time.Unix(m.EditDate, 0).UTC()
}

type Chat struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"` // "channel", "supergroup", "group", "private"
	Title    string `json:"title,omitempty"`
	Username string `json:"username,omitempty"`
}

type ChatMemberUpdated struct {
	Chat          Chat       `json:"chat"`
	From          User       `json:"from"`
	Date          int64      `json:"date"`
	OldChatMember ChatMember `json:"old_chat_member"`
	NewChatMember ChatMember `json:"new_chat_member"`
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	Username  string `json:"username,omitempty"`
}

type ChatMember struct {
	Status string `json:"status"` // creator, administrator, member, restricted, left, kicked
}

// IsPresent reports whether a member with this status is in the chat.
func (c ChatMember) IsPresent() bool {
	switch c.Status {
	case "creator", "administrator", "member", "restricted":
		return true
	}
	return false
}

// PostLink returns the t.me link to a channel message. Public channels use
// their username; private channels use the internal /c/ form, which only
// works for members.
func PostLink(channelID int64, username string, messageID int64) string {
	if username != "" {
		return fmt.Sprintf("https://t.me/%s/%d", username, messageID)
	}
	// Channel IDs are -100XXXXXXXXXX; the /c/ link uses XXXXXXXXXX.
	internal := strings.TrimPrefix(strconv.FormatInt(channelID, 10), "-100")
	return fmt.Sprintf("https://t.me/c/%s/%d", internal, messageID)
}
