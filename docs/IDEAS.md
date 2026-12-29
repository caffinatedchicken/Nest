# Ideas, held up against the code

From the owner's brainstorm with Codex (2026-12-29), reviewed against the code, updated for 0.3.0. Not a promise, not a deadline.

| Idea | Now | Verdict |
|---|---|---|
| The Nest Door | Key, proof, host's yes, lock to one person, key + word to return, take back | **Mostly there.** Missing: expiry, somebody other than the host opening |
| The Invisible Door | Silence without a key, no names before admission | **There.** Missing: a limit per address (only a total limit today) |
| The Host Is Not God | Whispers are sealed, nobody can be impersonated | **There in 0.2.0.** See below |
| Shared Stuff | Read-only folders, fetch files or whole folders, stop, no half files | **There in 0.3.0.** Missing: only for some people, upload, resume |
| The Living Nest | The nest dies with the host | **Next.** Much easier now the host is only a postman |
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
- Everybody has a key of their own for as long as their program stays in the nest, so a new host cannot come up with a false Lars. A changed key is announced to all.
- **The hole:** the host introduces people to each other, so a *lying* host could sit in the middle. A *curious* one could not. Against the first: words made from each one's own key, read aloud.
- Six words, not four. With four, a false host could try keys on an ordinary computer until the words fitted. Six is 48 bits, and there is one evening to do it in.
- The host is also a person in the room, so talk to everybody is not hidden from the host. That is not a flaw in the envelopes; it is what being in the room means.

## Why no secret sharing

It protects a secret that must survive. If the host only carries envelopes and everybody already knows everybody's fingerprint, a new host needs nothing that was hidden. There is no secret to split. It may come back for eggs, which stay after their owner has gone.

## Two hosts at once

Codex's point: twenty seconds without a line must not make three people think they are all the host.

- First everybody tries the old host for a minute.
- Then the longest-staying guest who can be reached from outside asks for votes. Everybody signs one vote per round with their own key.
- A new host must show signed votes from more than half of the last list everybody agreed on. No proof, no host.
- An old host that comes back and sees a newer round becomes a guest.
- In a nest of two nobody can be more than half: it stops and waits until they find each other again.

**Something neither of us had said:** to be reachable, a possible new host must give the others its VPN address and port *beforehand*. So only those who say yes to it can be next, and the program must tell them what it shows.

## The window

The owner's sketch (2026-12-29), with a piece of CluckingFiles in it:

```
[ files ]          [ main window ]             [ music, video, whatever ]
  *.*                chat n stuff n what ever    abba on pan flute - argh! (live)
```

- The left pane is **one tree** with the people as its roots, not two panes as in CluckingFiles. You always see whose folder you are in and how you got there:

```
▾ lars
    ▸ music
    ▾ films
        ▸ old stuff
        ▾ winter
            sick sledding video.mkv
▸ mette
```

- One search field above the tree. `/search` does the asking already, since 0.4.0.
- A branch is fetched when it is opened, never before. Open branches stay open for the evening. Somebody who leaves takes their branch along.
- A real Windows window with three panes. The terminal stays, for servers and for those who like it.
- The engine is the same: `internal/room` does not know what a screen is.
- **Play without taking home.** Files are already fetched piece by piece from anywhere in the file, so a player can ask for the piece it needs, and nothing lands on the disk. **There in 0.4.0:** `/play NO` gives a player on the same computer an address that only works from there, and only until the nest is gone.

## The BAWKOGRAF

**There in 0.5.0.** The owner's idea and name. Not screen sharing, on purpose: a screen tells on you, a film does not. There is no projectionist; the hall agrees on one beat (where the film is, and whether it stands still), and the newest wins.

## DiscoLanTek

The owner's idea and name (2026-12-29): one plays, the others sit back and listen, and chat.

- Same engine as the BAWKOGRAF, with two changes: a **queue** of tracks instead of one film, and only the **DJ** can stop and skip.
- `/wish 7` puts something from anybody's shelf in front of the DJ, who may say no.
- `/dj mette` hands over the headphones. If the DJ leaves, the queue plays on.
- **Jukebox**, the owner's picture of it: the host has a player running, and everybody searches and adds to the queue, from their own shelves or anybody's. With a DJ, wishes wait for a yes; without one, they go straight in, one from each person in turn.
- **The host is the master**: skip, clear one person's tracks, hand over the controls, and a longest length. Anything longer waits for the host's yes.
- **BAWK FM as the voice between tracks.** The simplest way that keeps every app on its own feet: BAWK FM puts finished clips in a folder, and the jukebox plays one every few tracks. nest needs to know nothing about how they were made. Only clips made for guests: the private ones about parcels and calendars stay at home.
- **MANTRA as the player**, if it one day can open an address on the same computer. That is a wish to its own maker, not something to build from here.
- Whoever leaves takes their tracks along. The queue greys them out and goes on.
- **Talking with a headset** belongs to the evening, but it is a big thing of its own: sound in and out, a codec, echo, and the music must duck when somebody speaks.
- The next track is fetched while this one plays, so there is no gap.

## The countdown

`/ready`: Grog counts to three and everybody presses play at their own place, for things that nest does not and shall not carry. Nothing is sent but the numbers.

## A shelf of BAWK apps

The owner's brainstorm (2026-12-29): the whole BAWK family from inside the nest, one click each. Every app still stands alone; no account, nothing forced.

- **Signatures first.** A checksum shows a file arrived whole, not who made it. A button that fetches and runs programs is the best target there is, so it waits for signed releases (ReleaseForge) and refuses anything unsigned.
- nest goes nowhere on the internet by itself today, except asking for its own address when told to. A shelf would change that, so: only on a click, and only through the VPN.
- **Through CLUCKIFY when it is there** (the owner's wish): its filter and kill switch then cover the download too. If CLUCKIFY is chosen and does not answer, nothing is fetched. Never a quiet way around it.
- Never apps shared by a guest. That is exactly how somebody would dress up a bad one.
- It is the same thing as The Coop in CLUCKIFY's roadmap. Build it once and let both use it.

## The guestbook

*A nest must be able to die without the friendship doing so.* A small sealed file you may choose to take home.

- It would be the first thing nest ever writes to the disk. So only on a command, never by itself.
- It says who your friends are. That is the most sensitive thing in the whole nest.
- Names alone are no use, since anybody can call themselves Lars. To know him again, he needs a lasting key that vouches for tonight's new one. That key also ties his evenings together, so it must be his own choice.

## The VPN

Codex is right that sending from the VPN's address is not a kill switch. It should stop nest from going out another way, but this has not been measured on Windows. CLUCKIFY's lock can be put on top.

Through CLUCKIFY's proxy: a **guest** only calls out, so that can become a second road beside the VPN. It needs CLUCKIFY to allow the nest's port, which strict profiles (80 and 443 only) do not. A **host** is called from outside, and a proxy only carries what goes out, so the host still stands on the VPN itself.
