package room

import (
	"context"
	"sync"

	lksdk "github.com/livekit/server-sdk-go/v2"
)

type Manager struct {
	store Store
	video VideoProvider
	limit int

	mu    sync.Mutex
	rooms map[string]*Room

	egress *lksdk.EgressClient
}

func NewManager(store Store, video VideoProvider, egress *lksdk.EgressClient, historyLimit int) *Manager {
	return &Manager{store: store, video: video, egress: egress, limit: historyLimit, rooms: make(map[string]*Room)}
}
func (m *Manager) Acquire(ctx context.Context, meetingID string) (*Room, error) {
	// Быстрая проверка под мьютексом
	m.mu.Lock()
	if r, ok := m.rooms[meetingID]; ok {
		r.refs++
		m.mu.Unlock()
		return r, nil
	}
	m.mu.Unlock()

	// Запросы к БД без мьютекса
	seeds := make(map[Channel][]Message, len(Channels))
	for _, ch := range Channels {
		msgs, err := m.store.Recent(ctx, meetingID, ch, m.limit)
		if err != nil {
			return nil, err
		}
		seeds[ch] = msgs
	}

	// Повторная проверка и регистрация
	m.mu.Lock()
	if r, ok := m.rooms[meetingID]; ok {
		r.refs++
		m.mu.Unlock()
		return r, nil
	}

	r := &Room{
		MeetingID: meetingID,
		Chat:      NewHub(ChannelChat, seeds[ChannelChat], m.limit),
		Questions: NewHub(ChannelQuestions, seeds[ChannelQuestions], m.limit),
		Video:     m.video,
		egress:    m.egress,
		store:     m.store,
		refs:      1,
	}
	go r.Chat.Run()
	go r.Questions.Run()
	m.rooms[meetingID] = r
	m.mu.Unlock()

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

func (m *Manager) Get(meetingID string) (*Room, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rooms[meetingID]
	return r, ok
}
