package room

import (
	"backend/internal/schemas"
	"context"
	"fmt"
	"net/url"
	"os"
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

func (r *Room) StartRecording(ctx context.Context, roomName string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.egressID != "" {
		return fmt.Errorf("recording already started")
	}
	req := &livekit.RoomCompositeEgressRequest{
		RoomName: roomName,
		Layout:   "grid",
		Output: &livekit.RoomCompositeEgressRequest_File{
			File: &livekit.EncodedFileOutput{
				FileType:        livekit.EncodedFileType_MP4,
				Filepath:        fmt.Sprintf("recordings/%s-%s.mp4", r.MeetingID, time.Now().Format("2006-01-02_15-04-05")),
				DisableManifest: true,

				Output: &livekit.EncodedFileOutput_S3{
					S3: &livekit.S3Upload{
						AccessKey:      os.Getenv("MINIO_ROOT_USER"),
						Secret:         os.Getenv("MINIO_ROOT_PASSWORD"),
						Endpoint:       os.Getenv("LIVEKIT_MINIO_ENDPOINT"),
						Bucket:         os.Getenv("MINIO_BUCKET"),
						Region:         "us-east-1",
						ForcePathStyle: true,
					},
				},
			},
		},
	}
	info, err := r.egress.StartRoomCompositeEgress(ctx, req)
	if err != nil {
		return err
	}
	r.egressID = info.EgressId
	return nil
}

func (r *Room) StopRecording(ctx context.Context) (schemas.RecordData, error) {
	r.mu.Lock()
	egressID := r.egressID
	r.egressID = ""
	r.mu.Unlock()

	data := schemas.RecordData{}
	if egressID == "" {
		return data, nil
	}

	if _, err := r.egress.StopEgress(ctx, &livekit.StopEgressRequest{EgressId: egressID}); err != nil {
		return data, fmt.Errorf("failed to stop recording: %w", err)
	}

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	timeout := time.After(2 * time.Minute)

	for {
		select {
		case <-ticker.C:
			resp, err := r.egress.ListEgress(ctx, &livekit.ListEgressRequest{EgressId: egressID})
			if err != nil {
				continue
			}
			if len(resp.Items) == 0 {
				continue
			}
			info := resp.Items[0]
			switch info.Status {
			case livekit.EgressStatus_EGRESS_COMPLETE:
				if len(info.FileResults) > 0 {
					u, err := url.Parse(info.FileResults[0].Location)
					if err != nil {
						return data, fmt.Errorf("failed to parse location: %w", err)
					}

					data.Link = fmt.Sprintf("http://%s%s", os.Getenv("MINIO_PUBLIC_ENDPOINT"), u.Path)
					data.StartedAt = time.Unix(0, info.StartedAt)
					data.EndedAt = time.Unix(0, info.EndedAt)
					return data, nil
				}
				return data, fmt.Errorf("egress complete but no file results")
			case livekit.EgressStatus_EGRESS_FAILED, livekit.EgressStatus_EGRESS_ABORTED:
				return data, fmt.Errorf("egress ended with status %s", info.Status)
			}
		case <-timeout:
			return data, fmt.Errorf("timeout waiting for egress to complete")
		case <-ctx.Done():
			return data, ctx.Err()
		}
	}
}
