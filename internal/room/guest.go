package room

import (
	"context"
	"crypto/tls"
	"errors"
	"time"

	"github.com/caffinatedchicken/nest/internal/invite"
	"github.com/caffinatedchicken/nest/internal/road"
)

// Hello is what a guest says at the door.
type Hello struct{ Name, Vhost, Knows, Word string }

// Guest is somebody else's side of a nest.
type Guest struct {
	l    *link
	In   chan Msg // closed when the line drops
	stop chan struct{}
}

// Knock on a nest. The door is checked against the key before anything
// about the guest is sent.
func (hi Hello) Knock(ctx context.Context, r road.Road, v invite.Invite) (*Guest, error) {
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
	g := &Guest{l: newLink(tc), In: make(chan Msg, 64), stop: make(chan struct{})}
	g.l.send(Msg{T: "hello", Name: hi.Name, Vhost: hi.Vhost, Knows: hi.Knows, Word: hi.Word})
	go func() {
		defer close(g.In)
		defer g.l.close()
		for {
			m, err := g.l.read(quiet)
			if err != nil {
				return
			}
			m.From, m.Text = Clean(m.From, 80), Clean(m.Text, maxText)
			for i := range m.List {
				m.List[i] = Clean(m.List[i], 80)
			}
			switch m.T {
			case "pong":
				continue
			case "open":
				g.l.send(Msg{T: "ready"})
			}
			select {
			case g.In <- m:
			case <-g.stop:
				return
			}
		}
	}()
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

// Send says something of kind say, me, answer or who.
func (g *Guest) Send(kind, text string) { g.l.send(Msg{T: kind, Text: Clean(text, maxText)}) }

// Leave says goodbye and hangs up.
func (g *Guest) Leave() {
	g.l.send(Msg{T: "bye"})
	g.l.close()
	select {
	case <-g.stop:
	default:
		close(g.stop)
	}
	time.Sleep(200 * time.Millisecond)
}
