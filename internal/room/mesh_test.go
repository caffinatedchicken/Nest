package room

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWordList(t *testing.T) {
	seen := map[string]bool{}
	for _, w := range list {
		if seen[w] || strings.ToLower(w) != w {
			t.Error(w)
		}
		seen[w] = true
	}
	if len(list) != 256 {
		t.Fatal(len(list))
	}
}

func TestWhisper(t *testing.T) {
	r := open(t)
	a, _ := r.letIn("A", "anna", "pizza")
	b, _ := r.letIn("B", "bent", "pizza")
	c, _ := r.letIn("C", "carl", "pizza")
	next(t, a, "join")
	next(t, a, "join")
	r.event("join")
	if _, err := a.Whisper("bent", "grog has a silly hat"); err != nil {
		t.Fatal(err)
	}
	if m := next(t, b, "whisper"); m.From != "anna" || m.Text != "grog has a silly hat" {
		t.Fatal(m)
	}
	// Then something to all three, so the whisper would have arrived first.
	a.Say("say", "hello all")
	next(t, c, "say", "whisper")
	next(t, b, "say", "whisper")
	for {
		e := <-r.ev
		if strings.Contains(e.Text, "silly hat") {
			t.Fatal("the host heard a whisper")
		}
		if e.Kind == "say" {
			break
		}
	}
	// To and from the host.
	a.Whisper("HOST", "psst")
	if e := r.event("whisper"); e.Who != "anna" || e.Text != "psst" {
		t.Fatal(e)
	}
	if _, err := r.h.Whisper("carl", "psst"); err != nil {
		t.Fatal(err)
	}
	if m := next(t, c, "whisper"); m.From != "host" {
		t.Fatal(m)
	}
	// Both see the same words for both ends.
	am, ab, _ := a.Words("bent")
	bm, ba, _ := b.Words("anna")
	hm, ha, _ := r.h.Words("anna")
	_, ah, _ := a.Words("host")
	if am != ba || ab != bm || ha != am || hm != ah || am == bm || len(strings.Fields(am)) != 6 {
		t.Fatalf("%q %q %q %q %q %q", am, ab, bm, ba, hm, ah)
	}
}

// A host that puts words in somebody's mouth is shown as itself.
func TestHostCannotForge(t *testing.T) {
	r := open(t)
	a, _ := r.letIn("A", "anna", "pizza")
	r.letIn("B", "bent", "pizza")
	r.h.others(nil, Msg{T: "say", From: "bent", Text: "I owe grog money"})
	if m := next(t, a, "say"); m.From != "host" {
		t.Fatal("forged as", m.From)
	}
	r.h.others(nil, Msg{T: "newkey", From: "bent", Text: "fake"})
	r.h.Say("say", "end")
	next(t, a, "say", "newkey")
}

func TestReconnectKeepsKey(t *testing.T) {
	r := open(t)
	a, _ := r.letIn("A", "anna", "pizza")
	v := r.key("B")
	hi := &Hello{Name: "bent", Vhost: "a.b", Word: "pizza"}
	b := knockAs(t, r, hi, v)
	r.h.Answer(r.event("knock").K.ID, true)
	next(t, b, "in")
	next(t, a, "join")
	b.l.c.Close()
	next(t, a, "part")
	b = knockAs(t, r, hi, v)
	next(t, b, "in")
	next(t, a, "join", "newkey")
	b.Whisper("anna", "back")
	next(t, a, "whisper", "newkey")
	if e := r.event("back"); !e.Same {
		t.Fatal("same program, but called a new key")
	}
	// Program closed and opened: new key, and everybody is told.
	b.l.c.Close()
	next(t, a, "part")
	b = knockAs(t, r, &Hello{Name: "bent", Vhost: "a.b", Word: "pizza"}, v)
	next(t, b, "in")
	if m := next(t, a, "newkey"); m.From != "bent" {
		t.Fatal(m)
	}
	if e := r.event("back"); e.Same {
		t.Fatal("new key not noticed by the host")
	}
}

func TestEverybodyAtOnce(t *testing.T) {
	r := open(t)
	const n = 10
	gs := make([]*Guest, n)
	for i := range gs {
		gs[i] = r.knock(r.key(fmt.Sprint("k", i)), fmt.Sprint("g", i), "pizza")
	}
	for range gs {
		go r.h.Answer(r.event("knock").K.ID, true)
	}
	var wg sync.WaitGroup
	for i, g := range gs {
		next(t, g, "in")
		wg.Add(1)
		go func() {
			defer wg.Done()
			heard := map[string]bool{}
			end := time.After(20 * time.Second)
			for len(heard) < n-1 {
				select {
				case m, ok := <-g.In:
					if !ok || m.T == "nopair" || m.T == "newkey" {
						t.Errorf("g%d: %v %+v", i, ok, m)
						return
					}
					if m.T == "whisper" {
						if m.Text != "from "+m.From {
							t.Error(m)
						}
						heard[m.From] = true
					}
				case <-end:
					t.Errorf("g%d heard only %v", i, heard)
					return
				}
			}
		}()
	}
	for len(r.h.Who()) < n+1 {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	for i, g := range gs {
		for j := range gs {
			if i != j {
				if _, err := g.Whisper(fmt.Sprint("g", j), fmt.Sprint("from g", i)); err != nil {
					t.Error(i, j, err)
				}
			}
		}
	}
	wg.Wait()
}

// wire joins two meshes and lets the test see and change the envelopes.
func wire(t *testing.T, touch func(Msg) Msg) (a, b *mesh, ai, bi *Ident, got chan Msg) {
	ai, _ = NewIdent()
	bi, _ = NewIdent()
	got = make(chan Msg, 20)
	pass := func(from string, to **mesh) func(Msg) {
		return func(m Msg) { m = touch(m); m.To = from; (*to).envelope(m) }
	}
	a = newMesh(ai, map[string][]byte{}, pass("a", &b), func(m Msg) { got <- m })
	b = newMesh(bi, map[string][]byte{}, pass("b", &a), func(m Msg) { got <- m })
	t.Cleanup(func() { a.close(); b.close() })
	return
}

func TestEnvelopesAreSealed(t *testing.T) {
	var mu sync.Mutex
	var seen []byte
	a, b, ai, bi, got := wire(t, func(m Msg) Msg { mu.Lock(); seen = append(seen, m.Data...); mu.Unlock(); return m })
	b.add(Person{ID: "a", Name: "anna", FP: ai.FP}, false)
	a.add(Person{ID: "b", Name: "bent", FP: bi.FP}, true)
	a.to("b", Msg{T: "whisper", From: "somebody else", Text: "the gravy is a lie"})
	if m := <-got; m.Text != "the gravy is a lie" || m.From != "anna" {
		t.Fatal(m)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 500 || bytes.Contains(seen, []byte("gravy")) {
		t.Fatal("envelope can be read, or nothing was sent:", len(seen))
	}
}

func TestLyingPostman(t *testing.T) {
	quiet := func(got chan Msg) {
		t.Helper()
		for end := time.After(2 * time.Second); ; {
			select {
			case m := <-got:
				if m.T == "whisper" {
					t.Fatal("a whisper went through a false key:", m)
				}
			case <-end:
				return
			}
		}
	}
	// He announces his own key as Bent's.
	a, b, ai, _, got := wire(t, func(m Msg) Msg { return m })
	false_, _ := NewIdent()
	b.add(Person{ID: "a", Name: "anna", FP: ai.FP}, false)
	a.add(Person{ID: "b", Name: "bent", FP: false_.FP}, true)
	a.to("b", Msg{T: "whisper", Text: "secret"})
	quiet(got)
	// He changes one bit in an envelope.
	n := 0
	var mu sync.Mutex
	a, b, ai, bi, got := wire(t, func(m Msg) Msg {
		mu.Lock()
		defer mu.Unlock()
		if n++; n > 2 && len(m.Data) > 40 {
			m.Data = bytes.Clone(m.Data)
			m.Data[30] ^= 1
		}
		return m
	})
	b.add(Person{ID: "a", Name: "anna", FP: ai.FP}, false)
	a.add(Person{ID: "b", Name: "bent", FP: bi.FP}, true)
	a.to("b", Msg{T: "whisper", Text: "secret"})
	quiet(got)
}
