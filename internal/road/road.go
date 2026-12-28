// Package road is the only place that knows how bytes travel. The rest of
// nest gets a net.Conn. Today there is one road, a VPN adapter; Tor can
// become another without touching rooms or chat.
package road

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Road opens doors and walks to them.
type Road interface {
	Listen(port uint16) (net.Listener, error)
	Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error)
}

var ErrNoVPN = errors.New("no VPN adapter is up")

// VPN sends everything from the address of one network adapter. The adapter
// is looked up every time, so a VPN that went down stops new connections
// instead of letting them out another way.
type VPN struct{ Adapter string }

var names = []string{"proton", "wireguard", "mullvad", "nordlynx", "wg", "tun", "vpn"}

// Find returns the name of the VPN adapter that is up: the one asked for, or
// the first with a name that looks like a VPN.
func Find(want string) (string, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, p := range names {
		for _, i := range ifs {
			n := strings.ToLower(i.Name)
			hit := strings.HasPrefix(n, p) || (len(p) > 3 && strings.Contains(n, p))
			if want != "" {
				hit = strings.EqualFold(i.Name, want)
			}
			if hit && i.Flags&net.FlagUp != 0 {
				if _, err := addrOf(i.Name); err == nil {
					return i.Name, nil
				}
			}
		}
	}
	return "", ErrNoVPN
}

func addrOf(name string) (netip.Addr, error) {
	i, err := net.InterfaceByName(name)
	if err != nil || i.Flags&net.FlagUp == 0 {
		return netip.Addr{}, ErrNoVPN
	}
	as, err := i.Addrs()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, a := range as {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLinkLocalUnicast() {
			return p.Addr(), nil
		}
	}
	return netip.Addr{}, ErrNoVPN
}

func (v VPN) Listen(port uint16) (net.Listener, error) {
	a, err := addrOf(v.Adapter)
	if err != nil {
		return nil, err
	}
	return net.Listen("tcp4", netip.AddrPortFrom(a, port).String())
}

func (v VPN) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	a, err := addrOf(v.Adapter)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 15 * time.Second, LocalAddr: net.TCPAddrFromAddrPort(netip.AddrPortFrom(a, 0))}
	return d.DialContext(ctx, "tcp4", to.String())
}

// Open uses whatever road the computer picks. For test servers only: the
// other end sees the real address.
type Open struct{}

func (Open) Listen(port uint16) (net.Listener, error) {
	return net.Listen("tcp4", netip.AddrPortFrom(netip.IPv4Unspecified(), port).String())
}
func (Open) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second}
	return d.DialContext(ctx, "tcp4", to.String())
}

// Outside asks Cloudflare which address the road comes out at. Only called
// when the host says yes to it.
func Outside(r Road) (netip.Addr, error) {
	c := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return r.Dial(ctx, netip.MustParseAddrPort("1.1.1.1:443"))
		}}}
	resp, err := c.Get("https://1.1.1.1/cdn-cgi/trace")
	if err != nil {
		return netip.Addr{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return netip.Addr{}, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if ip, ok := strings.CutPrefix(l, "ip="); ok {
			return netip.ParseAddr(strings.TrimSpace(ip))
		}
	}
	return netip.Addr{}, errors.New("no address in the answer")
}
