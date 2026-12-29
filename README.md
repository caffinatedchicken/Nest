# nest

**An encrypted playground for a few people who know each other.** Somebody opens a nest, hands out keys, and when the host leaves it was never there. Part of the BAWK Collective.

*Dansk: En krypteret legeplads for folk, der kender hinanden. Programmet taler dansk.*

> **0.5.0.** Rooms, keys, the door, chat, whispers, shared folders, search, play and the BAWKOGRAF. Made for friends and family. **Nobody outside the project has reviewed the security, so do not trust it with anything dangerous.**

## An evening

1. **Host:** turn on a VPN with port forwarding (tested idea: ProtonVPN), start `nest`, choose 2, type the port number.
2. `/key Lars` gives one long string. Send it to Lars somewhere safe.
3. **Lars:** any VPN, start `nest`, choose 1, paste the key. Name, vhost, *who do you know here?*, and a word of his own.
4. The host sees the answer and says `/yes`, `/no` or `/ask what did we eat last time?`
5. `/quit` as host: poof, for everybody.

## Stuff

```
/share D:\music            everybody sees @you/music, read only, never D:\
/look                      what does everybody share?
yoink @lars/music/tyske kirke slagere - vol.4 (flac)
/yoink 3                   or just the number from the list
/search duck               at everybody's place at once
/play 3                    in mpv or VLC, without taking it home
/play stop
```

`yoink`, `grab`, `dl` and `get` are the same. Things land in `Downloads/nest` (`/to FOLDER` changes it). Nothing is written over, opened or run. Half files are thrown away. On Windows, files are marked as coming from outside, so Windows warns before running one.

**Search** runs on each person's own computer; nobody sends out a list of everything they have.

**Play** gives mpv or VLC an address that works only on your computer, for that one file, until you stop or the nest is gone. nest writes nothing, but a player may keep a cache or history of its own. Playlists cannot be played, because they could send the player out on the internet past your VPN.

## The BAWKOGRAF

`/bawkograf 3` shows a film to everybody at the same time. The others type `/join`; nothing opens by itself. Only the picture, no frame, no desktop.

Everybody's own [mpv](https://mpv.io) fetches the file, so the quality is the file's own. Space stops and starts it for all, the arrow keys jump for all, `q` walks out. Whoever comes late lands in the right place. Whoever has a slow line catches up without stopping the others. It is not screen sharing: only a film somebody shares in the nest.

Too geeky? `/settings geek off`, or start with `nest -plain`.

A key works for one person for as long as the nest lives. Key + word lets them back in if their line drops.

## What it does

- Refuses to start without a VPN adapter, and sends everything from that adapter's address
- TLS 1.3 from Go's standard library; the key holds the fingerprint of the host's door, so a false host is caught before anything is sent
- Whoever finds the port without a key gets silence
- Guests see each other's vhost, never an address
- **The host is a postman.** Every pair of guests has its own TLS 1.3 line, carried through the host. `/whisper mette ...` cannot be read by the host, and the host cannot say anything in another's name
- `/words mette` shows six words for each of you. Read them aloud on the phone: if they match, nobody is in between
- If somebody comes back with a new key, everybody is told
- Writes no logs, settings or history. The only thing it ever writes is a file you ask for yourself. The window is cleared at the end
- Files between two guests go in the same sealed envelopes as whispers
- A shared folder cannot be climbed out of. Hidden files and links are left out, and a whole drive, home or system folder is refused

## What it does not do

- **The host is in the room**, so what is said to everybody is also said to the host. The host sees who whispers to whom, when and how much, but not what.
- The host introduces guests to each other, so a host that *lies* could sit in between until somebody compares words.
- The host sees the addresses guests come from (their VPN's, if they use one).
- Anybody inside can take a screenshot, and keep what they fetched.
- It does not scan files. Know who you yoink from.
- Windows may leave traces of its own (page file, hibernation, Prefetch, clipboard history). Run it in Windows Sandbox if that matters.
- The network can see that you use *something* encrypted, when and how much.
- When the host gets a new VPN address or port, the old keys are dead.
- IPv4 only.

## Next eggs

Things on `.nest` addresses, eggs that stay when you go, moving to a new host, Tor. More in [docs/IDEAS.md](docs/IDEAS.md).

## Build and test

`go build ./cmd/nest` and `go test ./cmd/... ./internal/...`. Only dependency: Go's own `x/term` and `x/sys`, included in `third_party/` (BSD-3-Clause). For test servers without a VPN: `nest -uden-vpn`, which shows the machine's real address to the others.

GPLv3.
