package room

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

// The mesh: every pair of guests has its own TLS 1.3 line, carried through
// the host in sealed envelopes. Both ends check the other's certificate
// against the fingerprint that was announced when they came in.

// Person is somebody inside, as the host presents them.
type Person struct {
	ID     string `json:"i"`
	Name   string `json:"n"`
	Handle string `json:"h"`
	FP     []byte `json:"p"`
}

// Ident is a key that lives as long as the program stays in one nest, so a
// dropped line does not make you a stranger.
type Ident struct {
	cert tls.Certificate
	FP   []byte
}

func NewIdent() (*Ident, error) {
	cfg, _, err := newDoor()
	if err != nil {
		return nil, err
	}
	return &Ident{cert: cfg.Certificates[0], FP: certFP(cfg.Certificates[0].Leaf.RawSubjectPublicKeyInfo)}, nil
}

func certFP(spki []byte) []byte { s := sha256.Sum256(spki); return s[:] }

func (id *Ident) config(want []byte) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true, DynamicRecordSizingDisabled: true, Certificates: []tls.Certificate{id.cert},
		ClientAuth: tls.RequireAnyClientCert, InsecureSkipVerify: true, // both ends are checked below instead
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) != 1 || !bytes.Equal(certFP(s.PeerCertificates[0].RawSubjectPublicKeyInfo), want) {
				return ErrWrongDoor
			}
			return nil
		}}
}

type peer struct {
	Person
	pipe *pipe
	mu   sync.Mutex
	l    *link // nil until the two have checked each other
	wait []Msg
}

func (p *peer) send(m Msg) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.l != nil {
		p.l.send(m)
		return true
	}
	if len(p.wait) < 50 {
		p.wait = append(p.wait, m)
		return true
	}
	return false
}

type mesh struct {
	me      *Ident
	post    func(Msg)
	deliver func(Msg)
	desk    *desk
	mu      sync.Mutex
	peers   map[string]*peer
	known   map[string][]byte // fingerprints seen this evening, also of those who left
	closed  bool
}

func newMesh(me *Ident, known map[string][]byte, post, deliver func(Msg)) *mesh {
	return &mesh{me: me, post: post, deliver: deliver, peers: map[string]*peer{}, known: known}
}

// add starts a line to p. The one who came last calls, the others answer.
func (s *mesh) add(p Person, call bool) {
	if p.ID == "" || len(p.FP) != 32 {
		return
	}
	s.mu.Lock()
	if s.closed || (s.peers[p.ID] == nil && len(s.peers) >= maxGuests) {
		s.mu.Unlock()
		return
	}
	if old := s.peers[p.ID]; old != nil {
		old.pipe.Close()
		if s.desk != nil {
			s.desk.gone(old.Name)
		}
	}
	before, seen := s.known[p.ID]
	s.known[p.ID] = p.FP
	n := &peer{Person: p, pipe: newPipe(func(conv, b []byte) { s.post(Msg{T: "x", To: p.ID, Conv: conv, Data: b}) })}
	if call {
		n.pipe.conv = make([]byte, 8)
		rand.Read(n.pipe.conv)
	}
	s.peers[p.ID] = n
	s.mu.Unlock()
	if seen && !bytes.Equal(before, p.FP) {
		s.deliver(Msg{T: "newkey", From: p.Name, Text: Words(p.FP)})
	}
	go s.run(n, call)
}

func (s *mesh) run(p *peer, call bool) {
	defer p.pipe.Close()
	cfg := s.me.config(p.FP)
	var c *tls.Conn
	if call {
		c = tls.Client(p.pipe, cfg)
	} else {
		c = tls.Server(p.pipe, cfg)
	}
	p.pipe.SetDeadline(time.Now().Add(60 * time.Second))
	if err := c.Handshake(); err != nil {
		s.mu.Lock()
		mine := s.peers[p.ID] == p && !s.closed
		s.mu.Unlock()
		if mine {
			s.deliver(Msg{T: "nopair", From: p.Name})
		}
		return
	}
	p.pipe.SetDeadline(time.Time{})
	l := newLink(c)
	defer l.close()
	p.mu.Lock()
	for _, m := range p.wait {
		l.send(m)
	}
	p.l, p.wait = l, nil
	p.mu.Unlock()
	for {
		m, err := l.read(24 * time.Hour) // the outer line notices when somebody is gone
		if err != nil {
			return
		}
		if s.desk != nil && s.desk.take(p.Name, m, func(r Msg) { l.send(r) }) {
			continue
		}
		switch m.T {
		case "shares":
			s.deliver(Msg{T: "shares", From: p.Name, Text: Clean(m.Text, 32)})
		case "show", "seat", "beat", "end":
			m.From = p.Name
			s.deliver(m)
		case "say", "me", "whisper":
			// The name comes from the checked key, never from the message.
			if t := Clean(m.Text, maxText); t != "" {
				s.deliver(Msg{T: m.T, From: p.Name, Text: t})
			}
		}
	}
}

func (s *mesh) drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.peers[id]; p != nil {
		p.pipe.Close()
		delete(s.peers, id)
		if s.desk != nil {
			s.desk.gone(p.Name)
		}
	}
}

// envelope hands sealed bytes to the right line.
func (s *mesh) envelope(m Msg) {
	s.mu.Lock()
	p := s.peers[m.To]
	s.mu.Unlock()
	if p != nil {
		p.pipe.put(m.Conv, m.Data)
	}
}

func (s *mesh) all(m Msg) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.peers {
		p.send(m)
	}
}

func (s *mesh) to(id string, m Msg) bool {
	s.mu.Lock()
	p := s.peers[id]
	s.mu.Unlock()
	return p != nil && p.send(m)
}

func (s *mesh) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for id, p := range s.peers {
		p.pipe.Close()
		delete(s.peers, id)
	}
}

// pipe is a net.Conn made of envelopes.
type pipe struct {
	post   func(conv, b []byte)
	mu     sync.Mutex
	conv   []byte // tells a new line from leftovers of the one before it
	in     []byte
	closed bool
	until  time.Time
	wake   chan struct{}
}

const (
	envelopeSize = 20 << 10 // a whole TLS record
	pipeRoom     = 8 << 20
)

func newPipe(post func(conv, b []byte)) *pipe { return &pipe{post: post, wake: make(chan struct{}, 1)} }

func (p *pipe) poke() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *pipe) put(conv, b []byte) {
	p.mu.Lock()
	if p.conv == nil && len(conv) == 8 {
		p.conv = conv
	}
	if !p.closed && bytes.Equal(conv, p.conv) {
		if len(p.in)+len(b) > pipeRoom {
			p.closed = true
		} else {
			p.in = append(p.in, b...)
		}
	}
	p.mu.Unlock()
	p.poke()
}

func (p *pipe) Read(b []byte) (int, error) {
	for {
		p.mu.Lock()
		if len(p.in) > 0 {
			n := copy(b, p.in)
			if p.in = p.in[n:]; len(p.in) == 0 {
				p.in = nil
			}
			p.mu.Unlock()
			return n, nil
		}
		closed, until := p.closed, p.until
		p.mu.Unlock()
		if closed {
			p.poke()
			return 0, io.EOF
		}
		var alarm <-chan time.Time
		if !until.IsZero() {
			left := time.Until(until)
			if left <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
			t := time.NewTimer(left)
			defer t.Stop()
			alarm = t.C
		}
		select {
		case <-p.wake:
		case <-alarm:
		}
	}
}

func (p *pipe) Write(b []byte) (int, error) {
	p.mu.Lock()
	conv, closed := p.conv, p.closed
	p.mu.Unlock()
	if closed {
		return 0, net.ErrClosed
	}
	for i := 0; i < len(b); i += envelopeSize {
		p.post(conv, bytes.Clone(b[i:min(len(b), i+envelopeSize)]))
	}
	return len(b), nil
}

func (p *pipe) Close() error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.poke()
	return nil
}

func (p *pipe) SetDeadline(t time.Time) error { return p.SetReadDeadline(t) }
func (p *pipe) SetReadDeadline(t time.Time) error {
	p.mu.Lock()
	p.until = t
	p.mu.Unlock()
	p.poke()
	return nil
}
func (p *pipe) SetWriteDeadline(time.Time) error { return nil }

type nowhere struct{}

func (nowhere) Network() string      { return "nest" }
func (nowhere) String() string       { return "nest" }
func (p *pipe) LocalAddr() net.Addr  { return nowhere{} }
func (p *pipe) RemoteAddr() net.Addr { return nowhere{} }
