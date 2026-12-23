package room

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"sort"
	"time"
)

const (
	DefaultPresenceTimeout = 30 * time.Second
	MinPresenceTimeout     = 5 * time.Second
	MaxPresenceTimeout     = 5 * time.Minute

	KickInactive = "inactive"
)

var (
	ErrNotHost         = errors.New("only the meeting host can start a presence check")
	ErrCheckInProgress = errors.New("a presence check is already running")
	ErrBadTimeout      = errors.New("timeoutSec must be between 5 and 300")
	ErrRoomClosed      = errors.New("room is closed")
)

type Presence struct {
	join    chan *Client
	leave   chan *Client
	start   chan startReq
	confirm chan confirmReq
	stop    chan struct{}
	done    chan struct{}
	clients map[*Client]struct{}
	check   *presenceCheck
}

type presenceCheck struct {
	id      string
	total   int
	pending map[*Client]struct{}
}

type startReq struct {
	from    *Client
	timeout time.Duration
	reply   chan error
}

type confirmReq struct {
	from *Client
	id   string
}

func NewPresence() *Presence {
	return &Presence{
		join:    make(chan *Client),
		leave:   make(chan *Client),
		start:   make(chan startReq),
		confirm: make(chan confirmReq, 16),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
		clients: make(map[*Client]struct{}),
	}
}

func (p *Presence) Run() {
	defer close(p.done)

	var timer *time.Timer
	var timeoutC <-chan time.Time
	endCheck := func() {
		if timer != nil {
			timer.Stop()
		}
		timer, timeoutC, p.check = nil, nil, nil
	}

	for {
		select {
		case c := <-p.join:
			p.clients[c] = struct{}{}
			p.broadcastParticipants()

		case c := <-p.leave:
			delete(p.clients, c)
			if p.check != nil {
				delete(p.check.pending, c)
				if len(p.check.pending) == 0 {
					endCheck()
				}
			}
			p.broadcastParticipants()

		case req := <-p.start:
			if !req.from.Host {
				req.reply <- ErrNotHost
				continue
			}
			if p.check != nil {
				req.reply <- ErrCheckInProgress
				continue
			}
			chk := &presenceCheck{id: newCheckID(), pending: make(map[*Client]struct{})}
			for c := range p.clients {
				if !c.Host {
					chk.pending[c] = struct{}{}
				}
			}
			chk.total = len(chk.pending)

			expires := time.Now().Add(req.timeout)
			data := MarshalEvent(Event{
				Type:       EventPresenceCheck,
				CheckID:    chk.id,
				TimeoutSec: int(req.timeout / time.Second),
				ExpiresAt:  &expires,
			})
			for c := range p.clients {
				c.TrySend(data)
			}
			if chk.total > 0 {
				p.check = chk
				timer = time.NewTimer(req.timeout)
				timeoutC = timer.C
			}
			req.reply <- nil

		case req := <-p.confirm:
			if p.check == nil || p.check.id != req.id {
				continue
			}

			for c := range p.check.pending {
				if c.Author.ID == req.from.Author.ID {
					delete(p.check.pending, c)
				}
			}
			if len(p.check.pending) == 0 {
				endCheck()
			}

		case <-timeoutC:
			log.Printf("presence check %s: %d of %d did not confirm, disconnecting",
				p.check.id, len(p.check.pending), p.check.total)
			for c := range p.check.pending {
				c.Kick(KickInactive)
			}
			endCheck()

		case <-p.stop:
			endCheck()
			return
		}
	}
}

func (p *Presence) participants() []Participant {
	byID := make(map[string]*Participant, len(p.clients))
	for c := range p.clients {
		pt := byID[c.Author.ID]
		if pt == nil {
			pt = &Participant{ID: c.Author.ID, DisplayName: c.Author.DisplayName, Role: c.Author.Role, Guest: c.Author.Guest}
			byID[c.Author.ID] = pt
		}
		if c.Host {
			pt.IsHost = true
		}
		if c.CanShareScreen() {
			pt.CanShareScreen = true
		}
	}
	out := make([]Participant, 0, len(byID))
	for _, pt := range byID {
		out = append(out, *pt)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsHost != out[j].IsHost {
			return out[i].IsHost
		}
		if out[i].DisplayName != out[j].DisplayName {
			return out[i].DisplayName < out[j].DisplayName
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (p *Presence) broadcastParticipants() {
	data := MarshalEvent(Event{Type: EventParticipants, Participants: p.participants()})
	for c := range p.clients {
		c.TrySend(data)
	}
}

func (p *Presence) Register(c *Client) {
	select {
	case p.join <- c:
	case <-p.done:
	}
}

func (p *Presence) Unregister(c *Client) {
	select {
	case p.leave <- c:
	case <-p.done:
	}
}

func (p *Presence) Start(c *Client, timeout time.Duration) error {
	req := startReq{from: c, timeout: timeout, reply: make(chan error, 1)}
	select {
	case p.start <- req:
	case <-p.done:
		return ErrRoomClosed
	}
	select {
	case err := <-req.reply:
		return err
	case <-p.done:
		return ErrRoomClosed
	}
}

func (p *Presence) Confirm(c *Client, checkID string) {
	select {
	case p.confirm <- confirmReq{from: c, id: checkID}:
	case <-p.done:
	}
}

func (p *Presence) Stop() {
	select {
	case p.stop <- struct{}{}:
	case <-p.done:
	}
	<-p.done
}

func newCheckID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
