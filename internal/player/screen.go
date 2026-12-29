package player

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Screen is an mpv window that nest can ask and steer: only the picture, no
// frame around it.
type Screen struct {
	mu   sync.Mutex
	rw   io.ReadWriteCloser
	r    *bufio.Reader
	n    int
	cmd  *exec.Cmd
	Gone chan struct{} // closed when the window is
}

var ErrNeedMPV = errors.New("the cinema needs mpv")

var extra []string // for tests

func isMPV(p string) bool { return strings.HasPrefix(strings.ToLower(filepath.Base(p)), "mpv") }

// Screen opens the window, standing still at the start.
func (s *Stage) Screen(want string) (*Screen, error) {
	p := want
	if p == "" || !isMPV(p) {
		p = findMPV()
	}
	if p == "" {
		return nil, ErrNeedMPV
	}
	args := append([]string{"--pause=yes", "--border=no", "--force-window=yes", "--keep-open=yes", "--idle=no", "--save-position-on-quit=no", "--ordered-chapters=no",
		"--ytdl=no", "--input-terminal=no", "--terminal=no", "--force-media-title=" + s.title}, extra...)
	c := exec.Command(p)
	rw, err := dial(c, args, s.URL)
	if err != nil {
		return nil, err
	}
	sc := &Screen{rw: rw, r: bufio.NewReader(rw), cmd: c, Gone: make(chan struct{})}
	go func() { c.Wait(); close(sc.Gone) }()
	sc.ask("disable_event", "all")
	return sc, nil
}

// ask sends one command and waits for its answer. One at a time: on Windows
// the line to mpv cannot be read and written at once.
func (s *Screen) ask(args ...any) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	b, _ := json.Marshal(map[string]any{"command": args, "request_id": s.n})
	if _, err := s.rw.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	for {
		l, err := s.r.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		var a struct {
			ID    *int            `json:"request_id"`
			Err   string          `json:"error"`
			Data  json.RawMessage `json:"data"`
			Event string          `json:"event"`
		}
		if json.Unmarshal(l, &a) != nil || a.Event != "" || a.ID == nil || *a.ID != s.n {
			continue
		}
		if a.Err != "success" {
			return nil, errors.New(a.Err)
		}
		return a.Data, nil
	}
}

func (s *Screen) get(name string, v any) bool {
	d, err := s.ask("get_property", name)
	return err == nil && json.Unmarshal(d, v) == nil
}

// State is where the film is.
type State struct {
	Pos    float64
	Paused bool
	Busy   bool // waiting for the line, jumping, not loaded or at the end
}

func (s *Screen) State() State {
	var st State
	var cache, seeking, end bool
	if !s.get("time-pos", &st.Pos) || !s.get("pause", &st.Paused) {
		return State{Busy: true}
	}
	s.get("paused-for-cache", &cache)
	s.get("seeking", &seeking)
	s.get("eof-reached", &end)
	st.Busy = cache || seeking || end
	return st
}

func (s *Screen) Pause(p bool)     { s.ask("set_property", "pause", p) }
func (s *Screen) Seek(pos float64) { s.ask("seek", pos, "absolute+exact") }
func (s *Screen) Note(text string) { s.ask("show-text", text, 2500) }

// Close shuts the window.
func (s *Screen) Close() {
	// Ask first: what we started may be a small starter for the real mpv.
	go s.ask("quit")
	select {
	case <-s.Gone:
	case <-time.After(time.Second):
	}
	if s.cmd.Process != nil {
		s.cmd.Process.Kill()
	}
	select {
	case <-s.Gone:
	case <-time.After(2 * time.Second):
	}
	s.rw.Close()
}
