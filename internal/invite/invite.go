// Package invite packs everything a guest needs into one string, as with
// Mullvad: where the nest is, a secret, and a fingerprint of the right door.
package invite

import (
	"bytes"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"net/netip"
	"strings"
)

const prefix = "nest-"

var enc = base32.NewEncoding("abcdefghijkmnpqrstuvwxyz23456789").WithPadding(base32.NoPadding)

// Invite is one key for one person.
type Invite struct {
	Addr   netip.AddrPort
	Secret [16]byte
	Door   [16]byte // first half of SHA-256 over the host's public key
}

var ErrBad = errors.New("not a whole nest key")

// String gives the key as text. The last two bytes catch typing mistakes.
func (v Invite) String() string {
	ip := v.Addr.Addr().Unmap()
	kind := byte(1)
	if ip.Is6() {
		kind = 2
	}
	b := append([]byte{kind}, ip.AsSlice()...)
	b = binary.BigEndian.AppendUint16(b, v.Addr.Port())
	b = append(append(b, v.Secret[:]...), v.Door[:]...)
	sum := sha256.Sum256(b)
	s := enc.EncodeToString(append(b, sum[:2]...))
	var out []string
	for len(s) > 4 {
		out, s = append(out, s[:4]), s[4:]
	}
	return prefix + strings.Join(append(out, s), "-")
}

// Parse accepts the key with or without dashes, spaces and capital letters.
func Parse(s string) (Invite, error) {
	var v Invite
	s = strings.ToLower(strings.TrimSpace(s))
	s, ok := strings.CutPrefix(s, "nest")
	if !ok {
		return v, ErrBad
	}
	s = strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, s)
	b, err := enc.DecodeString(s)
	if err != nil || len(b) < 1 {
		return v, ErrBad
	}
	n := map[byte]int{1: 4, 2: 16}[b[0]]
	if n == 0 || len(b) != 1+n+2+16+16+2 {
		return v, ErrBad
	}
	body, sum := b[:len(b)-2], sha256.Sum256(b[:len(b)-2])
	if !bytes.Equal(sum[:2], b[len(b)-2:]) {
		return v, ErrBad
	}
	ip, _ := netip.AddrFromSlice(body[1 : 1+n])
	v.Addr = netip.AddrPortFrom(ip, binary.BigEndian.Uint16(body[1+n:]))
	copy(v.Secret[:], body[3+n:])
	copy(v.Door[:], body[19+n:])
	if v.Addr.Port() == 0 || ip.IsUnspecified() || ip.IsMulticast() {
		return v, ErrBad
	}
	return v, nil
}
