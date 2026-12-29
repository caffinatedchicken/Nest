package player

import (
	"bytes"
	"context"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// film makes a minute of test picture and sound, if ffmpeg is here.
func film(t *testing.T) []byte {
	t.Helper()
	if findMPV() == "" {
		t.Skip("no mpv here")
	}
	if b, err := os.ReadFile(os.Getenv("NEST_TEST_FILM")); err == nil {
		return b
	}
	f := filepath.Join(t.TempDir(), "x.mkv")
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=d=60:s=320x180:r=25", "-f", "lavfi", "-i", "sine=d=60", "-c:v", "mpeg4", "-g", "50", "-c:a", "libopus", f).CombinedOutput()
	if err != nil {
		t.Skip("no film: ", string(out))
	}
	b, _ := os.ReadFile(f)
	return b
}

type slow struct {
	*bytes.Reader
	wait time.Duration
}

func (s slow) Read(b []byte) (int, error) {
	time.Sleep(s.wait)
	return s.Reader.Read(b[:min(len(b), 48<<10)])
}

type seat struct {
	name string
	sc   *Screen
	hall *Hall
}

// Three real mpv windows, with a delay between them, and somebody pressing keys.
func TestCinema(t *testing.T) {
	b := film(t)
	extra = []string{"--vo=null", "--ao=null"}
	var mu sync.Mutex
	var seats []*seat
	var said []Beat
	stop := make(chan struct{})
	defer close(stop)
	sit := func(name string, start Beat) *seat {
		st, err := Open("kælke.mkv", b[:512], func(context.Context) io.ReadSeeker { return slow{bytes.NewReader(b), 5 * time.Millisecond} })
		if err != nil {
			t.Fatal(err)
		}
		sc, err := st.Screen("")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { sc.Close(); st.Close() })
		s := &seat{name: name, sc: sc}
		s.hall = NewHall(sc, name, start, func(b Beat) {
			mu.Lock()
			said = append(said, b)
			all := append([]*seat{}, seats...)
			mu.Unlock()
			t.Logf("%s: %+v", name, b)
			for _, o := range all {
				if o != s {
					time.AfterFunc(60*time.Millisecond, func() { o.hall.Hear(b) })
				}
			}
		})
		mu.Lock()
		seats = append(seats, s)
		mu.Unlock()
		go func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(Tick):
					s.hall.Step()
				}
			}
		}()
		return s
	}
	together := func(what string, paused bool, about float64) {
		t.Helper()
		var why string
		for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			why = ""
			lo, hi := math.Inf(1), math.Inf(-1)
			mu.Lock()
			all := append([]*seat{}, seats...)
			mu.Unlock()
			for _, s := range all {
				st := s.sc.State()
				if st.Busy || st.Paused != paused {
					why = s.name + " is not there"
				}
				lo, hi = min(lo, st.Pos), max(hi, st.Pos)
			}
			if hi-lo > 0.9 {
				why = "apart"
			}
			if about >= 0 && math.Abs(lo-about) > 1.5 {
				why = "wrong place"
			}
			if why == "" {
				t.Logf("%s: %.2f-%.2f", what, lo, hi)
				return
			}
		}
		t.Fatal(what, ": ", why)
	}
	first := Beat{N: 1, By: "anna", Paused: true}
	a, bent := sit("anna", first), sit("bent", first)
	together("lights down", true, 0)
	a.sc.ask("keypress", "SPACE") // as if somebody pressed it
	together("playing", false, -1)
	time.Sleep(2 * time.Second)
	bent.sc.ask("keypress", "SPACE")
	together("bent has to pee", true, -1)
	bent.sc.ask("keypress", "SPACE")
	together("bent is back", false, -1)
	a.sc.ask("seek", 30, "absolute")
	together("anna jumps", false, 31)
	bent.sc.ask("keypress", "LEFT")
	time.Sleep(700 * time.Millisecond)
	together("bent missed something", false, 28)
	c := sit("carl", Beat{N: 0, Paused: true})
	c.hall.Hear(a.hall.Now())
	together("carl comes late", false, -1)
	mu.Lock()
	n := len(said)
	mu.Unlock()
	time.Sleep(4 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if len(said) != n || n != 5 {
		t.Fatalf("%d beats, then %d; five were pressed", n, len(said))
	}
	c.sc.Close()
	select {
	case <-c.sc.Gone:
	default:
		t.Fatal("carl's window is still there")
	}
}

type fake struct{ st State }

func (f *fake) State() State   { return f.st }
func (f *fake) Pause(p bool)   { f.st.Paused = p }
func (f *fake) Seek(x float64) { f.st.Pos = x }

func TestHallRules(t *testing.T) {
	f := &fake{}
	var sent []Beat
	h := NewHall(f, "bent", Beat{N: 1, By: "anna"}, func(b Beat) { sent = append(sent, b) })
	clock := time.Now()
	h.now = func() time.Time { return clock }
	h.at = clock
	go1 := func(s float64) {
		clock = clock.Add(time.Duration(s * float64(time.Second)))
		if !f.st.Paused && !f.st.Busy {
			f.st.Pos += s
		}
		h.Step()
	}
	for range 40 {
		go1(0.25)
	}
	if len(sent) != 0 {
		t.Fatal("spoke without being asked", sent)
	}
	// The line is slow for four seconds: catch up, do not make others wait.
	f.st.Busy = true
	for range 16 {
		go1(0.25)
	}
	f.st.Busy = false
	for range 20 {
		go1(0.25)
	}
	if want := h.Now().Pos; len(sent) != 0 || math.Abs(f.st.Pos-want) > 0.3 {
		t.Fatal("did not catch up:", f.st.Pos, want, sent)
	}
	// Told something before the film is loaded: do it afterwards, and do not
	// make the others stop.
	late := &fake{st: State{Paused: true, Busy: true}}
	n := len(sent)
	l := NewHall(late, "carl", Beat{Paused: true}, func(b Beat) { sent = append(sent, b) })
	l.now = func() time.Time { return clock }
	l.Hear(Beat{N: 5, By: "anna", Pos: 20})
	late.st = State{Paused: true, Busy: true} // it was not listening
	clock = clock.Add(2 * time.Second)
	l.Step()
	late.st.Busy = false
	l.Step()
	clock = clock.Add(time.Second)
	late.st.Pos++
	l.Step()
	if len(sent) != n || late.st.Paused || math.Abs(late.st.Pos-23) > 0.1 {
		t.Fatal("late:", late.st, sent[n:])
	}
	// Old news and nonsense are ignored, a tie has one winner.
	for _, b := range []Beat{{N: 0, By: "z"}, {N: 1, By: "anna"}, {N: 9, Pos: math.NaN()}, {N: 9, Pos: -4}, {N: 9, Pos: 1e9}} {
		if h.Hear(b) {
			t.Error(b)
		}
	}
	if !h.Hear(Beat{N: 1, By: "carl", Pos: 100, Paused: true}) || f.st.Pos != 100 || !f.st.Paused {
		t.Error("tie", f.st)
	}
}
