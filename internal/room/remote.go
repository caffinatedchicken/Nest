package room

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/caffinatedchicken/nest/internal/stash"
)

// Search asks one person for names with these words in them.
func (s *Shelf) Search(ctx context.Context, name, query string) (items []stash.Item, more bool, err error) {
	if name = s.canon(name); name == "" {
		return nil, false, ErrNoSuch
	}
	r, err := s.desk.ask(ctx, name, Msg{T: "find", Text: Clean(query, 200)}, func(m Msg) bool { return s.send(name, m) })
	if err != nil {
		return nil, false, err
	}
	if len(r.Items) > stash.MaxFound+50 {
		return nil, false, ErrSilent
	}
	for _, it := range r.Items {
		for _, seg := range strings.Split(it.Name, "/") {
			if seg == "" || seg == ".." || strings.Contains(seg, "\\") || Clean(seg, 255) != seg {
				return nil, false, stash.ErrName
			}
		}
		if it.Size < 0 {
			return nil, false, stash.ErrName
		}
	}
	return r.Items, r.More, nil
}

// Remote is a file at somebody else's place, read without taking it home.
type Remote struct {
	Name, Path string
	Size, Mod  int64
	Head       []byte // the first piece
	s          *Shelf
}

// Open looks at a file.
func (s *Shelf) Open(ctx context.Context, name, p string) (*Remote, error) {
	if name = s.canon(name); name == "" {
		return nil, ErrNoSuch
	}
	r := &Remote{Name: name, Path: p, s: s}
	m, err := r.piece(ctx, 0)
	if err != nil {
		return nil, err
	}
	if m.Size < 0 || int64(len(m.Data)) != min(m.Size, stash.Chunk) {
		return nil, ErrChanged
	}
	r.Size, r.Mod, r.Head = m.Size, m.Mod, m.Data
	return r, nil
}

func (r *Remote) piece(ctx context.Context, off int64) (Msg, error) {
	return r.s.desk.ask(ctx, r.Name, Msg{T: "get", Text: r.Path, Off: off}, func(m Msg) bool { return r.s.send(r.Name, m) })
}

// Reader reads from anywhere in the file and asks a little ahead, so a film
// does not stop at every piece. Use one per listener.
func (r *Remote) Reader(ctx context.Context) io.ReadSeeker { return &reader{r: r, ctx: ctx} }

const ahead = 12

type coming struct {
	off int64
	c   chan Msg
	err chan error
}

type reader struct {
	r    *Remote
	ctx  context.Context
	pos  int64
	buf  []byte // from pos on
	next int64  // where the next question starts
	q    []coming
}

func (d *reader) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		off += d.pos
	case io.SeekEnd:
		off += d.r.Size
	}
	if off < 0 {
		return 0, errors.New("before the start")
	}
	if off != d.pos {
		d.pos, d.buf, d.q = off, nil, nil // old answers go to nobody
	}
	return off, nil
}

func (d *reader) Read(b []byte) (int, error) {
	if d.pos >= d.r.Size {
		return 0, io.EOF
	}
	if len(d.buf) == 0 {
		if len(d.q) == 0 {
			d.next = d.pos
		}
		// Start with one and grow, so jumping around costs little.
		for want := min(ahead, 2*len(d.q)+2); len(d.q) < want && d.next < d.r.Size; {
			c := coming{off: d.next, c: make(chan Msg, 1), err: make(chan error, 1)}
			go func() {
				if m, err := d.r.piece(d.ctx, c.off); err != nil {
					c.err <- err
				} else {
					c.c <- m
				}
			}()
			d.q = append(d.q, c)
			d.next += stash.Chunk
		}
		c := d.q[0]
		d.q = d.q[1:]
		select {
		case m := <-c.c:
			if m.Off != c.off || m.Size != d.r.Size || m.Mod != d.r.Mod || int64(len(m.Data)) != min(d.r.Size-c.off, stash.Chunk) {
				return 0, ErrChanged
			}
			d.buf = m.Data
		case err := <-c.err:
			return 0, err
		case <-d.ctx.Done():
			return 0, d.ctx.Err()
		}
	}
	n := copy(b, d.buf)
	d.buf = d.buf[n:]
	d.pos += int64(n)
	return n, nil
}
