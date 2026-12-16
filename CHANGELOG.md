# Changelog

Versions follow [semantic versioning](https://semver.org). What two ends of a
tunnel need in common is not the release number but the **wire protocol
version** they settle on in the handshake; `-version` on any command prints
both.

## 1.0.0-rc.2.5 — 2026-12-16

rc.2.1 with what has been mended since, and the last package before rc.3.
Wire protocol 1; nothing changes between the ends. An rc.2.5 end and an
rc.2.1 end were run against each other both ways: over UDP in packets and in
streams, under TCP headers (`-transport faketcp`), and over the TCP listener.

rc.3 will carry streams in another way, and its streams will need rc.3 at
both ends. What changes the wire waits for it; this release is repairs.

### Fixed

- **An idle stream connection kept a processor busy.** With a keepalive set,
  a connection whose last stream had closed woke again at once, over and
  over, until the idle timeout closed it two minutes on; a client between
  links, with no packet size to send by, did the same. rc.2 and rc.2.1 have
  this. On a real path, an idle rc.2.1 client on a machine of two processors
  took 40 s of processor time in 30 s; this one takes 0.03 s.
- **Behind a limiter that drops what is over its rate, a stream sent several
  times what arrived.** The rate estimate held the limiter's saved-up burst
  for ten rounds, the copies of twice-lost data went besides what the pacing
  allowed, and the loss this made read as the path's own, to be made up for
  with more. The estimate now comes down when a startup has overrun its
  path, copies have an allowance, and loss that rises with the rate is told
  from loss that does not. On a real path limited to about 9 Mbit/s the
  server put 2.6 to 3.1 bytes on the wire for each byte of a 14 MB download
  that arrived, and now puts 1.7 to 1.9; the download takes as long as it
  did.
- **A connection's first responses waited for lost packets.** The repairs
  that go after a burst are sized by the loss the connection has seen, and
  that measure took some five responses to form; until then a 64 kB response
  that lost a packet near its end waited a round trip for it, or a probe
  timeout. The measure is now the mean of what has been seen so far. On the
  same real path, of the first six responses of a new connection, over four
  connections: 19 of 24 took more than 450 ms before, 7 of 24 now, four of
  those the very first, which nothing protects yet.
- **A client that came back did not start from what the path had shown.** A
  connection from an address the server has measured starts near the rate it
  remembers. On a path losing a fifth of its packets the start was judged
  against no loss at all and taken back every time, and the measures kept
  were five seconds old. In a lab path (60 Mbit/s, 220 ms, 18 % loss) the
  first 3 s after a reconnect carried 5.7 to 11.5 MB before and 8.7 to
  12.3 MB now; a first connection carries 4.3 to 5.3 MB.
- **ProbeRTT did not end.** The rate control's state for measuring the round
  trip anew, once entered, kept the sender at half its window for good. It
  was entered seldom, which is why it went unseen: a stream sent at a
  twentieth of the path's rate whose records, ten seconds in, arrived 800 ms
  late and stayed so. (Found here and, independently, by aborkun in pull
  request 5.)
- **On a fast path, reordering was sent again as loss.** Packets that arrive
  out of order, as those spread over several paths do, widen the loss
  thresholds once the first ones found lost turn up. With more than 128
  packets to a round trip none was seen to turn up, and once the thresholds
  had narrowed again they stayed narrow. A transfer at 40 Mbit/s over two
  paths 15 ms apart fell to half its rate for five seconds in every twenty,
  sending 21.8 MB for 12.5 MB read; it now holds 38 to 41 Mbit/s throughout.
  (Pull request 6, by aborkun.)
- **A stream's end, lost, waited a round trip more than it had to.** A probe
  timeout passed over an end that had gone with no bytes and sent a PING in
  its place. Over a round trip of 200 ms the far end read such an end 815 ms
  after it was written, and now reads it after 615 ms. (Pull request 7, by
  aborkun.)
- **The record of what was sent forgot at random.** Each packet sent on a
  path is noted, so that a report of how it fared gives a round trip. The
  notes were a map that, once full, dropped one at random at every send: a report 5,000 packets behind found its packet's note 65 % of
  the time. They are now the last 16,384 sends, each in its place, and a
  send costs 12 ns where it cost 80. (Reported, with the remedy, by aborkun
  in pull request 3.)
- **Calibration took chance for a drop window where much is lost.** A size
  was held to be dropped when two requests of three probes each brought
  nothing, which at high loss happens to sizes the path passes. It is now
  held so when the loss measured in the same flights no longer explains it.
  Over 50,000 simulated runs at each loss: one wrong answer in 1,200 at 20 %,
  one in a hundred at 30 % and one in nineteen at 40 % before; none at 20 %,
  one in 50,000 at 30 % and one in 4,300 at 40 % now.
- **Packages.** The winget manifests put the folder on PATH, so that the
  panel finds its libraries; Chocolatey versions carry no dot in the
  pre-release label (`1.0.0-rc2-5`), and its manifests a title, an icon and
  links to the documentation.

### Changed

- **Warnings at start.** Every command says so when it runs the wire to or
  from another machine without `-obfs`, and `tsubasa-tun` when an option is
  set that its mode does not read (issue 2).
- **`tsubasa-tun -h` lists the options by the mode that reads them:** both,
  the client only, the server only (issue 2).
- **CONTRIBUTING.md** says what a change from outside should come with and
  on what terms it is taken; the pull request form asks for the same.

### Added after the tag

- **An adapter on macOS.** `tsubasa-tun` and yamabiko had none there. The
  device is a utun, the routes go through the routing socket as on FreeBSD,
  and the resolvers are set with `networksetup`. Tested on a Mac as root:
  a packet out of the device and one back into it; the address, a split
  tunnel's routes, the IPv6 sink and the resolvers made and taken out;
  yamabiko's adapter mode end to end. It is in the tree after the tag
  `v1.0.0-rc.2.5`: yamabiko's macOS archives are built from there, and this
  release's own macOS archive, built from the tag, has the relays alone.

## 1.0.0-rc.2.1 — 2026-12-15

rc.2 with one fault of its streams mended, found by measuring it on a path at
its worst. Wire protocol 1; nothing changes between the ends.

### Fixed

- **Streams stood still on a path losing a fifth of its packets.** A download
  through `-streams` over a long path that lost 15 to 30 % of its packets
  stopped for seconds at a time, the sending end's processor fully busy and
  almost nothing sent: sizing the repairs for the end of a burst, and keeping
  count of the bytes to send again, each took time that grew with the loss.
  Both are done in a few microseconds now. Measured again on such a path,
  three downloads that had been 51, 29 and 1.2 Mbit/s were 54, 49 and
  58 Mbit/s.

## 1.0.0-rc.2 — 2026-12-14

The second release candidate. Wire protocol 1, as before: an rc.1 end and an
rc.2 end work together, and what is new is used only where both ends have it.

### New

- **Streams.** With `-streams` on a `tsubasa-tun` server, a client's TCP
  connections no longer travel as packets inside the tunnel: each ends at the
  client, crosses the tunnel as a reliable stream, and is opened again by the
  server, which also resolves the name. One layer does the retransmitting
  instead of two stacked ones. The stream layer paces by the path's measured
  rate, tells random loss from congestion, repairs the ends of bursts on
  arrival instead of a round trip later, and resumes a path it has used
  before at the rate it had, also for a client that comes back from another
  address of the same network. yamabiko uses streams where the server offers
  them; `streams.tcp = false` keeps TCP in packets. UDP stays in packets,
  where loss recovery protects it (`streams.udp = true` sends it as
  unprotected datagrams on the stream connection instead; in our
  measurements that lost more).
- **FreeBSD.** `tsubasa-tun` and `yamabiko` run on FreeBSD (tun(4), the
  routing socket, pf for `-gateway`, resolvconf), with an rc.d script.
  Tried in a FreeBSD 14.5 virtual machine; yamabiko's limits there are in
  its README.
- **An exit at an IPv6 address.** A client reaches its server over IPv6 and
  keeps that address off the tunnel.
- **`-reorder-hold`** on `tsubasa-tun` sets how long the receiver holds the
  packets behind a missing one (40 ms by default). The README now says what
  that hold costs when packets are lost, and when to turn it off.
- **Packages.** Manifests for winget, Chocolatey, FreeBSD ports, Nixpkgs and
  Termux are in `packaging/`, rendered from a release's archives; Windows
  archives are zip files.

### Fixed

- **Socket buffers on FreeBSD and macOS.** A wire socket asked for 8 MiB and
  these systems refuse a request over their limit outright, which left the
  42 KB default: bursts overflowed it. The request now steps down until it
  is taken.
- **Forward error correction** could build repair packets that were not
  independent of each other when a generation needed many, so that some
  losses it had paid to repair stayed lost.
- **Windows: routes made on an adapter that is not connected.** The gateway
  the split routes go by was chosen among the default routes by interface
  metrics that were read wrongly, and a disconnected adapter that still had
  a default route (Wi-Fi switched off) could win. The routes that keep
  servers and direct networks off the tunnel were then made on it and had no
  effect: that traffic went through the tunnel, and a session opened after
  the first (a reconnect, another path) ran inside the tunnel it belonged
  to. The metrics are read rightly, a connected adapter comes first, and a
  client's sockets are bound to the way out besides.
- **Two `-gateway` servers on one host** (Linux). Where NAT is set with nft,
  the second to start removed the first one's rule, and whichever stopped
  first took the other's with it; with nft or iptables, the first to stop
  turned IP forwarding off under the one still running. Each now has a
  table of its own, and forwarding stays on while another gateway is up.

### Coming from rc.1

Nothing to do. A server gains streams with `-streams`; without it everything
is carried as in rc.1.

## 1.0.0-rc.1 — 2026-12-12

The first release candidate. Until now tsubasa was developed without
releases; this is the point at which its wire protocol gets a number and a
promise.

It is released under the PolyForm Noncommercial License 1.0.0: free to use,
change and pass on for any noncommercial purpose; commercial use needs a
licence from the author (see the README).

### What 1.x promises

- **Wire protocol 1.** Any two 1.x builds work together. A later 1.x build may
  add optional parts; they are announced in the handshake as capabilities and
  used only when both ends have them, so a build without one loses nothing it
  had. A change an older build would misread takes a new protocol version,
  and when two ends share none, both logs say which versions the other speaks.
- **Flags and config keys** of `tsubasa-server`, `tsubasa-client`,
  `tsubasa-middle`, `tsubasa-tun` and `yamabiko` keep their names and meaning.
  New ones may be added.
- **Not covered:** anything marked experimental below, and the Go packages
  under `internal/`, which are not an API.

### What is in it

- **The tunnel.** UDP reshaped so that no datagram lands in a path's
  packet-length drop window, with the window and the path MTU found at run
  time; optional obfuscation of the wire; a fake-TCP wire (Linux) and a
  TCP/TLS stream fallback for paths that scrub UDP; chained relays.
- **Loss recovery without retransmitting the stream.** Forward error
  correction whose redundancy follows the measured loss, and repair requests
  for what it could not rebuild. Over a path losing one datagram in eight it
  delivered all but 0.05 %, for 1.47 bytes on the wire per application byte
  against a plain tunnel's 1.20.
- **A VPN and a client.** `tsubasa-tun` carries IP; `yamabiko` adds a split
  tunnel (domestic addresses direct, the rest through the tunnel), a local
  SOCKS/HTTP proxy
  mode that needs no administrator rights, per-application routing, a local
  control plane and a desktop GUI. On Windows and Linux.
- **Several paths under one session** (`-paths N`). A client opens N sockets
  to its server; routers send different source ports over different links,
  and those links lose differently. Each end measures every path from the
  other's reports and sends on the ones that lose least. Over a real
  international path a single flow lost 21 % of an echo test and eight paths
  1.6 %.
- **Keys.** A password becomes the key through Argon2id; each client of a
  server can have a password of its own, bound to the addresses it may use.
  A server answers nothing it cannot authenticate, and the time it will spend
  finding that out is bounded. After the handshake every session moves to keys
  that also rest on ML-KEM-768, so that a recorded session stays closed to
  someone who later breaks X25519 and learns the password.
- **A written protocol.** `PROTOCOL.md` specifies the wire: the handshake, the
  packet format, every frame, the exchange above.

### Experimental

- **`-cc`, congestion control.** Paces on the queueing delay towards the
  peer. In loopback tests it fills bottlenecks from 60 KB/s to 8 MB/s and
  keeps the delay near its minimum; it has not been measured under load on a
  real long path. Off by default.
- **`yamabiko`'s `direct` bucket in per-application routing.** The least
  proven path of the client; see yamabiko's limits.

### Known limitations

The *Limitations* section of `docs/how-it-works.md` is the full list. Two
that a first user meets:

- `yamabiko`'s tunnel carries IPv4. While it is up, IPv6 is refused so that
  applications fall back; on Windows a TCP connection learns of the refusal
  after about two seconds (the system's own retries), and a UDP application
  is not told at all and has to time out.
- The handshake's cryptography is built from standard primitives and is
  tested and specified, but has not been reviewed by anyone outside the
  project.
- A tunnel takes one round trip longer to open than the handshake alone would,
  for the exchange that follows it.

### Coming from a build before this one

Builds from before the handshake carried a version, and before passwords were
derived with Argon2id, do not connect to this one in either direction. Upgrade
both ends of a link together.

A `tsubasa-tun` server without `-multi` from an earlier build lost part of
the replies to a client that came back (restarted, or reconnected): the
session it left behind went on reading the shared TUN. This one has a
single reader that sends to the newest session. Servers with `-multi` were
not affected.
