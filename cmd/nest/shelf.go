package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/caffinatedchicken/nest/internal/room"
	"github.com/caffinatedchicken/nest/internal/stash"
)

// files handles everything about folders and settings, the same for host and
// guest. people gives the names of everybody else inside.
func (a *app) files(s string, sh *room.Shelf, people func() []string) bool {
	cmd, rest := command(s)
	if !strings.HasPrefix(cmd, "/") { // "yoink @anna/stuff" works without the slash
		if !strings.HasPrefix(rest, "@") {
			return false
		}
		cmd = "/" + cmd
		if !fetches(cmd) && !looks(cmd) {
			return false
		}
	}
	switch {
	case cmd == "/del" || cmd == "/share":
		a.share(rest, sh)
	case cmd == "/skjul" || cmd == "/unshare":
		if sh.Unshare(rest) {
			a.say(dim, "hidden", rest)
		} else {
			a.say(yellow, "nothere")
		}
	case looks(cmd):
		go a.look(rest, sh, people())
	case fetches(cmd):
		a.fetch(rest, sh)
	case cmd == "/søg" || cmd == "/soeg" || cmd == "/search" || cmd == "/find":
		go a.search(rest, sh, people())
	case cmd == "/spil" || cmd == "/play":
		go a.play(rest, sh)
	case cmd == "/bawkograf" || cmd == "/biograf" || cmd == "/biobawk" || cmd == "/cinema":
		go a.cinema(rest, sh)
	case cmd == "/med" || cmd == "/join":
		go a.join(sh)
	case cmd == "/spiller" || cmd == "/player":
		a.setPlayer(rest)
	case cmd == "/stop":
		a.halt()
		a.curtain()
		a.leaveShow(sh, false)
	case cmd == "/til" || cmd == "/to":
		if rest = unquote(rest); rest != "" {
			if p, err := filepath.Abs(rest); err == nil {
				a.mu.Lock()
				a.home = p
				a.mu.Unlock()
			}
		}
		a.say(dim, "home", a.where())
	case cmd == "/settings" || cmd == "/indstillinger":
		a.settings(rest)
	case cmd == "/firewall":
		a.firewall(rest)
	default:
		return false
	}
	return true
}

func looks(c string) bool { return c == "/kig" || c == "/look" || c == "/ls" || c == "/dir" }
func fetches(c string) bool {
	return c == "/yoink" || c == "/dl" || c == "/grab" || c == "/get" || c == "/hent"
}

func unquote(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) }

func (a *app) where() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.home == "" {
		a.home = stash.Home()
	}
	return a.home
}

func (a *app) share(rest string, sh *room.Shelf) {
	dir, name := rest, ""
	for _, as := range []string{" som ", " as "} {
		if i := strings.LastIndex(rest, as); i > 0 && room.GoodVhost(strings.TrimSpace(rest[i+len(as):])) {
			dir, name = rest[:i], strings.TrimSpace(rest[i+len(as):])
			break
		}
	}
	if dir = unquote(dir); dir == "" {
		a.say(dim, "sharehow")
		return
	}
	if name == "" {
		name = shareName(dir)
	}
	switch err := sh.Share(dir, name); {
	case err == nil:
		a.say(green, "shared", name)
	case errors.Is(err, stash.ErrTooMuch):
		a.say(red, "toomuch")
	case errors.Is(err, stash.ErrTaken):
		a.say(yellow, "sharetaken", name)
	case errors.Is(err, stash.ErrNone):
		a.say(yellow, "nodir")
	default:
		a.put(yellow + err.Error() + off)
	}
}

// shareName makes "Min Musik (2)" into "min-musik-2".
func shareName(dir string) string {
	base := strings.ToLower(filepath.Base(filepath.Clean(strings.ReplaceAll(dir, `\`, string(filepath.Separator)))))
	var b strings.Builder
	for _, r := range base {
		if room.GoodName(string(r)) {
			b.WriteRune(r)
		} else if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
			b.WriteByte('-')
		}
	}
	n := []rune(strings.Trim(b.String(), "-"))
	if len(n) > 32 {
		n = n[:32]
	}
	if len(n) == 0 {
		return "stuff"
	}
	return string(n)
}

func size(n int64) string {
	f, u := float64(n), 0
	for f >= 1000 && u < 4 {
		f, u = f/1000, u+1
	}
	if u == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, []string{"", "kB", "MB", "GB", "TB"}[u])
}

// target turns a number from the last list, or @name/path, into a target.
func (a *app) target(s string) string {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		if n >= 1 && n <= len(a.items) {
			return a.items[n-1]
		}
		return ""
	}
	return s
}

func (a *app) look(rest string, sh *room.Shelf, people []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var items, lines []string
	add := func(prefix string, l []stash.Item) {
		for _, it := range l {
			items = append(items, prefix+"/"+it.Name)
			line, right := it.Name, size(it.Size)
			if prefix != "" && !strings.Contains(prefix, "/") {
				line = prefix + "/" + it.Name
			}
			if it.Dir {
				line, right = line+"/", ""
			}
			if len(items) <= 300 {
				lines = append(lines, fmt.Sprintf("%s%4d%s  %s  %s%s%s", dim, len(items), off, line, dim, right, off))
			}
		}
	}
	if strings.TrimSpace(rest) == "" {
		for _, n := range people {
			if l, err := sh.Look(ctx, n, ""); err == nil {
				add("@"+n, l)
			}
		}
	} else {
		t := a.target(rest)
		name, p := room.Split(t)
		l, err := sh.Look(ctx, name, p)
		if err != nil {
			a.trouble(err)
			return
		}
		add(strings.TrimSuffix("@"+name+"/"+p, "/"), l)
	}
	if len(items) == 0 {
		a.say(dim, "empty")
		return
	}
	if n := len(items); n > 300 {
		lines = append(lines, fmt.Sprintf(a.text("more"), n-300))
	}
	a.mu.Lock()
	a.items = items
	a.mu.Unlock()
	a.put(strings.Join(lines, "\n"))
	a.say(dim, "looktip")
}

func (a *app) trouble(err error) {
	switch {
	case errors.Is(err, room.ErrNoSuch):
		a.say(yellow, "nobody")
	case errors.Is(err, stash.ErrNone):
		a.say(yellow, "nofile")
	case errors.Is(err, stash.ErrName):
		a.say(red, "oddname")
	case errors.Is(err, room.ErrSilent):
		a.say(yellow, "silent")
	case errors.Is(err, room.ErrChanged):
		a.say(yellow, "changed")
	case errors.Is(err, room.ErrMany):
		a.say(yellow, "many")
	case errors.Is(err, context.Canceled):
		a.say(dim, "stopped")
	default:
		a.put(yellow + err.Error() + off)
	}
}

func (a *app) fetch(rest string, sh *room.Shelf) {
	name, p := room.Split(a.target(rest))
	if name == "" || p == "" {
		a.say(dim, "fetchhow")
		return
	}
	home := a.where()
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	if a.cancel != nil {
		a.mu.Unlock()
		cancel()
		a.say(yellow, "busy")
		return
	}
	a.cancel = cancel
	a.idle = make(chan struct{})
	idle := a.idle
	a.mu.Unlock()
	a.say(dim, "fetching", "@"+name+"/"+p)
	go func() {
		defer close(idle)
		start, last, was := time.Now(), time.Now(), int64(0)
		var end room.Progress
		to, err := sh.Yoink(ctx, name, p, home, func(pr room.Progress) {
			end = pr
			if d := time.Since(last); d > 5*time.Second && pr.Bytes > 0 {
				a.say(dim, "progress", pr.Got*100/pr.Bytes, size(pr.Got), size(pr.Bytes), size(int64(float64(pr.Got-was)/d.Seconds())), room.Clean(pr.Now, 60))
				last, was = time.Now(), pr.Got
			}
		})
		cancel()
		a.mu.Lock()
		a.cancel = nil
		a.mu.Unlock()
		if err != nil {
			a.trouble(err)
			if end.Files > 0 {
				a.say(dim, "partly", end.Files, end.Total, to)
			}
			return
		}
		a.say(green, "got", end.Files, size(end.Got), time.Since(start).Round(100*time.Millisecond), to)
	}()
}

// halt stops a yoink and waits until the half file is gone.
func (a *app) halt() {
	a.mu.Lock()
	c, idle := a.cancel, a.idle
	a.mu.Unlock()
	if c != nil {
		c()
		select {
		case <-idle:
		case <-time.After(3 * time.Second):
		}
	}
}

func (a *app) settings(rest string) {
	what, to, _ := strings.Cut(strings.ToLower(rest), " ")
	on := to == "til" || to == "on"
	switch what {
	case "nørd", "noerd", "geek":
		if on || to == "fra" || to == "off" {
			a.plain.Store(!on)
		}
	case "sprog", "language":
		if w := map[string]words{"da": da, "en": en}[strings.TrimSpace(to)]; w != nil {
			a.w = w
		}
	}
	state := a.text("on")
	if a.plain.Load() {
		state = a.text("offw")
	}
	a.say(dim, "settings", state, a.text("lang"), a.where())
}
