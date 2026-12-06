package room

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

type Room struct {
	MeetingID string
	Chat      *Hub
	Questions *Hub
	Presence  *Presence
	Video     VideoProvider

	store Store
	refs  int

	mu       sync.Mutex
	egress   *lksdk.EgressClient
	egressID string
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
	if r.Presence != nil {
		r.Presence.Stop()
	}
	r.Chat.Register(c)
	r.Questions.Register(c)
}

func (r *Room) Leave(c *Client) {
	r.Chat.Unregister(c)
	r.Questions.Unregister(c)
	if r.Presence != nil {
		r.Presence.Stop()
	}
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
	if r.Presence != nil {
		r.Presence.Stop()
	}
	r.Chat.Stop()
	r.Questions.Stop()
}

func (r *Room) StartRecording(ctx context.Context, roomName string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.egressID != "" {
		return r.egressID, fmt.Errorf("recording already started")
	}
	req := &livekit.RoomCompositeEgressRequest{
		RoomName: roomName,
		Layout:   "grid",
		Output: &livekit.RoomCompositeEgressRequest_File{
			File: &livekit.EncodedFileOutput{
				FileType:        livekit.EncodedFileType_MP4,
				Filepath:        fmt.Sprintf("/out/%s-%d.mp4", r.MeetingID, time.Now().Unix()),
				DisableManifest: true,
			},
		},
	}
	info, err := r.egress.StartRoomCompositeEgress(ctx, req)
	if err != nil {
		return "", err
	}
	r.egressID = info.EgressId
	return r.egressID, nil
}

func (r *Room) StopRecording(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.egressID == "" {
		return nil
	}

	_, err := r.egress.StopEgress(ctx, &livekit.StopEgressRequest{
		EgressId: r.egressID,
	})
	if err != nil {
		return fmt.Errorf("failed to stop recording: %w", err)
	}

	r.egressID = ""
	return nil
}
