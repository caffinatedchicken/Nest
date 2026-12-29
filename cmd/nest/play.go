package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/caffinatedchicken/nest/internal/player"
	"github.com/caffinatedchicken/nest/internal/room"
	"github.com/caffinatedchicken/nest/internal/stash"
)

// search asks everybody at once. Each one looks through their own shelves.
func (a *app) search(query string, sh *room.Shelf, people []string) {
	if strings.TrimSpace(query) == "" {
		a.say(dim, "searchhow")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	type answer struct {
		items []stash.Item
		more  bool
		err   error
	}
	got := make([]answer, len(people))
	var wg sync.WaitGroup
	for i, n := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i].items, got[i].more, got[i].err = sh.Search(ctx, n, query)
		}()
	}
	wg.Wait()
	var items, lines []string
	more := false
	for i, n := range people {
		if got[i].err != nil {
			lines = append(lines, yellow+"      @"+n+": "+a.text("silent")+off)
			continue
		}
		more = more || got[i].more
		for _, it := range got[i].items {
			items = append(items, "@"+n+"/"+it.Name)
			if len(items) > 300 {
				more = true
				continue
			}
			dir, base := path.Split(it.Name)
			right := size(it.Size)
			if it.Dir {
				base, right = base+"/", ""
			}
			lines = append(lines, fmt.Sprintf("%s%4d%s  %s  %s@%s/%s  %s%s", dim, len(items), off, base, dim, n, dir, right, off))
		}
	}
	if len(items) == 0 {
		a.put(strings.Join(lines, "\n"))
		a.say(dim, "notfoundq", room.Clean(query, 60))
		return
	}
	a.mu.Lock()
	a.items = items
	a.mu.Unlock()
	a.put(strings.Join(lines, "\n"))
	if more {
		a.say(yellow, "toomany")
	}
	a.say(dim, "looktip")
}

func (a *app) play(rest string, sh *room.Shelf) {
	if rest == "stop" || rest == "" {
		if a.curtain() || rest == "stop" {
			a.say(dim, "playstop")
		} else {
			a.say(dim, "playhow")
		}
		return
	}
	name, p := room.Split(a.target(rest))
	if name == "" || p == "" {
		a.say(dim, "playhow")
		return
	}
	if !player.Kind(p) {
		a.say(yellow, "playkind")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	f, err := sh.Open(ctx, name, p)
	if err != nil {
		a.trouble(err)
		return
	}
	title := path.Base(p)
	st, err := player.Open(title, f.Head, func(c context.Context) io.ReadSeeker { return f.Reader(c) })
	if errors.Is(err, player.ErrDisguise) {
		a.say(red, "playfake")
		return
	} else if err != nil {
		a.put(yellow + err.Error() + off)
		return
	}
	a.curtain()
	a.mu.Lock()
	a.stage = st
	want := a.player
	a.mu.Unlock()
	with, err := st.Start(want)
	if err != nil {
		a.say(yellow, "noplayer", st.URL)
		return
	}
	a.say(green, "playing", title, f.Name, with)
}

// curtain ends what is playing.
func (a *app) curtain() bool {
	a.mu.Lock()
	st := a.stage
	a.stage = nil
	a.mu.Unlock()
	if st != nil {
		st.Close()
	}
	return st != nil
}

func (a *app) setPlayer(p string) {
	p = unquote(p)
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		a.say(yellow, "playerhow")
		return
	}
	a.mu.Lock()
	a.player = p
	a.mu.Unlock()
	a.say(dim, "playerset", p)
}
