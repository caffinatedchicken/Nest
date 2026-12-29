# Status

## 0.5.0 (2026-12-29)

| Tested | Where | Result |
|---|---|---|
| Door, keys, coming back, stolen key, false host, port scanner, screen tricks, 16 guests | Linux with the race detector, and Windows (GitHub) | pass |
| Whispers: the host does not hear them, a changed envelope or a false key stops them, nobody can be impersonated, ten arriving at once | same | pass |
| Three people in real terminals, Danish and English, one crashing and coming back | Linux | pass |
| Sharing: climbing out with `..`, links, `file:stream`, device names, whole drives; a folder of files byte for byte; stop, leave and change halfway | Linux with the race detector, and Windows (GitHub) | pass |
| Search; playing from afar with jumping back and forth; the player's address is closed to others; playlists in disguise refused | same | pass |
| BAWKOGRAF: three real mpv 0.37 windows without a screen, keys pressed by a script: start, pause, jump, latecomer, leaving | Linux, and Windows (GitHub, newest mpv) | in step, under half a second apart |
| BAWKOGRAF on a real screen with sound, over the internet; `/play` with VLC | – | **not run** |
| Files between Windows and Linux over ProtonVPN, `/firewall` | – | **not run** |
| Refuses without a VPN | Linux | pass |
| 0.2.0 by the owner: host on Windows 11 behind ProtonVPN with port forwarding, guest on a Linux server in France without a VPN | the real internet | **got in.** The first try timed out; the owner was then told to allow the port in Windows Firewall |
| 0.2.0, host closes the window with the cross | same | **failed:** the guest saw "The line dropped", not POOF. 0.2.1 says goodbye when the window is closed. **The owner tried again with 0.2.1: POOF.** |

Only the same 0.x can talk to each other.
