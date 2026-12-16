package recording

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/livekit/protocol/livekit"
)

var (
	ErrAlreadyRecording = errors.New("recording already started")
	ErrNotRecording     = errors.New("recording is not active")
)

type EgressAPI interface {
	StartRoomCompositeEgress(ctx context.Context, req *livekit.RoomCompositeEgressRequest) (*livekit.EgressInfo, error)
	StopEgress(ctx context.Context, req *livekit.StopEgressRequest) (*livekit.EgressInfo, error)
	ListEgress(ctx context.Context, req *livekit.ListEgressRequest) (*livekit.ListEgressResponse, error)
}

type S3 struct {
	AccessKey, Secret, Endpoint, Bucket, Region string
}

type Result struct {
	MeetingID string
	Key       string
	StartedAt time.Time
	EndedAt   time.Time
}

type active struct {
	egressID string
	key      string
}

type Recorder struct {
	egress     EgressAPI
	s3         S3
	onFinished func(Result)
	poll       time.Duration
	maxWait    time.Duration

	mu     sync.Mutex
	active map[string]active
}

func New(egress EgressAPI, s3 S3, onFinished func(Result)) *Recorder {
	if s3.Region == "" {
		s3.Region = "us-east-1"
	}
	return &Recorder{
		egress: egress, s3: s3, onFinished: onFinished,
		poll: 5 * time.Second, maxWait: 6 * time.Hour,
		active: map[string]active{},
	}
}

func (r *Recorder) Active(meetingID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.active[meetingID]
	return ok
}

func (r *Recorder) Start(ctx context.Context, meetingID, roomName string) (string, error) {
	r.mu.Lock()
	if _, ok := r.active[meetingID]; ok {
		r.mu.Unlock()
		return "", ErrAlreadyRecording
	}
	r.active[meetingID] = active{}
	r.mu.Unlock()

	key := fmt.Sprintf("%s/%s.mp4", meetingID, time.Now().UTC().Format("2006-01-02_15-04-05"))
	info, err := r.egress.StartRoomCompositeEgress(ctx, &livekit.RoomCompositeEgressRequest{
		RoomName: roomName,
		Layout:   "grid",
		Output: &livekit.RoomCompositeEgressRequest_File{
			File: &livekit.EncodedFileOutput{
				FileType:        livekit.EncodedFileType_MP4,
				Filepath:        key,
				DisableManifest: true,
				Output: &livekit.EncodedFileOutput_S3{
					S3: &livekit.S3Upload{
						AccessKey:      r.s3.AccessKey,
						Secret:         r.s3.Secret,
						Endpoint:       r.s3.Endpoint,
						Bucket:         r.s3.Bucket,
						Region:         r.s3.Region,
						ForcePathStyle: true,
					},
				},
			},
		},
	})
	if err != nil {
		r.mu.Lock()
		delete(r.active, meetingID)
		r.mu.Unlock()
		return "", err
	}

	r.mu.Lock()
	r.active[meetingID] = active{egressID: info.EgressId, key: key}
	r.mu.Unlock()
	go r.watch(meetingID, info.EgressId, key)
	return key, nil
}

func (r *Recorder) Stop(ctx context.Context, meetingID string) error {
	r.mu.Lock()
	a, ok := r.active[meetingID]
	r.mu.Unlock()
	if !ok || a.egressID == "" {
		return ErrNotRecording
	}
	_, err := r.egress.StopEgress(ctx, &livekit.StopEgressRequest{EgressId: a.egressID})
	return err
}

func (r *Recorder) watch(meetingID, egressID, key string) {
	defer func() {
		r.mu.Lock()
		delete(r.active, meetingID)
		r.mu.Unlock()
	}()

	deadline := time.Now().Add(r.maxWait)
	ticker := time.NewTicker(r.poll)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		<-ticker.C
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		resp, err := r.egress.ListEgress(ctx, &livekit.ListEgressRequest{EgressId: egressID})
		cancel()
		if err != nil || len(resp.GetItems()) == 0 {
			continue
		}
		info := resp.Items[0]
		switch info.Status {
		case livekit.EgressStatus_EGRESS_COMPLETE:
			res := Result{
				MeetingID: meetingID,
				Key:       key,
				StartedAt: time.Unix(0, info.StartedAt),
				EndedAt:   time.Unix(0, info.EndedAt),
			}
			if len(info.FileResults) > 0 {
				if n := strings.TrimLeft(info.FileResults[0].Filename, "/"); n != "" {
					res.Key = n
				}
			}
			if res.StartedAt.Unix() <= 0 {
				res.StartedAt = res.EndedAt
			}
			if r.onFinished != nil {
				r.onFinished(res)
			}
			return
		case livekit.EgressStatus_EGRESS_FAILED, livekit.EgressStatus_EGRESS_ABORTED,
			livekit.EgressStatus_EGRESS_LIMIT_REACHED:
			log.Printf("recording: egress %s for meeting %s ended with %s: %s", egressID, meetingID, info.Status, info.Error)
			return
		}
	}
	log.Printf("recording: gave up waiting for egress %s (meeting %s)", egressID, meetingID)
}
