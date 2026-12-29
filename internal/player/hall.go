package player

import (
	"math"
	"sync"
	"time"
)

// Beat is what the hall agrees on: where the film is, and whether it stands
// still. The highest number wins; on a tie, the last name in the alphabet.
type Beat struct {
	N      int64
	By     string
	Pos    float64
	Paused bool
}

func (b Beat) beats(o Beat) bool { return b.N > o.N || (b.N == o.N && b.By > o.By) }

type picture interface {
	State() State
	Pause(bool)
	Seek(float64)
}

// Hall keeps one window in step with everybody else's. Anybody may stop,
// start and jump, with the player's own keys; the others follow.
type Hall struct {
	mu   sync.Mutex
	p    picture
	me   string
	send func(Beat)
	now  func() time.Time

	cur   Beat
	at    time.Time // when cur was true
	hush  time.Time // until then, changes are our own doing
	fix   time.Time // no new catching up before this
	last  float64
	lastT time.Time // zero = nothing seen yet
	owed  bool      // the window was not ready to follow
}

const (
	Tick   = 250 * time.Millisecond
	jump   = 1.5 // seconds, more than this is somebody pressing a key
	behind = 0.8 // seconds, more than this is out of step
)

func NewHall(p picture, me string, start Beat, send func(Beat)) *Hall {
	h := &Hall{p: p, me: me, send: send, now: time.Now, cur: start}
	h.at = h.now()
	return h
}

func (h *Hall) should(t time.Time) float64 {
	if h.cur.Paused {
		return h.cur.Pos
	}
	return h.cur.Pos + t.Sub(h.at).Seconds()
}

// Now is the beat as it is at this moment, for somebody who comes late.
func (h *Hall) Now() Beat {
	h.mu.Lock()
	defer h.mu.Unlock()
	b := h.cur
	b.Pos = h.should(h.now())
	return b
}

// Hear takes a beat from somebody else. true = it was news.
func (h *Hall) Hear(b Beat) bool {
	if math.IsNaN(b.Pos) || b.Pos < 0 || b.Pos > 1e6 {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !b.beats(h.cur) {
		return false
	}
	h.cur, h.at = b, h.now()
	h.follow(h.p.State())
	return true
}

// follow makes the window do what cur says. Call with mu held.
func (h *Hall) follow(st State) {
	h.last, h.lastT = st.Pos, h.now()
	if want := h.should(h.now()); math.Abs(st.Pos-want) > 0.3 {
		h.p.Seek(want)
		h.last = want // so a key pressed right after us is still noticed
	}
	if st.Busy || st.Paused != h.cur.Paused {
		h.p.Pause(h.cur.Paused)
	}
	h.owed = st.Busy
	h.hush = h.now().Add(700 * time.Millisecond)
	h.fix = h.now().Add(3 * time.Second)
}

// Step looks at the window. Call it every Tick.
func (h *Hall) Step() {
	h.mu.Lock()
	st, t := h.p.State(), h.now()
	// A jump shows as busy first, so last stays where we were before it.
	if st.Busy || t.Before(h.hush) {
		h.mu.Unlock()
		return
	}
	if h.owed { // a film that was still loading may have missed what we said
		h.follow(st)
		h.mu.Unlock()
		return
	}
	last, lastT := h.last, h.lastT
	h.last, h.lastT = st.Pos, t
	pressed := st.Paused != h.cur.Paused
	if !lastT.IsZero() {
		dt := t.Sub(lastT).Seconds()
		moved := st.Pos - last
		// Standing in a queue for data gives any move from 0 to dt.
		if moved < -0.5 || moved > dt+jump {
			pressed = true
		}
	}
	if pressed {
		h.cur = Beat{N: h.cur.N + 1, By: h.me, Pos: st.Pos, Paused: st.Paused}
		h.at = t
		b := h.cur
		h.mu.Unlock()
		h.send(b)
		return
	}
	if want := h.should(t); math.Abs(st.Pos-want) > behind && t.After(h.fix) {
		h.follow(st)
	}
	h.mu.Unlock()
}
