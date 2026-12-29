// Package room is the nest itself: the door, the guests and the chat. It
// keeps everything in memory and never writes a file.
package room

import (
	"bufio"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	mrand "math/rand/v2"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxLine = 32 << 10
	maxText = 2000
)

// Msg is one line on the wire, as JSON inside TLS 1.3.
type Msg struct {
	T     string   `json:"t"`
	From  string   `json:"f,omitempty"`
	Text  string   `json:"x,omitempty"`
	Name  string   `json:"n,omitempty"`
	Vhost string   `json:"v,omitempty"`
	Knows string   `json:"k,omitempty"`
	Word  string   `json:"w,omitempty"`
	List  []string `json:"l,omitempty"`
	FP    []byte   `json:"p,omitempty"`
	Who   []Person `json:"i,omitempty"`
	// An envelope between two guests. The host reads To and nothing else.
	To   string `json:"o,omitempty"`
	Conv []byte `json:"c,omitempty"`
	Data []byte `json:"d,omitempty"`
}

// The knock comes before TLS: 16 random bytes and proof of knowing a key.
// Anyone else who finds the port gets silence, not a certificate.
func knock(secret [16]byte) []byte {
	b := make([]byte, 16, 32)
	rand.Read(b)
	return append(b, proof(secret, b)...)
}

func proof(secret [16]byte, nonce []byte) []byte {
	m := hmac.New(sha256.New, secret[:])
	m.Write([]byte("nest knock 2"))
	m.Write(nonce)
	return m.Sum(nil)[:16]
}

// newDoor makes a throwaway identity that lives as long as the nest.
func newDoor() (*tls.Config, [16]byte, error) {
	var fp [16]byte
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fp, err
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, pub, priv)
	if err != nil {
		return nil, fp, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fp, err
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf}}}, fingerprint(leaf), nil
}

func fingerprint(c *x509.Certificate) (fp [16]byte) {
	s := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	copy(fp[:], s[:])
	return
}

var ErrWrongDoor = errors.New("the door is not the one in the key")

// rightDoor trusts exactly one certificate: the one the key was made with.
func rightDoor(want [16]byte) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, // checked below instead
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) != 1 {
				return ErrWrongDoor
			}
			got := fingerprint(s.PeerCertificates[0])
			if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
				return ErrWrongDoor
			}
			return nil
		}}
}

// link reads and writes messages. A slow or silent other end is dropped.
type link struct {
	c    net.Conn
	r    *bufio.Reader
	out  chan Msg
	done chan struct{}
	once sync.Once
}

func newLink(c net.Conn) *link {
	l := &link{c: c, r: bufio.NewReaderSize(c, maxLine), out: make(chan Msg, 1024), done: make(chan struct{})}
	go func() {
		defer l.c.Close()
		put := func(m Msg) bool {
			b, _ := json.Marshal(m)
			l.c.SetWriteDeadline(time.Now().Add(15 * time.Second))
			_, err := l.c.Write(append(b, '\n'))
			return err == nil
		}
		for {
			select {
			case m := <-l.out:
				if !put(m) {
					l.close()
					return
				}
			case <-l.done:
				for { // say the last words, then hang up
					select {
					case m := <-l.out:
						if !put(m) {
							return
						}
					default:
						// Hang up gently: closing at once could throw away
						// words that are still on their way.
						if t, ok := l.c.(*tls.Conn); ok {
							t.CloseWrite()
							time.Sleep(300 * time.Millisecond)
						}
						return
					}
				}
			}
		}
	}()
	return l
}

func (l *link) send(m Msg) {
	select {
	case <-l.done:
	case l.out <- m:
	default:
		l.close()
	}
}

func (l *link) close() { l.once.Do(func() { close(l.done) }) }

func (l *link) read(wait time.Duration) (Msg, error) {
	var m Msg
	l.c.SetReadDeadline(time.Now().Add(wait))
	b, err := l.r.ReadSlice('\n')
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

// Clean removes everything that could play tricks in a terminal: control
// characters, escape codes and characters that turn text around.
func Clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n':
			return ' '
		case r == utf8.RuneError, unicode.IsControl(r), unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp):
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

// GoodName allows a-z, æøå, digits and - _ so nobody can dress up as another
// with lookalike letters.
func GoodName(s string) bool { return good(s, 16, "") }

// GoodVhost is a name that may also have dots inside.
func GoodVhost(s string) bool {
	return good(s, 32, ".") && !strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") && !strings.Contains(s, "..")
}

func good(s string, max int, extra string) bool {
	n := utf8.RuneCountInString(s)
	return n > 0 && n <= max && strings.Trim(strings.ToLower(s), "abcdefghijklmnopqrstuvwxyzæøå0123456789-_"+extra) == "" &&
		!strings.ContainsFunc(strings.ToLower(s), func(r rune) bool {
			return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzæøå0123456789-_"+extra, r)
		})
}

var va = []string{"soggy", "waffle", "bacon", "tinfoil", "angry", "sleepy", "feral", "toasted", "wobbly", "lost", "secret", "retired", "caffeinated", "suspicious", "borrowed", "haunted"}
var vb = []string{"sheriff", "man", "toaster", "hen", "pigeon", "mayor", "gravy", "fridge", "submarine", "accountant", "goblin", "teapot", "trombone", "moose", "umbrella", "biscuit"}

// Vhost rolls the dice.
func Vhost() string { return va[mrand.IntN(len(va))] + "." + vb[mrand.IntN(len(vb))] }

// tail ties a name to its key, so two "soggy" are not the same soggy.
func tail(secret [16]byte) string {
	s := sha256.Sum256(append([]byte("nest tail 1"), secret[:]...))
	return strings.ToLower(base32.StdEncoding.EncodeToString(s[:3]))[:4]
}

func readFull(c net.Conn, n int, wait time.Duration) ([]byte, error) {
	b := make([]byte, n)
	c.SetReadDeadline(time.Now().Add(wait))
	_, err := io.ReadFull(c, b)
	return b, err
}
