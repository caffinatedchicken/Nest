# Rules for anyone, human or AI, working on nest

- Nothing touches the disk. `TestNoFiles` checks the code for it; do not weaken it.
- No home-made cryptography. TLS 1.3, HMAC and PBKDF2 from Go's standard library.
- Never start, dial or listen without the VPN adapter unless `-uden-vpn` was given. No silent fallback.
- Only `internal/road` knows how bytes travel, so Tor can be added beside the VPN.
- Everything from others goes through `Clean` before it reaches a screen.
- Nobody is told who is inside before they are let in.
- Write what is tested and what is not. Linux is not evidence for Windows.
- Danish and English, always both.
