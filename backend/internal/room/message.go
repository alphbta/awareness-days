package room

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

type Channel string

const (
	ChannelChat      Channel = "chat"
	ChannelQuestions Channel = "questions"
)

var Channels = []Channel{ChannelChat, ChannelQuestions}

func (c Channel) Valid() bool { return c == ChannelChat || c == ChannelQuestions }

const MaxTextLen = 2000

var (
	ErrUnknownChannel = errors.New("unknown channel (use \"chat\" or \"questions\")")
	ErrEmptyText      = errors.New("text is empty")
	ErrTextTooLong    = errors.New("text is too long (max 2000 chars)")
	ErrRateLimited    = errors.New("too many messages, slow down")
	ErrUnknownType    = errors.New("unknown message type")
)

type Author struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	Guest       bool   `json:"guest,omitempty"`
}

type Message struct {
	ID        string    `json:"id"`
	Channel   Channel   `json:"channel"`
	Author    Author    `json:"author"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

const (
	IncomingMessage         = "message"
	IncomingPresenceCheck   = "presence_check"
	IncomingPresenceConfirm = "presence_confirm"
)

type Incoming struct {
	Type       string  `json:"type,omitempty"`
	Channel    Channel `json:"channel"`
	Text       string  `json:"text"`
	CheckID    string  `json:"checkId,omitempty"`
	TimeoutSec int     `json:"timeoutSec,omitempty"`
}

func (in *Incoming) Validate() error {
	if !in.Channel.Valid() {
		return ErrUnknownChannel
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		return ErrEmptyText
	}
	if utf8.RuneCountInString(in.Text) > MaxTextLen {
		return ErrTextTooLong
	}
	return nil
}

const (
	EventHistory = "history"
	EventMessage = "message"
	EventError   = "error"

	EventPresenceCheck = "presence_check"
	EventParticipants  = "participants"
)

type Participant struct {
	ID             string `json:"id"`
	DisplayName    string `json:"displayName"`
	Role           string `json:"role"`
	IsHost         bool   `json:"isHost"`
	CanShareScreen bool   `json:"canShareScreen"`
	Guest          bool   `json:"guest,omitempty"`
}

type Event struct {
	Type     string    `json:"type"`
	Channel  Channel   `json:"channel,omitempty"`
	Message  *Message  `json:"message,omitempty"`
	Messages []Message `json:"messages,omitempty"`
	Error    string    `json:"error,omitempty"`

	CheckID    string     `json:"checkId,omitempty"`
	TimeoutSec int        `json:"timeoutSec,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`

	Participants []Participant `json:"participants,omitempty"`
}
