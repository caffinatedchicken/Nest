# Rules for anyone, human or AI, working on nest

- Only `internal/stash` touches the disk: it reads inside folders the owner shared, and writes only what somebody asked to fetch. `TestNoFiles` checks the rest of the code; do not weaken it. No settings file, no log.
- Names and sizes from others are hostile until `Safe` and `Clean` have seen them. Never open or run a fetched file. `internal/player` may start a media player, only with an address on this computer.
- No home-made cryptography. TLS 1.3, HMAC and PBKDF2 from Go's standard library.
- Never start, dial or listen without the VPN adapter unless `-uden-vpn` was given. No silent fallback.
- Only `internal/road` knows how bytes travel, so Tor can be added beside the VPN.
- Everything from others goes through `Clean` before it reaches a screen.
- Nobody is told who is inside before they are let in.
- Write what is tested and what is not. Linux is not evidence for Windows.
- Danish and English, always both. Geeky by default, but everything must also make sense with `-plain`.
