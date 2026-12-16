package room

import (
	"context"
	"time"
)

type Room struct {
	MeetingID string
	Chat      *Hub
	Questions *Hub
	Presence  *Presence
	Video     VideoProvider

	store Store
	refs  int
}

func (r *Room) Hub(ch Channel) *Hub {
	switch ch {
	case ChannelChat:
		return r.Chat
	case ChannelQuestions:
		return r.Questions
	}
	return nil
}

func (r *Room) VideoRoomName() string { return "meeting-" + r.MeetingID }

func (r *Room) Join(c *Client) {
	r.Presence.Register(c)
	r.Chat.Register(c)
	r.Questions.Register(c)
}

func (r *Room) Leave(c *Client) {
	r.Chat.Unregister(c)
	r.Questions.Unregister(c)
	r.Presence.Unregister(c)
}

func (r *Room) Handle(ctx context.Context, c *Client, in Incoming) error {
	switch in.Type {
	case "", IncomingMessage:
		return r.Post(ctx, c, in)
	case IncomingPresenceCheck:
		return r.StartPresenceCheck(c, in.TimeoutSec)
	case IncomingPresenceConfirm:
		r.Presence.Confirm(c, in.CheckID)
		return nil
	default:
		return ErrUnknownType
	}
}

func (r *Room) StartPresenceCheck(c *Client, timeoutSec int) error {
	d := DefaultPresenceTimeout
	if timeoutSec != 0 {
		d = time.Duration(timeoutSec) * time.Second
		if d < MinPresenceTimeout || d > MaxPresenceTimeout {
			return ErrBadTimeout
		}
	}
	return r.Presence.Start(c, d)
}

func (r *Room) Post(ctx context.Context, c *Client, in Incoming) error {
	if err := in.Validate(); err != nil {
		return err
	}
	if !c.Allow() {
		return ErrRateLimited
	}
	saveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	saved, err := r.store.Save(saveCtx, r.MeetingID, Message{
		Channel: in.Channel,
		Author:  c.Author,
		Text:    in.Text,
	})
	if err != nil {
		return err
	}
	r.Hub(in.Channel).Broadcast(saved)
	return nil
}

func (r *Room) stop() {
	r.Presence.Stop()
	r.Chat.Stop()
	r.Questions.Stop()
}
