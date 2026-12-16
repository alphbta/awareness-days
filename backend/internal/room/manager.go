package room

import (
	"context"
	"sync"
)

type Manager struct {
	store Store
	video VideoProvider
	limit int

	mu    sync.Mutex
	rooms map[string]*Room
}

func NewManager(store Store, video VideoProvider, historyLimit int) *Manager {
	return &Manager{store: store, video: video, limit: historyLimit, rooms: make(map[string]*Room)}
}

func (m *Manager) Acquire(ctx context.Context, meetingID string) (*Room, error) {
	m.mu.Lock()
	if r, ok := m.rooms[meetingID]; ok {
		r.refs++
		m.mu.Unlock()
		return r, nil
	}
	m.mu.Unlock()

	seeds := make(map[Channel][]Message, len(Channels))
	for _, ch := range Channels {
		msgs, err := m.store.Recent(ctx, meetingID, ch, m.limit)
		if err != nil {
			return nil, err
		}
		seeds[ch] = msgs
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.rooms[meetingID]; ok {
		r.refs++
		return r, nil
	}
	r := &Room{
		MeetingID: meetingID,
		Chat:      NewHub(ChannelChat, seeds[ChannelChat], m.limit),
		Questions: NewHub(ChannelQuestions, seeds[ChannelQuestions], m.limit),
		Presence:  NewPresence(),
		Video:     m.video,
		store:     m.store,
		refs:      1,
	}
	go r.Chat.Run()
	go r.Questions.Run()
	go r.Presence.Run()
	m.rooms[meetingID] = r
	return r, nil
}

func (m *Manager) Release(r *Room) {
	m.mu.Lock()
	r.refs--
	last := r.refs == 0
	if last {
		delete(m.rooms, r.MeetingID)
	}
	m.mu.Unlock()
	if last {
		r.stop()
	}
}

func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rooms)
}
