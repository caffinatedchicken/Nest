package room

import (
	"bytes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/caffinatedchicken/nest/internal/invite"
)

const (
	maxGuests  = 16
	maxStrange = 32 // connections that have not shown a key yet
	doorWait   = 5 * time.Minute
	quiet      = 70 * time.Second // guests ping every 25 s
	tries      = 3
)

// key is one invitation. It locks to the first person the host lets in.
type key struct {
	note    string // the host's own note, never sent to anyone
	secret  [16]byte
	used    bool
	fails   int
	salt    [16]byte
	word    []byte
	id      string // what the others call them on envelopes
	fp      []byte // of the key they came with
	name    string // as they were let in
	vhost   string
	guest   *guest
	knocks  int
	revoked bool
}

type guest struct {
	l *link
	k *key
}

// Knock is somebody waiting outside.
type Knock struct {
	ID                 int
	Note, Name, Vhost  string
	Knows              string
	Again, AlsoWaiting bool // Again: a used key with the wrong word three times
	verdict            chan bool
	l                  *link
}

// Event kinds from the host: say and me are what guests said to everybody,
// the host included. Whispers between guests never get here.

// Event is something for the host's screen.
type Event struct {
	Kind string // knock, answer, gone, join, part, say, me, back, badword
	Who  string
	Text string
	Same bool // the key is the one they had before
	K    *Knock
	M    Msg // for the cinema
}

// Host is an open nest.
type Host struct {
	addr  netip.AddrPort
	door  [16]byte
	tls   *tls.Config
	ln    net.Listener
	event func(Event)
	name  string
	vhost string
	tail  string
	desk  *desk

	mu      sync.Mutex
	keys    []*key
	waiting map[int]*Knock
	nextID  int
	closed  bool
	strange chan struct{}
}

var (
	ErrNoSuch = errors.New("no such")
	ErrFull   = errors.New("the nest is full")
)

// Open starts a nest on ln. addr is what guests should dial.
func Open(ln net.Listener, addr netip.AddrPort, name, vhost string, event func(Event)) (*Host, error) {
	cfg, fp, err := newDoor()
	if err != nil {
		return nil, err
	}
	h := &Host{addr: addr, door: fp, tls: cfg, ln: ln, event: event, name: name, vhost: vhost,
		waiting: map[int]*Knock{}, strange: make(chan struct{}, maxStrange)}
	var own [16]byte
	rand.Read(own[:])
	h.tail = tail(own)
	h.desk = newDesk(func(who, what string) { h.tell(Event{Kind: "took", Who: who, Text: what}) })
	go h.accept()
	return h, nil
}

// NewKey makes a key for one person. note is only for the host's eyes.
func (h *Host) NewKey(note string) (string, error) {
	k := &key{note: note, id: rand.Text()[:8]}
	rand.Read(k.secret[:])
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, o := range h.keys {
		if !o.revoked {
			n++
		}
	}
	if n >= maxGuests {
		return "", ErrFull
	}
	h.keys = append(h.keys, k)
	return invite.Invite{Addr: h.addr, Secret: k.secret, Door: h.door}.String(), nil
}

func (h *Host) accept() {
	for {
		c, err := h.ln.Accept()
		if err != nil {
			h.mu.Lock()
			closed := h.closed
			h.mu.Unlock()
			if closed || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		select {
		case h.strange <- struct{}{}:
			go h.meet(c)
		default:
			c.Close()
		}
	}
}

// meet handles one connection from the first byte to the last.
func (h *Host) meet(c net.Conn) {
	k, tc := h.checkKey(c)
	<-h.strange
	if k == nil {
		c.Close()
		return
	}
	l := newLink(tc)
	defer l.close()
	m, err := l.read(30 * time.Second)
	if err != nil || m.T != "hello" {
		return
	}
	m.Name, m.Vhost, m.Knows = Clean(m.Name, 16), Clean(m.Vhost, 32), Clean(m.Knows, 120)
	if !GoodName(m.Name) || !GoodVhost(m.Vhost) || len(m.Word) < 1 || len(m.Word) > 200 || len(m.FP) != 32 {
		return
	}
	in, again := h.recognise(k, l, m.Word)
	if !in && !h.askHost(k, l, m, again) {
		return
	}
	h.stay(k, l, m, in)
}

// checkKey reads the knock and only then starts TLS. No key, no answer.
func (h *Host) checkKey(c net.Conn) (*key, net.Conn) {
	b, err := readFull(c, 32, 10*time.Second)
	if err != nil {
		return nil, nil
	}
	var found *key
	h.mu.Lock()
	for _, k := range h.keys {
		if hmac.Equal(proof(k.secret, b[:16]), b[16:]) && !k.revoked {
			found = k
		}
	}
	h.mu.Unlock()
	if found == nil {
		return nil, nil
	}
	tc := tls.Server(c, h.tls)
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if tc.Handshake() != nil {
		return nil, nil
	}
	c.SetDeadline(time.Time{})
	return found, tc
}

// recognise lets a returning guest in on key and word. again = the word was
// wrong too many times, so the host has to vouch.
func (h *Host) recognise(k *key, l *link, word string) (in, again bool) {
	h.mu.Lock()
	used, salt, want := k.used, k.salt, k.word
	h.mu.Unlock()
	if !used {
		return false, false
	}
	ok := hmac.Equal(stretch(word, salt), want)
	h.mu.Lock()
	defer h.mu.Unlock()
	if k.revoked {
		return false, true
	}
	if k.fails < tries {
		if ok {
			k.fails = 0
			return true, false
		}
		k.fails++
		h.tell(Event{Kind: "badword", Who: k.note})
		if k.fails < tries {
			l.send(Msg{T: "word"})
			l.close()
			return false, false
		}
	}
	return false, true
}

func stretch(word string, salt [16]byte) []byte {
	b, _ := pbkdf2.Key(sha256.New, word, salt[:], 200_000, 32)
	return b
}

func (h *Host) askHost(k *key, l *link, m Msg, again bool) bool {
	select {
	case <-l.done:
		return false // wrong word, already told
	default:
	}
	h.mu.Lock()
	if h.closed || k.revoked || k.knocks >= 2 {
		h.mu.Unlock()
		return false
	}
	k.knocks++
	h.nextID++
	kn := &Knock{ID: h.nextID, Note: k.note, Name: m.Name, Vhost: m.Vhost, Knows: m.Knows, Again: again,
		AlsoWaiting: k.knocks > 1, verdict: make(chan bool, 1), l: l}
	h.waiting[kn.ID] = kn
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		k.knocks--
		delete(h.waiting, kn.ID)
		h.mu.Unlock()
	}()
	l.send(Msg{T: "wait"})
	h.tell(Event{Kind: "knock", K: kn})

	// Read answers to the host's questions while waiting.
	gone := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(gone)
		for i := 0; i < 100; i++ {
			a, err := l.read(quiet)
			if err != nil {
				return
			}
			select {
			case <-stop:
				return
			default:
			}
			switch a.T {
			case "answer":
				h.tell(Event{Kind: "answer", K: kn, Text: Clean(a.Text, 200)})
			case "ping":
				l.send(Msg{T: "pong"})
			case "ready":
				return
			}
		}
	}()
	t := time.NewTimer(doorWait)
	defer t.Stop()
	select {
	case yes := <-kn.verdict:
		if !yes {
			l.send(Msg{T: "no"})
			return false
		}
		h.mu.Lock()
		if k.revoked || (k.used && !again) { // the other one with this key got in first
			h.mu.Unlock()
			l.send(Msg{T: "no"})
			return false
		}
		rand.Read(k.salt[:])
		k.used, k.fails, k.word = true, 0, stretch(m.Word, k.salt)
		if k.name == "" {
			k.name, k.vhost = h.freeName(m.Name), m.Vhost
		}
		h.mu.Unlock()
		// The guest answers "ready", which ends the reader above, so that
		// only one place reads from here on.
		l.send(Msg{T: "open"})
		select {
		case <-gone:
		case <-time.After(20 * time.Second):
			close(stop)
			return false
		}
		select {
		case <-l.done:
			return false
		default:
			return true
		}
	case <-gone:
		h.tell(Event{Kind: "gone", K: kn})
	case <-t.C:
		h.tell(Event{Kind: "gone", K: kn})
		l.send(Msg{T: "no"})
	}
	return false
}

// freeName adds a number if the name is taken. Said only after the door is
// open, so nobody can guess who is inside. Call with mu held.
func (h *Host) freeName(want string) string {
	name := want
	for i := 2; ; i++ {
		taken := strings.EqualFold(name, h.name)
		for _, k := range h.keys {
			taken = taken || strings.EqualFold(k.name, name)
		}
		if !taken {
			return name
		}
		name = fmt.Sprintf("%s%d", want, i)
	}
}

func (h *Host) stay(k *key, l *link, hello Msg, back bool) {
	g := &guest{l: l, k: k}
	h.mu.Lock()
	if h.closed || k.revoked {
		h.mu.Unlock()
		return
	}
	old := k.guest
	k.guest = g
	if old != nil {
		old.l.close() // the same person came back before we noticed they left
	}
	same := bytes.Equal(k.fp, hello.FP)
	k.fp = hello.FP
	who := k.handle()
	// One step, so of two who come at the same time exactly one is told
	// about the other as somebody already here.
	in := Msg{T: "in", Name: k.name, Text: who, List: h.who()}
	quietly := ""
	if old != nil {
		quietly = "again"
	}
	for _, o := range h.keys {
		if o != k && o.guest != nil {
			in.Who = append(in.Who, o.person())
			o.guest.l.send(Msg{T: "join", From: who, Text: quietly, Who: []Person{k.person()}})
		}
	}
	l.send(in)
	h.mu.Unlock()
	if back {
		if old == nil || !same {
			h.tell(Event{Kind: "back", Who: who, Same: same, Text: Words(k.fp)})
		}
	} else {
		h.tell(Event{Kind: "join", Who: who, Text: Words(k.fp)})
	}
	budget, last := 10.0, time.Now()
	for {
		m, err := l.read(quiet)
		if err != nil {
			break
		}
		if m.T == "x" {
			h.carry(k, m)
			continue
		}
		if h.desk.take(k.name, m, l.send) {
			l.room()
			continue
		}
		now := time.Now()
		budget = min(10, budget+now.Sub(last).Seconds()*2)
		last = now
		if budget--; budget < 0 {
			time.Sleep(500 * time.Millisecond) // shouting only makes you slower
		}
		switch m.T {
		case "say", "me", "whisper":
			if t := Clean(m.Text, maxText); t != "" {
				h.tell(Event{Kind: m.T, Who: k.name, Text: t})
			}
		case "show", "seat", "beat", "end":
			h.tell(Event{Kind: m.T, Who: k.name, M: m})
		case "shares":
			h.tell(Event{Kind: "shares", Who: k.name, Text: Clean(m.Text, 32)})
		case "who":
			h.mu.Lock()
			l.send(Msg{T: "who", List: h.who()})
			h.mu.Unlock()
		case "ping":
			l.send(Msg{T: "pong"})
		case "bye":
			err = net.ErrClosed
		}
		if err != nil {
			break
		}
	}
	h.mu.Lock()
	left := k.guest == g
	if left {
		k.guest = nil
	}
	h.mu.Unlock()
	h.desk.gone(k.name)
	if left {
		h.others(k, Msg{T: "part", From: who, To: k.id})
		h.tell(Event{Kind: "part", Who: who})
	}
}

func (k *key) handle() string { return k.name + "@" + k.vhost + "~" + tail(k.secret) }

func (k *key) person() Person {
	return Person{ID: k.id, Name: k.name, Handle: k.handle(), FP: k.fp}
}

// carry is the postman. He sees who writes to whom, when and how much.
func (h *Host) carry(from *key, m Msg) {
	if len(m.Data) > envelopeSize || len(m.Conv) != 8 {
		return
	}
	var l *link
	h.mu.Lock()
	for _, k := range h.keys {
		if k.id == m.To && k != from && k.guest != nil {
			l = k.guest.l
		}
	}
	h.mu.Unlock()
	if l != nil {
		l.room()
		l.send(Msg{T: "x", To: from.id, Conv: m.Conv, Data: m.Data})
	}
}

// find gives the key of somebody inside. Call with mu held.
func (h *Host) find(name string) *key {
	for _, k := range h.keys {
		if k.guest != nil && strings.EqualFold(k.name, name) {
			return k
		}
	}
	return nil
}

// Whisper says something to one guest.
func (h *Host) Whisper(name, text string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.find(name)
	if k == nil {
		return "", ErrNoSuch
	}
	text = Clean(text, maxText)
	k.guest.l.send(Msg{T: "whisper", From: h.name, Text: text})
	return text, nil
}

// Words gives the host's own words and those of one guest.
func (h *Host) Words(name string) (mine, theirs string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.find(name)
	if k == nil {
		return "", "", ErrNoSuch
	}
	return Words(h.door[:]), Words(k.fp), nil
}

// who lists everybody inside. Call with mu held.
func (h *Host) who() []string {
	var w []string
	for _, k := range h.keys {
		if k.guest != nil {
			w = append(w, k.handle())
		}
	}
	sort.Strings(w)
	return append([]string{h.Me()}, w...)
}

// Who lists everybody inside, the host first.
func (h *Host) Who() []string { h.mu.Lock(); defer h.mu.Unlock(); return h.who() }

// Me is the host's own full name.
func (h *Host) Me() string { return h.name + "@" + h.vhost + "~" + h.tail }

func (h *Host) others(not *key, m Msg) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range h.keys {
		if k != not && k.guest != nil {
			k.guest.l.send(m)
		}
	}
}

func (h *Host) tell(e Event) { h.event(e) }

// Say sends the host's own words. kind is "say" or "me".
func (h *Host) Say(kind, text string) string {
	if text = Clean(text, maxText); text != "" {
		h.others(nil, Msg{T: kind, From: h.name, Text: text})
	}
	return text
}

// pick finds who the host means: a number, or 0 when only one is waiting.
func (h *Host) pick(id int) (*Knock, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id == 0 && len(h.waiting) == 1 {
		for _, k := range h.waiting {
			return k, nil
		}
	}
	if k := h.waiting[id]; k != nil {
		return k, nil
	}
	return nil, ErrNoSuch
}

// Answer opens or refuses. A refused key is dead, unless it already belongs
// to somebody who was let in before.
func (h *Host) Answer(id int, yes bool) error {
	kn, err := h.pick(id)
	if err != nil {
		return err
	}
	if !yes {
		h.mu.Lock()
		for _, k := range h.keys {
			if k.note == kn.Note && !k.used {
				k.revoked = true
			}
		}
		h.mu.Unlock()
	}
	select {
	case kn.verdict <- yes:
	default:
	}
	return nil
}

// Ask sends a question out through the hatch.
func (h *Host) Ask(id int, q string) error {
	kn, err := h.pick(id)
	if err == nil {
		kn.l.send(Msg{T: "ask", Text: Clean(q, 200)})
	}
	return err
}

// Kick takes the key back by note or name, and throws its owner out.
func (h *Host) Kick(who string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	err := ErrNoSuch
	for _, k := range h.keys {
		if !k.revoked && (strings.EqualFold(k.note, who) || (k.name != "" && strings.EqualFold(k.name, who))) {
			k.revoked, err = true, nil
			if k.guest != nil {
				k.guest.l.send(Msg{T: "out"})
				k.guest.l.close()
			}
		}
	}
	return err
}

// Taken says whether a note is already on a live key.
func (h *Host) Taken(note string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range h.keys {
		if !k.revoked && strings.EqualFold(k.note, note) {
			return true
		}
	}
	return false
}

// People are the names of everybody else inside.
func (h *Host) People() (n []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range h.keys {
		if k.guest != nil {
			n = append(n, k.name)
		}
	}
	return
}

// Shelf is for sharing and yoinking.
func (h *Host) Shelf() *Shelf {
	return &Shelf{desk: h.desk, me: func() string { return h.name },
		canon: func(n string) string {
			h.mu.Lock()
			defer h.mu.Unlock()
			if k := h.find(n); k != nil {
				return k.name
			}
			return ""
		},
		send: func(n string, m Msg) bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			k := h.find(n)
			if k == nil {
				return false
			}
			k.guest.l.send(m)
			return true
		},
		all: func(m Msg) { m.From = h.name; h.others(nil, m) }}
}

// Poof ends the nest for everybody.
func (h *Host) Poof() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	h.ln.Close()
	h.desk.shares.Close()
	for _, k := range h.keys {
		if k.guest != nil {
			k.guest.l.send(Msg{T: "poof"})
			k.guest.l.close()
		}
		clear(k.secret[:])
		k.revoked = true
	}
	for _, w := range h.waiting {
		w.l.send(Msg{T: "no"})
		w.l.close()
	}
	h.mu.Unlock()
	time.Sleep(600 * time.Millisecond) // let the last words out
}
