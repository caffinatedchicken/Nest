# Status

## 0.2.1 (2026-12-29)

| Tested | Where | Result |
|---|---|---|
| Door, keys, coming back, stolen key, false host, port scanner, screen tricks, 16 guests | Linux with the race detector, and Windows (GitHub) | pass |
| Whispers: the host does not hear them, a changed envelope or a false key stops them, nobody can be impersonated, ten arriving at once | same | pass |
| Three people in real terminals, Danish and English, one crashing and coming back | Linux | pass |
| Refuses without a VPN | Linux | pass |
| 0.2.0 by the owner: host on Windows 11 behind ProtonVPN with port forwarding, guest on a Linux server in France without a VPN | the real internet | **got in.** The first try timed out; the owner was then told to allow the port in Windows Firewall |
| 0.2.0, host closes the window with the cross | same | **failed:** the guest saw "The line dropped", not POOF. 0.2.1 says goodbye when the window is closed. Tested on Linux with a closed terminal; the cross on a Windows window is **not run** |

0.1.0 cannot talk to 0.2.x.
