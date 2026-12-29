// nest is an encrypted playground for a few people who know each other. It
// lives in memory and is gone when the host leaves. GPLv3.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/caffinatedchicken/nest/internal/invite"
	"github.com/caffinatedchicken/nest/internal/player"
	"github.com/caffinatedchicken/nest/internal/road"
	"github.com/caffinatedchicken/nest/internal/room"
	"golang.org/x/term"
)

const version = "0.5.0"

const (
	dim, bold, green, yellow, red, cyan, pink, off = "\x1b[90m", "\x1b[1m", "\x1b[32m", "\x1b[33m", "\x1b[31m", "\x1b[36m", "\x1b[35m", "\x1b[0m"
)

type app struct {
	mu      sync.Mutex
	plain   atomic.Bool // no Grog
	home    string      // where yoinked things land
	items   []string    // the last list, so a number is enough
	cancel  func()      // stops a yoink
	idle    chan struct{}
	stage   *player.Stage // what is playing
	player  string        // chosen by the user
	show    *show         // the film we are sitting in
	invited *show         // the film we were told about
	last    func()        // what to say if the window is closed
	t       *term.Terminal
	w       words
	road    road.Road
	shelf   *room.Shelf // the host's own
}

type stdio struct {
	io.Reader
	io.Writer
}

func (a *app) say(color, key string, v ...any) { a.put(color + fmt.Sprintf(a.text(key), v...) + off) }

func (a *app) text(key string) string {
	if a.plain.Load() {
		p := plainEn
		if a.w["lang"] == "da" {
			p = plainDa
		}
		if s := p[key]; s != "" {
			return s
		}
	}
	return a.w[key]
}
func (a *app) put(s string) { fmt.Fprint(a.t, strings.ReplaceAll(s, "\n", "\r\n")+"\r\n") }

// goodbye sets what happens if the window is closed, the SSH line drops or
// the computer shuts down.
func (a *app) goodbye(f func()) { a.mu.Lock(); a.last = f; a.mu.Unlock() }

// ask repeats a question until ok says the answer is fine.
func (a *app) ask(prompt, bad string, secret bool, ok func(string) bool) (string, error) {
	for {
		var s string
		var err error
		if secret {
			s, err = a.t.ReadPassword(prompt)
		} else {
			a.t.SetPrompt(prompt)
			s, err = a.t.ReadLine()
		}
		if err != nil && !errors.Is(err, term.ErrPasteIndicator) {
			return "", err
		}
		if s = strings.TrimSpace(s); ok(s) {
			return s, nil
		}
		if bad != "" {
			a.say(yellow, bad)
		}
	}
}

func main() {
	adapter := flag.String("adapter", "", "name of the VPN adapter / VPN-kortets navn")
	open := flag.Bool("uden-vpn", false, "no VPN: others see this machine's real address (for test servers)")
	inEnglish := flag.Bool("en", false, "English")
	inDanish := flag.Bool("da", false, "dansk")
	play := flag.String("player", "", "path of a media player / sti til en afspiller")
	plain := flag.Bool("plain", false, "no geekery / uden nørderi")
	flag.Parse()
	console()
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		fmt.Fprintln(os.Stderr, "nest needs a terminal window / nest skal køre i et terminalvindue")
		os.Exit(1)
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer term.Restore(fd, old)
	a := &app{t: term.NewTerminal(stdio{os.Stdin, os.Stdout}, ""), w: en}
	a.plain.Store(*plain)
	a.player = *play
	if (danish() || *inDanish) && !*inEnglish {
		a.w = da
	}
	sig := make(chan os.Signal, 1)
	// Windows calls the cross in the corner SIGTERM and gives a few seconds.
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	go func() {
		<-sig
		a.mu.Lock()
		f := a.last
		a.mu.Unlock()
		if f != nil {
			f()
		}
		term.Restore(fd, old)
		os.Exit(0)
	}()
	size := func() {
		if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
			a.t.SetSize(w, h)
		}
	}
	size()
	go func() {
		for range time.Tick(time.Second) {
			size()
		}
	}()
	a.put(bold + "\nnest " + version + off + "\n" + a.w["tag"] + "\n")
	if *open {
		a.road = road.Open{}
		a.say(red, "open")
	} else {
		name, err := road.Find(*adapter)
		if err != nil {
			a.say(red, "novpn")
			a.ask("Enter> ", "", false, func(string) bool { return true })
			return
		}
		a.road = road.VPN{Adapter: name}
		a.say(green, "vpn", name)
	}
	for {
		a.put("\n" + a.w["menu"])
		s, err := a.ask(a.w["pick"], "", false, func(string) bool { return true })
		if err != nil {
			return
		}
		switch strings.ToLower(s) {
		case "en":
			a.w = en
		case "da":
			a.w = da
		case "1":
			err = a.guest()
		case "2":
			err = a.host()
		case "0", "/slut", "/quit":
			return
		}
		if err != nil { // Ctrl+C or a closed window
			a.wipe()
			return
		}
	}
}

// wipe clears the window and its scrollback.
func (a *app) wipe() { a.t.SetPrompt(""); fmt.Fprint(os.Stdout, "\x1b[2J\x1b[3J\x1b[H") }

func (a *app) hello() (h room.Hello, err error) {
	if h.Name, err = a.ask(a.w["name"], "badname", false, room.GoodName); err != nil {
		return
	}
	dice := room.Vhost()
	h.Vhost, err = a.ask(fmt.Sprintf(a.w["vhost"], dice), "badvhost", false, func(s string) bool { return s == "" || room.GoodVhost(s) })
	if h.Vhost == "" {
		h.Vhost = dice
	}
	return
}

func (a *app) chat(kind, from, text string) {
	switch kind {
	case "say":
		a.put(dim + time.Now().Format("15:04 ") + off + cyan + "<" + from + "> " + off + text)
	case "me":
		a.put(dim + time.Now().Format("15:04 ") + off + yellow + "* " + from + " " + text + off)
	case "whisper", "whisperd":
		a.put(dim + time.Now().Format("15:04 ") + off + pink + fmt.Sprintf(a.text(kind), from, text) + off)
	}
}

// either handles /hvisk and /ord, which are the same for host and guest.
func (a *app) either(cmd, rest string, whisper func(string, string) (string, error), words func(string) (string, string, error)) bool {
	name, text, _ := strings.Cut(rest, " ")
	switch cmd {
	case "/hvisk", "/whisper", "/w", "/msg":
		if text = strings.TrimSpace(text); text == "" {
			return false
		}
		if t, err := whisper(name, text); err != nil {
			a.say(yellow, "nobody")
		} else {
			a.chat("whisperd", name, t)
		}
	case "/ord", "/words":
		if name == "" {
			return false
		}
		if mine, theirs, err := words(name); err != nil {
			a.say(yellow, "nobody")
		} else {
			a.say(cyan, "words", mine, name, theirs)
		}
	default:
		return false
	}
	return true
}

func command(s string) (cmd, rest string) {
	cmd, rest, _ = strings.Cut(s, " ")
	return strings.ToLower(cmd), strings.TrimSpace(rest)
}

// ---- guest ----

func (a *app) guest() error {
	var v invite.Invite
	if _, err := a.ask(a.w["key"], "badkey", false, func(s string) (ok bool) { var e error; v, e = invite.Parse(s); return e == nil }); err != nil {
		return err
	}
	h, err := a.hello()
	if err != nil {
		return err
	}
	if h.Knows, err = a.ask(a.w["knows"], "", false, func(string) bool { return true }); err != nil {
		return err
	}
	if h.Word, err = a.ask(a.w["word"], "badword", true, func(s string) bool { return len([]rune(s)) >= 4 && len(s) <= 200 }); err != nil {
		return err
	}
	a.t.SetPrompt("")
	lines, quit := make(chan string), make(chan error, 1)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			s, err := a.t.ReadLine()
			if err != nil && !errors.Is(err, term.ErrPasteIndicator) {
				quit <- err
				return
			}
			select {
			case lines <- s:
			case <-stop:
				return
			}
		}
	}()
	been, misses := false, 0
	for {
		if !been {
			a.say(dim, "knock")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		g, err := h.Knock(ctx, a.road, v)
		cancel()
		if err != nil {
			if errors.Is(err, room.ErrWrongDoor) {
				a.say(red, "door")
				return a.pause(lines, quit)
			}
			if misses++; !been || misses > 6 {
				if been {
					a.say(red, "gaveup")
				} else if errors.Is(err, io.EOF) {
					a.say(yellow, "no")
				} else {
					a.say(red, "fail", err)
				}
				return a.pause(lines, quit)
			}
		} else {
			end, err := a.talk(g, lines, quit, &been, &misses)
			if err != nil || end {
				if err == nil {
					return a.pause(lines, quit)
				}
				return err
			}
			if !been {
				a.say(yellow, "no")
				return a.pause(lines, quit)
			}
			a.say(yellow, "lost")
		}
		select {
		case <-time.After(time.Duration(2+3*misses) * time.Second):
		case err := <-quit:
			return err
		}
	}
}

// pause waits for Enter, so the reader is finished before the menu reads.
func (a *app) pause(lines chan string, quit chan error) error {
	a.t.SetPrompt("Enter> ")
	fmt.Fprint(a.t, "")
	select {
	case <-lines:
		a.wipe()
		return io.EOF
	case err := <-quit:
		return err
	}
}

// talk runs one connection. end = nothing more to come back to.
func (a *app) talk(g *room.Guest, lines chan string, quit chan error, been *bool, misses *int) (end bool, err error) {
	shelf := g.Shelf()
	leave := func() { a.leaveShow(shelf, true); a.curtain(); a.halt(); g.Leave() }
	defer leave()
	a.goodbye(leave)
	me, waiting := "", !*been
	for {
		select {
		case err := <-quit:
			return true, err
		case s := <-lines:
			s = strings.TrimSpace(s)
			cmd, rest := command(s)
			switch {
			case s == "":
			case cmd == "/slut" || cmd == "/quit":
				a.say(dim, "bye")
				return true, io.EOF
			case waiting:
				g.Answer(s)
			case cmd == "/hvem" || cmd == "/who":
				g.AskWho()
			case cmd == "/me" && rest != "":
				a.chat("me", me, g.Say("me", rest))
			case a.either(cmd, rest, g.Whisper, g.Words):
			case a.files(s, shelf, g.People):
			case strings.HasPrefix(cmd, "/"):
				if cmd != "/hjælp" && cmd != "/help" {
					a.say(yellow, "unknown")
				}
				a.say(dim, "ghelp")
			default:
				a.chat("say", me, g.Say("say", s))
			}
		case m, ok := <-g.In:
			if !ok {
				return false, nil
			}
			switch m.T {
			case "wait":
				a.say(dim, "wait")
			case "ask":
				a.say(yellow, "ask", m.Text)
				a.say(dim, "asktip")
			case "in":
				if !*been {
					a.wipe()
				}
				waiting, *been, *misses, me = false, true, 0, m.Name
				a.t.SetPrompt(green + me + "> " + off)
				a.say(green, "in", m.Text)
				a.say(dim, "who", strings.Join(m.List, "  "))
				a.say(dim, "ghelp")
			case "who":
				a.say(dim, "who", strings.Join(m.List, "  "))
			case "newkey":
				a.say(red, "newkey", m.From, m.Text)
			case "nopair":
				a.say(red, "nopair", m.From)
			case "say", "me", "whisper":
				a.chat(m.T, m.From, m.Text)
			case "took", "shares":
				a.say(dim, m.T, m.From, m.Text)
			case "show", "seat", "beat", "end":
				a.heard(shelf, m.From, m)
			case "join", "part":
				a.say(dim, m.T, m.From)
				if m.T == "join" {
					a.announce(shelf)
				}
			case "word":
				a.say(yellow, "wrong")
				return true, nil
			case "no":
				a.say(yellow, "no")
				return true, nil
			case "out", "poof":
				a.say(red, m.T)
				return true, nil
			}
		}
	}
}

// ---- host ----

func (a *app) host() error {
	var port uint16
	if _, err := a.ask(a.w["port"], "badport", false, func(s string) bool {
		n, err := strconv.ParseUint(s, 10, 16)
		port = uint16(n)
		return err == nil && n >= 1024
	}); err != nil {
		return err
	}
	var ip netip.Addr
	for !ip.IsValid() {
		s, err := a.ask(a.w["ip"], "badip", false, func(s string) bool { x, e := netip.ParseAddr(s); return s == "" || (e == nil && x.Is4()) })
		if err != nil {
			return err
		}
		if s != "" {
			ip = netip.MustParseAddr(s)
		} else if ip, err = road.Outside(a.road); err != nil {
			a.put(red + err.Error() + off)
			ip = netip.Addr{}
		} else {
			a.say(green, "asked", ip)
		}
	}
	h, err := a.hello()
	if err != nil {
		return err
	}
	ln, err := a.road.Listen(port)
	if err != nil {
		a.say(red, "listen", err)
		return nil
	}
	nest, err := room.Open(ln, netip.AddrPortFrom(ip, port), h.Name, h.Vhost, a.event)
	if err != nil {
		ln.Close()
		return err
	}
	a.wipe()
	a.t.SetPrompt(green + h.Name + "> " + off)
	a.say(green, "in", nest.Me())
	a.say(green, "ready")
	a.shelf = nest.Shelf()
	poof := func() { a.leaveShow(a.shelf, true); a.curtain(); a.halt(); nest.Poof() }
	a.goodbye(poof)
	a.say(dim, "fw")
	a.say(yellow, "see")
	for {
		s, err := a.t.ReadLine()
		if err != nil && !errors.Is(err, term.ErrPasteIndicator) {
			poof()
			return err
		}
		if a.order(nest, h.Name, strings.TrimSpace(s)) {
			a.say(red, "poof")
			a.say(dim, "grogpoof")
			poof()
			a.ask("Enter> ", "", false, func(string) bool { return true })
			return io.EOF
		}
	}
}

// order carries out one line from the host. true = close the nest.
func (a *app) order(nest *room.Host, me, s string) bool {
	cmd, rest := command(s)
	number := func() (int, string) {
		first, more, _ := strings.Cut(rest, " ")
		if n, err := strconv.Atoi(first); err == nil && n > 0 {
			return n, strings.TrimSpace(more)
		}
		return 0, rest
	}
	switch cmd {
	case "":
	case "/nøgle", "/noegle", "/key":
		note := room.Clean(rest, 32)
		if note == "" {
			a.say(dim, "hhelp")
			break
		}
		if nest.Taken(note) {
			a.say(yellow, "taken")
			break
		}
		k, err := nest.NewKey(note)
		if err != nil {
			a.say(yellow, "full")
			break
		}
		a.say(green, "given", note)
		a.put(bold + k + off)
	case "/ja", "/yes", "/nej", "/no":
		n, _ := number()
		yes := cmd == "/ja" || cmd == "/yes"
		if nest.Answer(n, yes) != nil {
			a.say(yellow, "nosuch")
		} else if yes {
			a.say(dim, "grogyes")
		} else {
			a.say(dim, "grogno")
		}
	case "/spørg", "/spoerg", "/ask":
		n, q := number()
		if q == "" || nest.Ask(n, q) != nil {
			a.say(yellow, "nosuch")
		}
	case "/smid", "/kick":
		if nest.Kick(rest) != nil {
			a.say(yellow, "notfound")
		} else {
			a.say(dim, "kicked", rest)
		}
	case "/hvem", "/who":
		a.say(dim, "who", strings.Join(nest.Who(), "  "))
	case "/me":
		if t := nest.Say("me", rest); t != "" {
			a.chat("me", me, t)
		}
	case "/slut", "/quit":
		return true
	default:
		if a.either(cmd, rest, nest.Whisper, nest.Words) || a.files(s, a.shelf, nest.People) {
			break
		}
		if strings.HasPrefix(cmd, "/") {
			if cmd != "/hjælp" && cmd != "/help" {
				a.say(yellow, "unknown")
			}
			a.say(dim, "hhelp")
			break
		}
		if t := nest.Say("say", s); t != "" {
			a.chat("say", me, t)
		}
	}
	return false
}

func (a *app) event(e room.Event) {
	switch e.Kind {
	case "knock":
		a.say(dim, "grogknk")
		a.say(yellow, "knocker", e.K.ID, e.K.Note, e.K.Name, e.K.Vhost, e.K.Knows)
		if e.K.AlsoWaiting {
			a.say(red, "twice")
		}
		if e.K.Again {
			a.say(red, "again")
		}
	case "answer":
		a.say(yellow, "answer", e.K.ID, e.Text)
	case "gone":
		a.say(dim, "gone", e.K.ID)
	case "badword":
		a.say(red, "hbad", e.Who)
	case "took", "shares":
		a.say(dim, e.Kind, e.Who, e.Text)
	case "show", "seat", "beat", "end":
		a.heard(a.shelf, e.Who, e.M)
	case "join", "back", "part":
		a.say(dim, e.Kind, e.Who)
		if e.Kind != "part" {
			a.announce(a.shelf)
		}
		if e.Kind == "back" && !e.Same {
			name, _, _ := strings.Cut(e.Who, "@")
			a.say(red, "newkey", name, e.Text)
		}
	default:
		a.chat(e.Kind, e.Who, e.Text)
	}
}
