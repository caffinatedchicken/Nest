package room

import (
	"context"
	"errors"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/caffinatedchicken/nest/internal/stash"
)

// The desk answers questions about what this person shares, and keeps track
// of what this person asked others. It is the same for host and guests.
type desk struct {
	shares *stash.Shares
	event  func(name, what string) // somebody took something
	mu     sync.Mutex
	n      uint32
	wait   map[ask]chan Msg
	told   map[string]bool
	hunts  chan struct{} // searches at a time
}

type ask struct {
	who string
	n   uint32
}

func newDesk(event func(name, what string)) *desk {
	return &desk{shares: &stash.Shares{Plain: func(s string) bool { return Clean(s, 255) == s }}, event: event, wait: map[ask]chan Msg{}, told: map[string]bool{}, hunts: make(chan struct{}, 2)}
}

// take handles a message if it is about files. from is the checked sender.
func (d *desk) take(from string, m Msg, reply func(Msg)) bool {
	switch m.T {
	case "look":
		r := Msg{T: "list", Req: m.Req}
		var err error
		if r.Items, r.More, err = d.shares.List(m.Text, int(m.Off)); err != nil {
			r.Err = "none"
		}
		reply(r)
	case "get":
		r := Msg{T: "chunk", Req: m.Req, Off: m.Off}
		var err error
		if r.Data, r.Size, r.Mod, err = d.shares.Read(m.Text, m.Off); err != nil {
			r.Err = "none"
		} else if m.Off == 0 && from != "" {
			d.tell(from, path.Dir(m.Text))
		}
		reply(r)
	case "find":
		// Searching can take seconds, so chat goes on meanwhile.
		select {
		case d.hunts <- struct{}{}:
			go func() {
				defer func() { <-d.hunts }()
				r := Msg{T: "found", Req: m.Req}
				r.Items, r.More = d.shares.Find(Clean(m.Text, 200), 8*time.Second)
				for n, i := 0, 0; i < len(r.Items); i++ { // keep it inside one message
					if n += 2*len(r.Items[i].Name) + 60; n > maxHead/2 {
						r.Items, r.More = r.Items[:i], true
					}
				}
				reply(r)
			}()
		default:
			reply(Msg{T: "found", Req: m.Req, More: true})
		}
	case "list", "chunk", "found":
		d.mu.Lock()
		c := d.wait[ask{from, m.Req}]
		delete(d.wait, ask{from, m.Req})
		d.mu.Unlock()
		if c != nil {
			c <- m
		}
	default:
		return false
	}
	return true
}

// gone gives up on everything asked of somebody who left. "" means all.
func (d *desk) gone(who string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, c := range d.wait {
		if who == "" || k.who == who {
			delete(d.wait, k)
			close(c)
		}
	}
}

// tell says once per person and folder that something was taken.
func (d *desk) tell(who, dir string) {
	k := who + "\x00" + dir
	d.mu.Lock()
	seen := d.told[k]
	if len(d.told) < 10000 {
		d.told[k] = true
	}
	d.mu.Unlock()
	if !seen {
		d.event(who, dir)
	}
}

var ErrSilent = errors.New("no answer")

func (d *desk) ask(ctx context.Context, who string, m Msg, send func(Msg) bool) (Msg, error) {
	c := make(chan Msg, 1)
	d.mu.Lock()
	d.n++
	m.Req = d.n
	k := ask{who, m.Req}
	d.wait[k] = c
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.wait, k); d.mu.Unlock() }()
	if !send(m) {
		return m, ErrNoSuch
	}
	t := time.NewTimer(45 * time.Second)
	defer t.Stop()
	select {
	case r, ok := <-c:
		if !ok {
			return m, ErrSilent
		}
		if r.Err != "" {
			return r, stash.ErrNone
		}
		return r, nil
	case <-t.C:
		return m, ErrSilent
	case <-ctx.Done():
		return m, ctx.Err()
	}
}

// Shelf is what the window uses, for host and guest alike.
type Shelf struct {
	desk *desk
	// send gets a message to somebody by name; canon gives the name as the
	// nest writes it.
	send  func(name string, m Msg) bool
	canon func(name string) string
	all   func(Msg)
	me    func() string
}

// Me is this person's own name.
func (s *Shelf) Me() string { return s.me() }

// Tell sends something to everybody else.
func (s *Shelf) Tell(m Msg) { s.all(m) }

// name gives a name as the nest writes it, one's own included.
func (s *Shelf) name(n string) string {
	if strings.EqualFold(n, s.me()) {
		return s.me()
	}
	return s.canon(n)
}

// ask puts a question to somebody, or to one's own shelves.
func (s *Shelf) ask(ctx context.Context, name string, m Msg) (Msg, error) {
	if name != s.me() {
		return s.desk.ask(ctx, name, m, func(m Msg) bool { return s.send(name, m) })
	}
	c := make(chan Msg, 1)
	s.desk.take("", m, func(r Msg) { c <- r })
	select {
	case r := <-c:
		if r.Err != "" {
			return r, stash.ErrNone
		}
		return r, nil
	case <-ctx.Done():
		return m, ctx.Err()
	}
}

// Share shows a folder to everybody.
func (s *Shelf) Share(dir, name string) error {
	if !GoodVhost(name) {
		return stash.ErrName
	}
	err := s.desk.shares.Add(dir, name)
	if err == nil {
		s.all(Msg{T: "shares", Text: name})
	}
	return err
}

// Unshare takes it down again.
func (s *Shelf) Unshare(name string) bool { return s.desk.shares.Remove(name) }

// Split turns "@name/stuff/music" into name and path.
func Split(s string) (name, p string) {
	name, p, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(s), "@"), "/")
	return strings.TrimSpace(name), strings.Trim(p, "/")
}

// Look lists a folder at somebody's place.
func (s *Shelf) Look(ctx context.Context, name, p string) ([]stash.Item, error) {
	if name = s.name(name); name == "" {
		return nil, ErrNoSuch
	}
	var all []stash.Item
	for len(all) < 20000 {
		r, err := s.ask(ctx, name, Msg{T: "look", Text: p, Off: int64(len(all))})
		if err != nil {
			return nil, err
		}
		if len(r.Items) > stash.Page {
			return nil, ErrSilent
		}
		for _, it := range r.Items { // never trust that the other end cleaned it
			if it.Name == "" || it.Size < 0 || strings.ContainsAny(it.Name, "/\\") || Clean(it.Name, 255) != it.Name {
				return nil, stash.ErrName
			}
		}
		all = append(all, r.Items...)
		if !r.More || len(r.Items) == 0 {
			break
		}
	}
	return all, nil
}

// Progress says how far a yoink has come.
type Progress struct {
	Files, Total int
	Got, Bytes   int64
	Now          string
}

type wanted struct {
	from string // path at the other end
	dir  string // folder here
	name string
	size int64
}

var (
	ErrChanged = errors.New("the file changed on the way")
	ErrMany    = errors.New("too many files at once")
)

const (
	window   = 16 // pieces on their way at a time
	maxFiles = 10000
	maxDepth = 20
)

// Yoink brings a file or a whole folder home to dir, and returns where it
// ended up. Half files are thrown away; whole ones are kept.
func (s *Shelf) Yoink(ctx context.Context, name, p, dir string, tell func(Progress)) (string, error) {
	if name = s.name(name); name == "" {
		return "", ErrNoSuch
	}
	up, base := path.Split(p)
	if base == "" {
		return "", stash.ErrNone
	}
	items, err := s.Look(ctx, name, strings.Trim(up, "/"))
	if err != nil {
		return "", err
	}
	var it *stash.Item
	for i := range items {
		if items[i].Name == base || (it == nil && strings.EqualFold(items[i].Name, base)) {
			it = &items[i]
		}
	}
	if it == nil {
		return "", stash.ErrNone
	}
	p = up + it.Name
	var todo []wanted
	where := ""
	if it.Dir {
		if err := s.walk(ctx, name, p, "", 0, &todo); err != nil {
			return "", err
		}
		if where, err = stash.Folder(dir, it.Name); err != nil {
			return "", err
		}
		made := map[string]string{"": where}
		for i := range todo {
			if todo[i].dir, err = folders(made, todo[i].dir); err != nil {
				return where, err
			}
		}
	} else {
		todo = []wanted{{from: p, dir: dir, name: it.Name, size: it.Size}}
	}
	pr := Progress{Total: len(todo)}
	for _, w := range todo {
		pr.Bytes += w.size
	}
	for _, w := range todo {
		pr.Now = w.name
		tell(pr)
		to, err := s.fetch(ctx, name, w, func(n int64) { pr.Got += n; tell(pr) })
		if err != nil {
			return where, err
		}
		if where == "" {
			where = to
		}
		pr.Files++
	}
	tell(pr)
	return where, nil
}

// folders makes the folders of a relative path one by one, each with a name
// that is safe here.
func folders(made map[string]string, rel string) (string, error) {
	if d, ok := made[rel]; ok {
		return d, nil
	}
	up, base := path.Split(rel)
	parent, err := folders(made, strings.TrimSuffix(up, "/"))
	if err != nil {
		return "", err
	}
	d, err := stash.Folder(parent, base)
	made[rel] = d
	return d, err
}

func (s *Shelf) walk(ctx context.Context, name, p, rel string, depth int, out *[]wanted) error {
	if depth > maxDepth {
		return ErrMany
	}
	items, err := s.Look(ctx, name, p)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Dir {
			if err := s.walk(ctx, name, p+"/"+it.Name, path.Join(rel, it.Name), depth+1, out); err != nil {
				return err
			}
			continue
		}
		if len(*out) >= maxFiles {
			return ErrMany
		}
		*out = append(*out, wanted{from: p + "/" + it.Name, dir: rel, name: it.Name, size: it.Size})
	}
	return nil
}

// fetch pulls one file in pieces. Only a window's worth is on its way at a
// time, so the postman never carries more than he can hold.
func (s *Shelf) fetch(ctx context.Context, name string, w wanted, got func(int64)) (string, error) {
	first, err := s.ask(ctx, name, Msg{T: "get", Text: w.from})
	if err != nil {
		return "", err
	}
	size := first.Size
	if size < 0 || int64(len(first.Data)) != min(size, stash.Chunk) {
		return "", ErrChanged
	}
	f, err := stash.New(w.dir, w.name)
	if err != nil {
		return "", err
	}
	if err := f.WriteAt(first.Data, 0); err != nil {
		f.Drop()
		return "", err
	}
	got(int64(len(first.Data)))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		next = int64(stash.Chunk)
		bad  error
	)
	fail := func(e error) {
		mu.Lock()
		if bad == nil {
			bad = e
		}
		mu.Unlock()
		cancel()
	}
	for range window {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				off := next
				next += stash.Chunk
				stop := bad != nil || off >= size
				mu.Unlock()
				if stop {
					return
				}
				r, err := s.ask(ctx, name, Msg{T: "get", Text: w.from, Off: off})
				if err != nil {
					fail(err)
					return
				}
				if r.Off != off || r.Size != size || r.Mod != first.Mod || int64(len(r.Data)) != min(size-off, stash.Chunk) {
					fail(ErrChanged)
					return
				}
				if err := f.WriteAt(r.Data, off); err != nil {
					fail(err)
					return
				}
				mu.Lock()
				got(int64(len(r.Data)))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if bad != nil {
		f.Drop()
		return "", bad
	}
	return f.Done()
}
