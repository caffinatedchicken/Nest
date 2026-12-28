# Ideas, held up against the code

From the owner's brainstorm with Codex (2026-12-29), reviewed against 0.1.0. Not a promise, not a deadline.

| Idea | Now | Verdict |
|---|---|---|
| The Nest Door | Key, proof, host's yes, lock to one person, key + word to return, take back | **Mostly there.** Missing: expiry, somebody other than the host opening |
| The Invisible Door | Silence without a key, no names before admission | **There.** Missing: a limit per address (only a total limit today) |
| The Host Is Not God | The host reads everything | **Next.** See below |
| Shared Stuff | – | **After that.** Read only first, one folder at a time |
| The Living Nest | The nest dies with the host | **Third.** Much easier once the host is only a postman |
| A Private Little Internet | Vhosts are only names | Later, on top of sharing |
| Distributed Trust, secret sharing | – | **Probably not needed.** See below |
| The Virtual LAN | – | Much later. Needs a network driver and administrator rights |
| The Nest Council | – | Only the panic vote. The rest is a board meeting |
| Kinds of Nests | – | When there is something to choose between |
| The Last Chicken | Everything is in memory and goes with the program | True for the host, not yet for "the last one" |

## The host as a postman

Every pair of guests opens an ordinary TLS 1.3 connection to each other *through* the host, and a message is sent once to each. The host carries sealed envelopes.

- No new cryptography, and no group key to rotate: whoever leaves is simply not written to any more.
- Sixteen people is at most 120 pairs. For chat that is nothing. Big files to everybody would cost more.
- **The hole:** the host introduces people to each other, so a *lying* host could sit in the middle. A *curious* one could not. Against the first: both screens show the same few words, and people read them aloud to each other.

## Why no secret sharing

It protects a secret that must survive. If the host only carries envelopes and everybody already knows everybody's fingerprint, a new host needs nothing that was hidden. There is no secret to split. It may come back for eggs, which stay after their owner has gone.

## Two hosts at once

The longest-staying guest who can be reached from outside takes over. If the line breaks down the middle, only the side with more than half goes on. In a nest of two that means poof, and that is fine.

## The VPN

Codex is right that sending from the VPN's address is not a kill switch. It should stop nest from going out another way, but this has not been measured on Windows. CLUCKIFY's lock can be put on top.
