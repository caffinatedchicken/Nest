package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"path"
	"strings"
	"time"

	"github.com/caffinatedchicken/nest/internal/player"
	"github.com/caffinatedchicken/nest/internal/room"
)

// show is a film the nest sees together. Everybody fetches it from its owner
// and keeps their own window in step.
type show struct {
	id, by, film string // film is @name/path
	hall         *player.Hall
	screen       *player.Screen
	stage        *player.Stage
	done         chan struct{}
}

func (a *app) cinema(rest string, sh *room.Shelf) {
	switch rest {
	case "stop":
		if a.leaveShow(sh, true) {
			a.say(dim, "showend")
		} else {
			a.say(dim, "showhow")
		}
		return
	case "":
		a.say(dim, "showhow")
		return
	}
	name, p := room.Split(a.target(rest))
	if name == "" || p == "" {
		a.say(dim, "showhow")
		return
	}
	id := rand.Text()[:16] // the wire cuts names at 24
	if a.sit(sh, &show{id: id, by: sh.Me(), film: "@" + name + "/" + p}, player.Beat{N: 1, By: sh.Me(), Paused: true}) {
		a.announce(sh)
		a.say(green, "showopen", path.Base(p))
	}
}

// announce tells everybody what is on. Those who know already ignore it.
func (a *app) announce(sh *room.Shelf) {
	a.mu.Lock()
	s := a.show
	a.mu.Unlock()
	if s != nil && s.by == sh.Me() {
		sh.Tell(room.Msg{T: "show", Name: s.id, Text: s.film})
	}
}

// join sits down in the show that was announced last.
func (a *app) join(sh *room.Shelf) {
	a.mu.Lock()
	inv := a.invited
	a.mu.Unlock()
	if inv == nil {
		a.say(dim, "noshow")
		return
	}
	if a.sit(sh, &show{id: inv.id, by: inv.by, film: inv.film}, player.Beat{Paused: true}) {
		sh.Tell(room.Msg{T: "seat", Name: inv.id})
		a.say(green, "showin", path.Base(inv.film))
	}
}

func (a *app) sit(sh *room.Shelf, s *show, start player.Beat) bool {
	name, p := room.Split(s.film)
	if !player.Kind(p) {
		a.say(yellow, "playkind")
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	f, err := sh.Open(ctx, name, p)
	if err != nil {
		a.trouble(err)
		return false
	}
	s.film = "@" + f.Name + "/" + p
	s.stage, err = player.Open(path.Base(p), f.Head, func(c context.Context) io.ReadSeeker { return f.Reader(c) })
	if err != nil {
		a.say(red, "playfake")
		return false
	}
	a.mu.Lock()
	want := a.player
	a.mu.Unlock()
	if s.screen, err = s.stage.Screen(want); err != nil {
		s.stage.Close()
		if errors.Is(err, player.ErrNeedMPV) {
			a.say(yellow, "needmpv")
		} else {
			a.put(yellow + err.Error() + off)
		}
		return false
	}
	a.leaveShow(sh, false)
	a.curtain()
	s.done = make(chan struct{})
	s.hall = player.NewHall(s.screen, sh.Me(), start, func(b player.Beat) { sh.Tell(beat(s.id, b)) })
	a.mu.Lock()
	a.show = s
	a.mu.Unlock()
	go func() {
		for {
			select {
			case <-s.done:
				return
			case <-s.screen.Gone: // they closed the window
				if a.leaveShow(sh, false) {
					a.say(dim, "showleft")
				}
				return
			case <-time.After(player.Tick):
				s.hall.Step()
			}
		}
	}()
	return true
}

func beat(id string, b player.Beat) room.Msg {
	return room.Msg{T: "beat", Name: id, Req: uint32(b.N), Knows: b.By, Off: int64(b.Pos * 1000), More: b.Paused}
}

// leaveShow closes the window. all = and for everybody, if it is our show.
func (a *app) leaveShow(sh *room.Shelf, all bool) bool {
	a.mu.Lock()
	s := a.show
	a.show = nil
	a.mu.Unlock()
	if s == nil {
		return false
	}
	close(s.done)
	if all && s.by == sh.Me() {
		sh.Tell(room.Msg{T: "end", Name: s.id})
	}
	s.screen.Close()
	s.stage.Close()
	return true
}

// heard takes the cinema's messages. from is the checked sender.
func (a *app) heard(sh *room.Shelf, from string, m room.Msg) {
	a.mu.Lock()
	s, inv := a.show, a.invited
	a.mu.Unlock()
	ours := s != nil && s.id == m.Name
	switch m.T {
	case "show":
		name, p := room.Split(room.Clean(m.Text, 1000))
		if ours || (inv != nil && inv.id == m.Name) || len(m.Name) > 40 || name == "" || !player.Kind(p) {
			return
		}
		a.mu.Lock()
		a.invited = &show{id: m.Name, by: from, film: "@" + name + "/" + p}
		a.mu.Unlock()
		a.say(yellow, "showing", from, path.Base(p))
	case "seat":
		if ours {
			a.say(dim, "seat", from)
			sh.Tell(beat(s.id, s.hall.Now()))
		}
	case "beat":
		if ours {
			was := s.hall.Now().Paused
			if s.hall.Hear(player.Beat{N: int64(m.Req), By: room.Clean(m.Knows, 24), Pos: float64(m.Off) / 1000, Paused: m.More}) {
				key := "beatjump"
				if was != m.More {
					key = map[bool]string{true: "beatstop", false: "beatgo"}[m.More]
				}
				go s.screen.Note(strings.TrimSpace(room.Clean(from, 24) + " " + a.text(key)))
			}
		}
	case "end":
		if inv != nil && inv.id == m.Name && inv.by == from {
			a.mu.Lock()
			a.invited = nil
			a.mu.Unlock()
		}
		if ours && s.by == from {
			go func() {
				if a.leaveShow(sh, false) {
					a.say(dim, "showend")
				}
			}()
		}
	}
}
