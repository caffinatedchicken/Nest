package room

import (
	"context"
	"crypto/tls"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/caffinatedchicken/nest/internal/invite"
	"github.com/caffinatedchicken/nest/internal/road"
)

// Hello is what a guest says at the door. Keep the same value when coming
// back, so the others see the same key.
type Hello struct {
	Name, Vhost, Knows, Word string
	id                       *Ident
	known                    map[string][]byte
}

// Guest is somebody else's side of a nest.
type Guest struct {
	In   chan Msg // closed when the line drops
	l    *link
	mesh *mesh
	id   *Ident
	door [16]byte
	host string // the host's name, first in the list
	desk *desk
	me   string // our own name, as we were let in

	mu     sync.RWMutex
	closed bool
	stop   chan struct{}
	once   sync.Once
}

// Knock on a nest. The door is checked against the key before anything
// about the guest is sent.
func (hi *Hello) Knock(ctx context.Context, r road.Road, v invite.Invite) (*Guest, error) {
	if hi.id == nil {
		id, err := NewIdent()
		if err != nil {
			return nil, err
		}
		hi.id, hi.known = id, map[string][]byte{}
	}
	c, err := r.Dial(ctx, v.Addr)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := c.Write(knock(v.Secret)); err != nil {
		c.Close()
		return nil, err
	}
	tc := tls.Client(c, rightDoor(v.Door))
	if err := tc.HandshakeContext(ctx); err != nil {
		c.Close()
		if errors.Is(err, ErrWrongDoor) {
			return nil, ErrWrongDoor
		}
		return nil, err
	}
	c.SetDeadline(time.Time{})
	g := &Guest{l: newLink(tc), In: make(chan Msg, 64), stop: make(chan struct{}), id: hi.id, door: v.Door}
	g.mesh = newMesh(hi.id, hi.known, g.l.send, g.deliver)
	g.desk = newDesk(func(who, what string) { g.deliver(Msg{T: "took", From: who, Text: what}) })
	g.mesh.desk = g.desk
	g.l.send(Msg{T: "hello", Name: hi.Name, Vhost: hi.Vhost, Knows: hi.Knows, Word: hi.Word, FP: hi.id.FP})
	go g.listen()
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				g.l.send(Msg{T: "ping"})
			case <-g.l.done:
				return
			}
		}
	}()
	return g, nil
}

func (g *Guest) deliver(m Msg) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.closed {
		return
	}
	select {
	case g.In <- m:
	case <-g.stop:
	}
}

func (g *Guest) listen() {
	defer func() {
		g.mesh.close()
		g.l.close()
		g.desk.shares.Close()
		g.desk.gone("")
		g.mu.Lock()
		g.closed = true
		close(g.In)
		g.mu.Unlock()
	}()
	for {
		m, err := g.l.read(quiet)
		if err != nil {
			return
		}
		if g.host != "" && g.desk.take(g.host, m, g.l.send) {
			continue
		}
		m.From, m.Text, m.Name = Clean(m.From, 80), Clean(m.Text, maxText), Clean(m.Name, 24)
		for i := range m.List {
			m.List[i] = Clean(m.List[i], 80)
		}
		for i := range m.Who {
			m.Who[i].Name, m.Who[i].Handle = Clean(m.Who[i].Name, 24), Clean(m.Who[i].Handle, 80)
		}
		switch m.T {
		case "x":
			g.mesh.envelope(m)
			continue
		case "pong", "newkey", "nopair", "took": // the last three are ours to say, not the host's
			continue
		case "open":
			g.l.send(Msg{T: "ready"})
		case "in":
			g.me = m.Name
			if len(m.List) > 0 {
				g.host, _, _ = strings.Cut(m.List[0], "@")
			}
			for _, p := range m.Who {
				g.mesh.add(p, true)
			}
		case "join":
			for _, p := range m.Who {
				g.mesh.add(p, false)
			}
			if m.Text == "again" {
				continue
			}
		case "part":
			g.mesh.drop(m.To)
		case "say", "me", "whisper", "shares", "show", "seat", "beat", "end":
			// On this line only the host's own words come. Anything the host
			// says in another name is still shown as the host's.
			m.From = g.host
		}
		g.deliver(m)
	}
}

// Say speaks to everybody. kind is "say" or "me".
func (g *Guest) Say(kind, text string) string {
	if text = Clean(text, maxText); text != "" {
		m := Msg{T: kind, Text: text}
		g.l.send(m)
		g.mesh.all(m)
	}
	return text
}

// Answer goes through the hatch, to the host only.
func (g *Guest) Answer(text string) { g.l.send(Msg{T: "answer", Text: Clean(text, 200)}) }

// AskWho asks who is inside.
func (g *Guest) AskWho() { g.l.send(Msg{T: "who"}) }

func (g *Guest) find(name string) (id string, fp []byte) {
	g.mesh.mu.Lock()
	defer g.mesh.mu.Unlock()
	for _, p := range g.mesh.peers {
		if strings.EqualFold(p.Name, name) {
			return p.ID, p.FP
		}
	}
	return "", nil
}

// Whisper says something to one person. The host carries it and cannot read
// it, unless the host is the one it is for.
func (g *Guest) Whisper(name, text string) (string, error) {
	text = Clean(text, maxText)
	m := Msg{T: "whisper", Text: text}
	if strings.EqualFold(name, g.host) {
		g.l.send(m)
		return text, nil
	}
	if id, _ := g.find(name); id != "" && g.mesh.to(id, m) {
		return text, nil
	}
	return "", ErrNoSuch
}

// Words gives your own words and those of somebody inside.
func (g *Guest) Words(name string) (mine, theirs string, err error) {
	mine = Words(g.id.FP)
	if strings.EqualFold(name, g.host) {
		return mine, Words(g.door[:]), nil
	}
	if _, fp := g.find(name); fp != nil {
		return mine, Words(fp), nil
	}
	return "", "", ErrNoSuch
}

// People are the names of everybody else inside.
func (g *Guest) People() []string {
	n := []string{g.host}
	g.mesh.mu.Lock()
	defer g.mesh.mu.Unlock()
	for _, p := range g.mesh.peers {
		n = append(n, p.Name)
	}
	sort.Strings(n[1:])
	return n
}

// Shelf is for sharing and yoinking.
func (g *Guest) Shelf() *Shelf {
	return &Shelf{desk: g.desk, me: func() string { return g.me },
		canon: func(n string) string {
			if strings.EqualFold(n, g.host) {
				return g.host
			}
			g.mesh.mu.Lock()
			defer g.mesh.mu.Unlock()
			for _, p := range g.mesh.peers {
				if strings.EqualFold(p.Name, n) {
					return p.Name
				}
			}
			return ""
		},
		send: func(n string, m Msg) bool {
			if n == g.host {
				g.l.send(m)
				return true
			}
			id, _ := g.find(n)
			return id != "" && g.mesh.to(id, m)
		},
		all: func(m Msg) { g.l.send(m); g.mesh.all(m) }}
}

// Leave says goodbye and hangs up.
func (g *Guest) Leave() {
	g.once.Do(func() {
		time.Sleep(150 * time.Millisecond) // let the last words out
		g.l.send(Msg{T: "bye"})
		g.l.close()
		close(g.stop)
		time.Sleep(400 * time.Millisecond)
	})
}
