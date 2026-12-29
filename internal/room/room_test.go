package room

import (
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/caffinatedchicken/nest/internal/invite"
	"github.com/caffinatedchicken/nest/internal/road"
)

type rig struct {
	t  *testing.T
	h  *Host
	ev chan Event
}

func open(t *testing.T) *rig {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, ev: make(chan Event, 200)}
	r.h, err = Open(ln, ln.Addr().(*net.TCPAddr).AddrPort(), "host", "tin.man", func(e Event) { r.ev <- e })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.h.Poof)
	return r
}

func (r *rig) key(note string) invite.Invite {
	r.t.Helper()
	s, err := r.h.NewKey(note)
	if err != nil {
		r.t.Fatal(err)
	}
	v, err := invite.Parse(s)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func (r *rig) event(kind string) Event {
	r.t.Helper()
	for {
		select {
		case e := <-r.ev:
			if e.Kind == kind {
				return e
			}
		case <-time.After(5 * time.Second):
			r.t.Fatalf("no %q event", kind)
		}
	}
}

func (r *rig) knock(v invite.Invite, name, word string) *Guest {
	r.t.Helper()
	g, err := (&Hello{Name: name, Vhost: "waffle.sheriff", Knows: "the bacon guy", Word: word}).Knock(context.Background(), road.Open{}, v)
	if err != nil {
		r.t.Fatal(err)
	}
	return g
}

// next waits for a message of one kind and fails on anything in not.
func next(t *testing.T, g *Guest, kind string, not ...string) Msg {
	t.Helper()
	for {
		select {
		case m, ok := <-g.In:
			if !ok {
				t.Fatalf("line closed while waiting for %q", kind)
			}
			if m.T == kind {
				return m
			}
			for _, n := range not {
				if m.T == n {
					t.Fatalf("got %q while waiting for %q", n, kind)
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %q", kind)
		}
	}
}

func (r *rig) letIn(note, name, word string) (*Guest, invite.Invite) {
	r.t.Helper()
	v := r.key(note)
	g := r.knock(v, name, word)
	r.h.Answer(r.event("knock").K.ID, true)
	next(r.t, g, "in")
	return g, v
}

func TestEvening(t *testing.T) {
	r := open(t)
	lars := r.key("Lars")
	g := r.knock(lars, "soggy", "pizza")
	k := r.event("knock").K
	if k.Note != "Lars" || k.Knows != "the bacon guy" || k.Vhost != "waffle.sheriff" {
		t.Fatalf("%+v", k)
	}
	next(t, g, "wait", "in", "who")
	r.h.Ask(0, "what did we eat?")
	if m := next(t, g, "ask"); m.Text != "what did we eat?" {
		t.Fatal(m)
	}
	g.Answer("tacos")
	if e := r.event("answer"); e.Text != "tacos" {
		t.Fatal(e)
	}
	if len(r.h.Who()) != 1 {
		t.Fatal("in before the host said yes")
	}
	if err := r.h.Answer(0, true); err != nil {
		t.Fatal(err)
	}
	in := next(t, g, "in")
	if !strings.HasPrefix(in.Text, "soggy@waffle.sheriff~") || len(in.List) != 2 {
		t.Fatalf("%+v", in)
	}
	b, _ := r.letIn("Mette", "SOGGY", "word2")
	if m := next(t, g, "join"); !strings.HasPrefix(m.From, "SOGGY2@") {
		t.Fatal("two people with one name: ", m.From)
	}
	g.Say("say", "hello")
	if m := next(t, b, "say"); m.From != "soggy" || m.Text != "hello" {
		t.Fatal(m)
	}
	r.h.Say("say", "welcome")
	next(t, g, "say")
	next(t, b, "say")
	b.Leave()
	next(t, g, "part")
	if _, err := g.Whisper("SOGGY2", "x"); err == nil {
		t.Fatal("whispered to somebody who left")
	}
	r.h.Poof()
	next(t, g, "poof")
}

func TestComingBack(t *testing.T) {
	r := open(t)
	g, v := r.letIn("Lars", "soggy", "pizza")
	g.l.c.Close() // wifi coughs
	r.event("part")
	g = r.knock(v, "someoneelse", "pizza")
	if m := next(t, g, "in", "wait"); m.Name != "soggy" {
		t.Fatal("came back as", m.Name)
	}
	r.event("back")
	// The same person again before the old line is noticed as dead.
	g2 := r.knock(v, "soggy", "pizza")
	next(t, g2, "in")
	if n := len(r.h.Who()); n != 2 {
		t.Fatal("who:", n)
	}
	// Somebody who only has the string.
	for i := 0; i < 2; i++ {
		next(t, r.knock(v, "thief", "guess"), "word", "in", "wait")
		r.event("badword")
	}
	thief := r.knock(v, "thief", "guess")
	if k := r.event("knock").K; !k.Again {
		t.Fatal("third wrong word must reach the host with a warning")
	}
	next(t, thief, "wait", "in")
	r.h.Answer(0, false)
	next(t, thief, "no", "in")
	g2.Say("say", "still here")
	r.event("say")
	// Even the right word needs the host now.
	next(t, r.knock(v, "soggy", "pizza"), "wait", "in")
}

func TestSameKeyTwice(t *testing.T) {
	r := open(t)
	v := r.key("Lars")
	a := r.knock(v, "lars", "pizza")
	ka := r.event("knock").K
	b := r.knock(v, "lars", "burger")
	kb := r.event("knock").K
	if ka.AlsoWaiting || !kb.AlsoWaiting {
		t.Fatal("host must be told two people hold one key")
	}
	r.h.Answer(ka.ID, true)
	next(t, a, "in")
	r.h.Answer(kb.ID, true)
	next(t, b, "no", "in")
}

func TestNoKillsKey(t *testing.T) {
	r := open(t)
	v := r.key("Lars")
	g := r.knock(v, "x", "pizza")
	r.event("knock")
	r.h.Answer(0, false)
	next(t, g, "no", "in")
	if _, err := (&Hello{Name: "x", Vhost: "a.b", Word: "pizza"}).Knock(context.Background(), road.Open{}, v); err == nil {
		t.Fatal("a refused key still opens")
	}
}

func TestKick(t *testing.T) {
	r := open(t)
	g, v := r.letIn("Lars", "soggy", "pizza")
	if r.h.Kick("nobody") == nil || r.h.Kick("lars") != nil {
		t.Fatal("kick")
	}
	next(t, g, "out")
	if _, err := (&Hello{Name: "soggy", Vhost: "a.b", Word: "pizza"}).Knock(context.Background(), road.Open{}, v); err == nil {
		t.Fatal("a dead key still opens")
	}
}

// Whoever finds the port without a key gets no byte back.
func TestSilenceForStrangers(t *testing.T) {
	r := open(t)
	v := r.key("Lars")
	v2 := v
	v2.Secret[0] ^= 1
	for name, b := range map[string][]byte{
		"web":       []byte("GET / HTTP/1.1\r\nHost: x\r\nUser-Agent: scanner\r\n\r\n"),
		"wrong key": knock(v2.Secret),
		"tls":       append([]byte{0x16, 3, 1, 2, 0, 1, 0, 1, 0xfc, 3, 3}, make([]byte, 200)...),
	} {
		c, err := net.Dial("tcp4", v.Addr.String())
		if err != nil {
			t.Fatal(err)
		}
		c.Write(b)
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		got, _ := io.ReadAll(c)
		if len(got) != 0 {
			t.Fatalf("%s: answered %q", name, got)
		}
		c.Close()
	}
	select {
	case e := <-r.ev:
		t.Fatalf("stranger made an event: %+v", e)
	default:
	}
}

// A false host in the middle must not get the name, the answer or the word.
func TestFalseDoor(t *testing.T) {
	r := open(t)
	fake := open(t)
	v := r.key("Lars")
	fake.key("x")
	fake.h.mu.Lock()
	fake.h.keys[0].secret = v.Secret // the worst case: it even knows the secret
	fake.h.mu.Unlock()
	v.Addr = fake.h.addr
	_, err := (&Hello{Name: "soggy", Vhost: "a.b", Knows: "k", Word: "pizza"}).Knock(context.Background(), road.Open{}, v)
	if err == nil || !strings.Contains(err.Error(), ErrWrongDoor.Error()) {
		t.Fatal("walked through a false door:", err)
	}
	select {
	case e := <-fake.ev:
		t.Fatalf("false host learned something: %+v", e)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestScreenTricks(t *testing.T) {
	r := open(t)
	a, _ := r.letIn("A", "aa", "pizza")
	b, _ := r.letIn("B", "bb", "pizza")
	next(t, a, "join")
	a.Say("say", "\x1b[2J\x1b]0;hi\x07 red\u202Egnp.exe\u200b\r\nline")
	if m := next(t, b, "say"); m.Text != "[2J]0;hi redgnp.exe line" {
		t.Fatalf("%q", m.Text)
	}
	a.Say("say", strings.Repeat("<", 9000))
	if m := next(t, b, "say"); len(m.Text) != maxText {
		t.Fatal(len(m.Text))
	}
	for s, ok := range map[string]bool{"soggy": true, "Bjørn-2": true, "": false, "hоst": false /* Cyrillic о */, "a b": false, "a@b": false, "\x1bx": false, "a.b": false, strings.Repeat("a", 17): false} {
		if GoodName(s) != ok {
			t.Errorf("%q: %v", s, !ok)
		}
	}
	for s, ok := range map[string]bool{"bacon.man.23": true, ".a": false, "a..b": false, "a.": false, "x": true} {
		if GoodVhost(s) != ok {
			t.Errorf("%q: %v", s, !ok)
		}
	}
	for i := 0; i < 200; i++ {
		if v := Vhost(); !GoodVhost(v) {
			t.Fatal(v)
		}
	}
}

func TestFullHouseAndRace(t *testing.T) {
	r := open(t)
	var gs []*Guest
	for i := 0; i < maxGuests; i++ {
		g, _ := r.letIn(string(rune('a'+i)), "g", "pizza")
		gs = append(gs, g)
	}
	if _, err := r.h.NewKey("one more"); err != ErrFull {
		t.Fatal(err)
	}
	if n := len(r.h.Who()); n != maxGuests+1 {
		t.Fatal(n)
	}
	for _, g := range gs {
		go g.Say("say", "all at once")
	}
	for i := 0; i < maxGuests; i++ {
		r.event("say")
	}
}

// Nothing touches the disk except internal/stash, and that only writes when
// somebody yoinks. So the rest of the code may not even have the words for it.
func TestNoFiles(t *testing.T) {
	// internal/player starts mpv or VLC, never a fetched file, and opens the
	// line to mpv, which Windows spells like a file.
	player := regexp.MustCompile(`"os/exec"|os\.OpenFile\(pipe, os\.O_RDWR, 0\)`)
	bad := regexp.MustCompile(`os\.(Open|OpenRoot|ReadFile|Create|OpenFile|WriteFile|Mkdir|MkdirAll|MkdirTemp|CreateTemp|Rename)|"log"|"log/slog"|"os/exec"`)
	n := 0
	for _, dir := range []string{"..", "../../cmd"} {
		filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
			if err == nil && strings.HasSuffix(p, ".go") && !strings.Contains(filepath.ToSlash(p), "/stash/") && !strings.HasSuffix(p, "_test.go") {
				b, _ := os.ReadFile(p)
				n++
				if strings.Contains(filepath.ToSlash(p), "/player/") {
					b = player.ReplaceAll(b, nil)
				}
				if m := bad.Find(b); m != nil {
					t.Errorf("%s: %s", p, m)
				}
			}
			return nil
		})
	}
	if n < 7 {
		t.Fatal("looked at", n, "files")
	}
}

func TestInvite(t *testing.T) {
	v := invite.Invite{Addr: netip.MustParseAddrPort("193.29.107.110:46363")}
	v.Secret[3], v.Door[15] = 7, 9
	s := v.String()
	for _, x := range []string{s, strings.ToUpper(s), " " + strings.ReplaceAll(s, "-", " ") + "\n", strings.ReplaceAll(s, "-", "")} {
		if got, err := invite.Parse(x); err != nil || got != v {
			t.Fatalf("%q: %v", x, err)
		}
	}
	for i := 5; i < len(s); i++ {
		if s[i] == '-' {
			continue
		}
		c := byte('a')
		if s[i] == 'a' {
			c = 'b'
		}
		if got, err := invite.Parse(s[:i] + string(c) + s[i+1:]); err == nil && got != v {
			t.Errorf("typing mistake at %d went through", i)
		}
	}
	for _, x := range []string{"", "nest", "nest-", "nest-aaaa", s[:len(s)-1], s + "a", "hest" + s[4:]} {
		if _, err := invite.Parse(x); err == nil {
			t.Errorf("%q accepted", x)
		}
	}
	t.Log(len(s), s)
}

func TestRoad(t *testing.T) {
	if _, err := road.Find("no such adapter"); err != road.ErrNoVPN {
		t.Fatal(err)
	}
	if _, err := (road.VPN{Adapter: "gone0"}).Dial(context.Background(), netip.MustParseAddrPort("1.1.1.1:443")); err != road.ErrNoVPN {
		t.Fatal("dialled without the VPN:", err)
	}
	if _, err := (road.VPN{Adapter: "gone0"}).Listen(4444); err != road.ErrNoVPN {
		t.Fatal(err)
	}
}

func knockAs(t *testing.T, r *rig, hi *Hello, v invite.Invite) *Guest {
	t.Helper()
	g, err := hi.Knock(context.Background(), road.Open{}, v)
	if err != nil {
		t.Fatal(err)
	}
	return g
}
