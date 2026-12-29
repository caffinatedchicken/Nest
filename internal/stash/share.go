// Package stash is the only part of nest that touches the disk. Sharing
// reads inside the folders the owner chose. Saving writes only when somebody
// asked for a file. Nothing else in nest may open a file.
package stash

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Item is one line in a listing.
type Item struct {
	Name string `json:"n"`
	Dir  bool   `json:"d,omitempty"`
	Size int64  `json:"s,omitempty"`
}

const (
	Page  = 200
	Chunk = 48 << 10
)

var (
	ErrNone    = errors.New("no such file or folder")
	ErrTooMuch = errors.New("that is a whole drive, home or system folder")
	ErrTaken   = errors.New("that name is used")
	ErrName    = errors.New("bad name")
)

// Shares are the folders one person shows to the nest, read only.
type Shares struct {
	// Plain says whether a name can be shown safely. Others are left out.
	Plain func(string) bool
	mu    sync.Mutex
	roots map[string]*os.Root
}

// Add shows a folder under name. The real path is never told to anyone.
func (s *Shares) Add(dir, name string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ErrNone
	}
	if tooMuch(dir) {
		return ErrTooMuch
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for n := range s.roots {
		if strings.EqualFold(n, name) {
			return ErrTaken
		}
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	if s.roots == nil {
		s.roots = map[string]*os.Root{}
	}
	s.roots[name] = r
	return nil
}

// tooMuch stops somebody from sharing far more than they meant to.
func tooMuch(dir string) bool {
	same := func(a, b string) bool {
		if runtime.GOOS == "windows" {
			return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
		}
		return filepath.Clean(a) == filepath.Clean(b)
	}
	if same(filepath.Dir(dir), dir) { // D:\ or /
		return true
	}
	home, _ := os.UserHomeDir()
	conf, _ := os.UserConfigDir()
	bad := []string{home, filepath.Dir(home), os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramData"),
		"/etc", "/usr", "/var", "/root", "/home", "/boot", "/proc", "/sys", "/dev"}
	inside := []string{os.Getenv("SystemRoot"), conf, os.Getenv("LOCALAPPDATA"), "/etc", "/proc", "/sys", "/dev"}
	for _, b := range bad {
		if b != "" && b != "." && same(dir, b) {
			return true
		}
	}
	for _, b := range inside {
		if b == "" {
			continue
		}
		for d := dir; ; d = filepath.Dir(d) {
			if same(d, b) {
				return true
			}
			if same(d, filepath.Dir(d)) {
				break
			}
		}
	}
	return false
}

// Remove stops showing a folder.
func (s *Shares) Remove(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for n, r := range s.roots {
		if strings.EqualFold(n, name) {
			r.Close()
			delete(s.roots, n)
			return true
		}
	}
	return false
}

// open finds root and the path inside it. Hidden files and anything that
// tries to climb out do not exist.
func (s *Shares) find(p string) (*os.Root, string, error) {
	name, rest, _ := strings.Cut(strings.Trim(p, "/"), "/")
	s.mu.Lock()
	r := s.roots[name]
	s.mu.Unlock()
	if r == nil {
		return nil, "", ErrNone
	}
	if rest == "" {
		return r, ".", nil
	}
	if path.Clean(rest) != rest || !filepath.IsLocal(filepath.FromSlash(rest)) || strings.Contains(rest, "\\") {
		return nil, "", ErrNone
	}
	for _, seg := range strings.Split(rest, "/") {
		if !s.shown(seg) {
			return nil, "", ErrNone
		}
	}
	return r, rest, nil
}

func (s *Shares) shown(name string) bool {
	return utf8.ValidString(name) && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\") &&
		!strings.EqualFold(name, "desktop.ini") && !strings.EqualFold(name, "thumbs.db") && s.Plain(name)
}

// List gives up to Page items from number from, folders first.
func (s *Shares) List(p string, from int) (items []Item, more bool, err error) {
	if strings.Trim(p, "/") == "" {
		s.mu.Lock()
		for n := range s.roots {
			items = append(items, Item{Name: n, Dir: true})
		}
		s.mu.Unlock()
	} else {
		r, rest, err := s.find(p)
		if err != nil {
			return nil, false, err
		}
		f, err := r.Open(rest)
		if err != nil {
			return nil, false, ErrNone
		}
		defer f.Close()
		es, err := f.ReadDir(-1)
		if err != nil {
			return nil, false, ErrNone
		}
		for _, e := range es {
			if !s.shown(e.Name()) || !(e.IsDir() || e.Type().IsRegular()) { // no links, no devices
				continue
			}
			it := Item{Name: e.Name(), Dir: e.IsDir()}
			if fi, err := e.Info(); err == nil && !it.Dir {
				it.Size = fi.Size()
			}
			items = append(items, it)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Dir != items[j].Dir {
			return items[i].Dir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	if from < 0 || from >= len(items) {
		return nil, false, nil
	}
	items = items[from:]
	if len(items) > Page {
		return items[:Page], true, nil
	}
	return items, false, nil
}

// Read gives one piece of a file, with its size and time so the other end
// can see if it changed on the way.
func (s *Shares) Read(p string, off int64) (b []byte, size, mod int64, err error) {
	r, rest, err := s.find(p)
	if err != nil {
		return nil, 0, 0, err
	}
	if fi, err := r.Lstat(rest); err != nil || !fi.Mode().IsRegular() {
		return nil, 0, 0, ErrNone
	}
	f, err := r.Open(rest)
	if err != nil {
		return nil, 0, 0, ErrNone
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || off < 0 {
		return nil, 0, 0, ErrNone
	}
	b = make([]byte, Chunk)
	n, err := f.ReadAt(b, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, 0, errors.New("cannot read it")
	}
	return b[:n], fi.Size(), fi.ModTime().UnixNano(), nil
}

// Close stops showing everything.
func (s *Shares) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for n, r := range s.roots {
		r.Close()
		delete(s.roots, n)
	}
}

const (
	MaxFound = 200
	maxSeen  = 300_000
	maxDeep  = 25
)

// Find looks for names with all the words in them. A word may be in the
// folder names above, but at least one must be in the name itself, so a
// folder called badeand gives the folder and not a thousand lines. The
// answer has paths instead of names. more = there was more than could be told.
func (s *Shares) Find(query string, limit time.Duration) (out []Item, more bool) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil, false
	}
	end, seen := time.Now().Add(limit), 0
	s.mu.Lock()
	var names []string
	for n := range s.roots {
		names = append(names, n)
	}
	s.mu.Unlock()
	sort.Strings(names)
	var walk func(p string, deep int) bool
	walk = func(p string, deep int) bool {
		r, rest, err := s.find(p)
		if err != nil || deep > maxDeep {
			return true
		}
		f, err := r.Open(rest)
		if err != nil {
			return true
		}
		es, _ := f.ReadDir(-1)
		f.Close()
		sort.Slice(es, func(i, j int) bool { return es[i].Name() < es[j].Name() })
		for _, e := range es {
			if seen++; seen > maxSeen || (seen%256 == 0 && time.Now().After(end)) {
				more = true
				return false
			}
			if !s.shown(e.Name()) || !(e.IsDir() || e.Type().IsRegular()) {
				continue
			}
			full := p + "/" + e.Name()
			if hit(full, e.Name(), words) {
				if len(out) >= MaxFound {
					more = true
					return false
				}
				it := Item{Name: full, Dir: e.IsDir()}
				if fi, err := e.Info(); err == nil && !it.Dir {
					it.Size = fi.Size()
				}
				out = append(out, it)
			}
			if e.IsDir() && !walk(full, deep+1) {
				return false
			}
		}
		return true
	}
	for _, n := range names {
		if hit(n, n, words) {
			out = append(out, Item{Name: n, Dir: true})
		}
		if !walk(n, 0) {
			break
		}
	}
	return out, more
}

func hit(full, name string, words []string) bool {
	full, name = strings.ToLower(full), strings.ToLower(name)
	own := false
	for _, w := range words {
		if !strings.Contains(full, w) {
			return false
		}
		own = own || strings.Contains(name, w)
	}
	return own
}
