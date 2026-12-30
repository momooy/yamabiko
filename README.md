<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="gui/docs/cover-dark.png">
    <img src="gui/docs/cover.png" alt="yamabiko: やまびこ、みちびく！ (Yamabiko, michibiku!)" width="100%">
  </picture>
</p>

**English** | [日本語](README.ja.md)

# yamabiko

**A VPN client for unreliable links.** yamabiko sends all of a computer's
traffic, or only the applications you choose, through a
[tsubasa](https://github.com/AFK-in-RL/tsubasa) tunnel to a server you run,
and decides for each connection whether it goes through the tunnel or straight
out: by address, by application, and by name. It runs on Windows and Linux,
and with less on FreeBSD and macOS (see *Limits*), as one program with one
config file, and comes with a desktop panel.

tsubasa is what keeps the tunnel usable on a bad path: it rebuilds lost
packets instead of waiting for them, spreads a session over several routes,
and keeps packets out of sizes the path drops. On a real international path,
eight routes with error correction instead of one route without took an echo test
from 21 % lost to 0.033 %.

![The panel: every exit's service mark, the exit in use as a station sign, the lanes and the nodes they are set to, the session's paths as tracks](gui/docs/service.png)

## Getting started

**1. A server.** On a Linux machine you can reach, install `tsubasa-tun` from
[tsubasa](https://github.com/AFK-in-RL/tsubasa)
(an archive of its releases, or
`go install github.com/AFK-in-RL/tsubasa/cmd/tsubasa-tun@latest`) and run it
as root:

```sh
TSUBASA_PASSWORD='a long random secret' \
  tsubasa-tun -mode server -tun-addr 10.9.0.1/24 -gateway -fec -streams -multi
```

**Do not leave out `-streams`: most of the speed on a bad path comes from it.**
With it TCP goes as streams; a server without it still serves yamabiko, and
TCP goes packet by packet. Of 100 Mbit/s, with 5 % of the packets lost, a
download gets 88 the first way and 10 to 64 the second. The program has to be
`tsubasa-tun`: `tsubasa-server` takes no streams.

Where you can choose the server, take one whose processor has AVX-512, GFNI
and VAES (Intel from Ice Lake, AMD from Zen 4): tsubasa's README has
[what they are worth](https://github.com/AFK-in-RL/tsubasa#which-server-to-take).

`-multi` lets several devices use it. Each needs a `tun-addr` of its own, and
picks itself one from the link below. With one address twice, or two devices on
a server without `-multi`, pages open on both all the same, since the server
opens TCP itself, but DNS gets no answers on one of them. tsubasa's
[`deploy/exit.toml.example`](https://github.com/AFK-in-RL/tsubasa/blob/main/deploy/exit.toml.example)
is this command as a config file, each line explained, beside the
`yamabiko.toml` that goes with it; its `deploy/systemd/` has a unit to keep
the server running.

**2. The server's link, pasted into the panel.** The server's command with
`-link` and the address it is reached at prints the link, and ends:

```sh
TSUBASA_PASSWORD='a long random secret' \
  tsubasa-tun -mode server -tun-addr 10.9.0.1/24 -gateway -fec -streams -multi -link server.example
```

The Windows archive has the panel, yamabiko and what they need: unpack it, open
`yamabiko_gui.exe`, paste the link and press **Start service**. For a Linux
desktop it is the archive that ends in `-panel`, with `yamabiko_gui` in it. That
is all; the rest of this section is for running it by hand.

A link is `tsubasa://PASSWORD@server.example:15300?obfs=tls&ip=10.9.0.0/24#home`:
the password, with what is no letter or digit percent-encoded, the address and
port, `obfs=tls` for the obfuscation, and a name. `ip` is the network of the
server's clients, in which yamabiko picks itself an address, or, from a server
without `-multi`, the one client's address (`10.9.0.2/24`); from one whose tunnel
has IPv6 as well, an IPv6 one follows it after a comma. A `tsubasa-tun` before
310.34 has no `-link`, and the link is written by hand. The address of a
subscription, which gives several, does as well.

Where there is no panel, yamabiko makes its configuration of the link itself.
`-home` names the country whose networks stay off the tunnel, and may be left
out:

```sh
echo 'tsubasa://…' | yamabiko -config yamabiko.toml -init -home jp
```

**Or a config file**, `yamabiko.toml`, on your computer:

```toml
password = "a long random secret"     # or leave it out and set TSUBASA_PASSWORD
exits    = ["home=server.example:15300"]
tun-addr = "10.9.0.2/24"              # another on each of your devices
control  = "unix:yamabiko.sock"       # for the panel: a file beside this one, no port

[route]
# Everything goes through the tunnel. A country's code here, "jp" say, keeps
# that country's networks off it. Left out, this is "cn".
domestic = "none"

[fec]
enabled = true

[obfs]
enabled = true
```

**3. Run it.** Take yamabiko from an archive of the
[releases](https://github.com/AFK-in-RL/yamabiko/releases), or build it (see
*Build* below), then run it with
administrator rights, which creating the network adapter needs:

- **Windows:** in a terminal opened as Administrator,
  `yamabiko.exe -config yamabiko.toml`, or with `-install` as well, once, to
  have it as a service that starts with Windows. One you built yourself needs
  `wintun.dll` from <https://www.wintun.net> beside it; the archive has it.
- **Linux, FreeBSD:** `sudo yamabiko -config yamabiko.toml`, or on Linux with
  `-install` as well, once, to have it as a service that starts with the system
  (where systemd runs that).
- **A router with OpenWrt**, for all devices behind it:
  [deploy/yamabiko-openwrt.md](deploy/yamabiko-openwrt.md)
- **macOS:** `sudo yamabiko -config yamabiko.toml`, or with `-install` as
  well, once, to have it as a service that starts with the Mac. The adapter
  there is new: see *Limits*.

**4. Check that TCP goes as streams.** In what yamabiko prints when it starts,
or on the panel's log page, there has to be a line with
**`the exit takes streams`**. If it says `PACKET MODE, NOT STREAMS` instead (or
nothing about it, up to 310.29), the server runs without `-streams`: add it,
restart the server, and start yamabiko again. Everything works without, but
the speed.
[When it is slow](https://github.com/AFK-in-RL/tsubasa/blob/main/docs/setups.md#when-it-is-slow)
has the other causes.

All traffic now goes through the tunnel. With a home country (`route.domestic`)
its addresses stay on your ordinary connection, and so do names found to be
served there (see *How names are sorted*). Without administrator rights,
set `socks-listen = "127.0.0.1:1080"` and point applications at that proxy,
which sends everything it is given through the tunnel. `mode = "adapter"`
makes it the adapter again with that line left where it is. On Linux, let a UDP
socket hold 4 to 8 MB for such a run, or one in a container, and downloads go
faster: `sudo sysctl -w net.core.rmem_max=8388608` on the host, before it starts
([why](https://github.com/AFK-in-RL/tsubasa/blob/main/docs/setups.md#when-it-is-slow)).

[Routing](docs/routing.md) says how to write what goes where.
[`yamabiko.example.toml`](yamabiko.example.toml) lists every setting with
comments; [deploy/yamabiko-windows.md](deploy/yamabiko-windows.md),
[deploy/yamabiko-macos.md](deploy/yamabiko-macos.md) and
[deploy/yamabiko-linux.md](deploy/yamabiko-linux.md) have more on each
system. The panel is built
from `gui/`; see [gui/README.md](gui/README.md), which also has what a
Mac needs to be told before it opens `Yamabiko.app`.

## What it does

- **Two ways to run.** A network adapter that carries all IP traffic, which
  needs root or Administrator; or a local SOCKS5 and HTTP-CONNECT proxy, which
  needs no privileges, whose connections a userspace TCP/IP stack carries
  through the tunnel. The SOCKS5 side carries UDP too (UDP ASSOCIATE), for
  games, voice and QUIC in applications that can send UDP through a proxy.
- **The proxy is for what cannot use the adapter**: a machine without those
  rights, an application that only takes a proxy, the devices at home. It
  sends everything it is given through the tunnel. Domestic networks, the
  sorting of names, lanes, routing by program and the gateway are the
  adapter's. Running it behind another proxy client, as that client's way
  out, is not recommended: it is not tested that way, and how it behaves
  there is not guaranteed. That client decides what goes where and answers
  names itself, by rules yamabiko does not see.
- **Several servers.** List them in `exits` and switch without losing the
  adapter, the routes or DNS: the old tunnel carries traffic until the new one
  is up. When the server in use stops answering while there is traffic to
  send, and the next one answers, yamabiko moves to it by itself. `nodes` takes
  `tsubasa://` links instead, each with its own server, password and
  transport; with no `active`, the first to answer is used. With the adapter, a move to another exit or node needs no
  restart: yamabiko reaches the new one beside the one in use and moves
  only once it answers (it gives up after 20 seconds and stays). New
  connections go to the new one; those under way finish on the old one,
  which is let go once they are done and it has carried nothing for a
  minute, or after ten minutes.
- **Subscriptions.** A URL that serves a list of `tsubasa://` links fills
  `nodes`. Fetching it again replaces what it gave last time and keeps the
  nodes you added by hand.
- **Routing by address.** Domestic addresses have no need of the detour:
  `route.domestic = "jp"` names the country that is home, by its two-letter
  code, and the networks registered to it stay off the tunnel; `"none"`
  keeps no country's. Left out, it is `"cn"` (`route.china-direct`, the
  key's older form, is still read). The table of every country's networks is
  built in, from the regional registries' delegations: it says who holds a
  network, not where its hosts are, so a site served from a network
  registered elsewhere goes through the tunnel unless a rule or a probe says
  otherwise. `route.direct` does the same for ranges of your own.
- **One table of rules**, `route.rules`, read from the top. By name, by a list or
  a published category of them, by network or country; by program (Windows
  and Linux), by port, by the device behind this machine (Linux); and where
  several things have to hold at once, by a condition in Lua, or by a script that
  says itself where each connection goes:

  ```toml
  rules = [
    "app,qbittorrent.exe,direct",
    "geosite,netflix,Osaka",
    "lua,app == 'chrome.exe' and udp and port == 443,block",
    "lua,route.lua",
  ]
  ```

  What fits goes direct, through the tunnel, nowhere, or by a server of its own.
  Each is decided as early as it can be, a name at its DNS question, and once for
  a connection. [Routing](docs/routing.md) has the whole of it. In the panel
  they are one table, by which a connection can be tried before anything is saved;
  and a program or a site is sent another way from its row on the Connections page.
- **Lanes: a rule's own exit.** `[lanes]` names choices of exit, each set to
  one of the nodes (`work = "Backup"`), or to several, of which the nearest that
  answers is taken. A rule that ends in a lane's
  name sends what it rules through the tunnel by that node, while everything
  else goes by the node in use. Each lane's node has a session of its own,
  with its own loss measurement, error correction and paths; see *Lanes*.
- **A server by more than one way.** `also=` in a node's link names further
  ways to the same server, by commas: an address of its own, as an IPv6 one
  beside its IPv4 one, or the address and port of a host that forwards to it.
  `tsubasa://password@192.0.2.7:15300?also=2001:db8::7#Home`. The session has
  a path by each from the start. TCP as streams goes by all that add something,
  and the rest by those that lose least and wait least; what waits behind a
  queue on one goes by another without a break.
  An IPv6 address is used where this host has IPv6 as yamabiko starts.
- **A node behind relays, with the session still its own.** A node's link
  may name another machine of the server's network, which hands on to it, or a chain of relays
  (`tsubasa-middle`), in place of the server:
  `tsubasa://own-password@relay.example:15300?via=chain-password#Home`. The
  address is that machine's, or the chain's first relay, and `via` the password there; the
  session is with the server at the chain's end, under the node's own
  password, which no relay has. The relays carry bytes they cannot read, the
  server knows the client by its own password, and TCP goes as streams end
  to end, where through relays alone it would go as packets. Each hop
  repairs its own loss and has its own look; what the link says of the wire
  (`obfs`, `look`, `transport`) is the hop's to the first relay. A server
  takes a chain's last hop at its `-carry-listen`; of two machines of one network
  neither needs that. The adapter's MTU is
  then 1343 at the default `mtu`, less with a smaller one, unless `tun-mtu`
  is set. Over real paths, through a relay 160 ms round trip from both
  ends, a download ran at 45 Mbit/s this way and at 27 with the session cut
  at the relay.
- **A choice of what carries the tunnel.** `transport = udp | faketcp |
  faketcp-auto`: `faketcp` (Linux, macOS; Windows with WinDivert, see
  `deploy/yamabiko-windows.md`) gives the packets TCP headers, for networks
  that treat UDP worse than TCP or carry none, and `faketcp-auto` is UDP,
  and fake-TCP where that delivers more. For either the server has to be run with
  `-transport auto`. `paths = 4` uses four routes to the
  server at once: TCP as streams goes by all that add something, the rest by
  those that lose least. Where the server listens on a range of ports, yamabiko
  looks for the routes that lose least, each way, by itself: nothing to set
  here.
- **A choice of how the tunnel looks.** `[obfs]` leaves no fixed bytes in any
  packet. `look = "quic"`, in its place
  and over UDP, opens each session as Chrome opens an HTTP/3 connection to
  a site, its first flight Chrome 158's as captured, and gives every
  packet the form of a QUIC packet; `look = "tls"` over fake-TCP opens
  the flow with Chrome's TLS ClientHello. yamabiko chooses the site; where a network
  cuts one off by its name it goes on in another's, at another port of the server, and does not ask
  for that one again for a day. `look-name = "a.site.example"` is for a site of your own, or
  for several with commas, of which one that gets through is used. To anyone
  who probes the server it is that site; nothing is set there (one older than 312.25 needs
  `-look quic -look-site a.site.example:443`). Keep both ends up to date: up to 312.25 a server
  answers only a hello that no browser would send, so yamabiko sends it that one, and
  to a newer server the first time it meets it. In a `tsubasa://` link:
  `look=quic`, `sni=a.site.example` with a site of your own, and `hello=browser` for a newer server, which then
  never gets that one; `tsubasa-tun -link` writes both.
  tsubasa's *How it works* says what the look does and does not imitate.
- **TCP as streams.** Where the server runs with `-streams`, a TCP connection
  ends in yamabiko and the server opens it again, so that one layer retransmits
  instead of two; in a controlled test over 40 Mbit/s that lost 7.5 % each way
  that took a download from about 10 to about 32 (tsubasa's *How it works* has
  the measurements). `streams.tcp = false` keeps TCP in packets. With an
  adapter, browsers are told that a site has no HTTP/3 and use TCP, by which a
  page is there about a fifth sooner; `streams.http3 = true` lets it through.
  Other UDP stays in packets, where error correction protects it, unless
  `streams.udp = true` has the server open the way to the site for it too, and
  ask for names itself. It is as fast and as well protected so, with a server
  newer than 312.25; with an older one HTTP/3 crawls. It is for a server that
  cannot forward UDP: the server has a port for each destination then, and two
  players or callers rarely connect straight.
  `max-rate = "30M"` gives the line's upload speed, which streams then never go
  above; the server's `-max-rate` does the same for downloads. `conn-window`
  (32M) is how far downloads may run ahead of what applications have read, all
  together; one has up to half of it. Told a memory limit, as on a phone,
  yamabiko takes a third of the limit instead.
- **A local control address.** `control = "unix:yamabiko.sock"` is a socket file
  beside the config, and there yamabiko is driven, over HTTP: `/status`, `/switch`,
  `/config`, `/names`, `/flows`, `/connections`, `/nodes`, `/subscription`,
  `/logs`, `/mesh`, `/at/NAME/...` (another machine's), `/v1/update` and `/quit`, as in
  `curl --unix-socket yamabiko.sock http://localhost/status`.
  The system opens it to who may write the config, its owner and its group where
  that may, and to nobody else (on Windows: to whoever may write in its folder, and
  to who started yamabiko).
  `control = "127.0.0.1:9301"` is an address and port, where anybody on this machine
  can ask. So yamabiko only tells there how it does, by `/status`, `/names`,
  `/flows`, `/connections` and `/metrics`, and has a socket file as well, called as
  the config is, by which the panel goes; up to 313.05 it was driven there too. It
  refuses a request from another machine, one with another `Host`, and a web page's.
  `metrics` serves JSON and Prometheus figures.
- **Settings in effect as they are saved**, in the panel or by `POST /config`: which servers there
  are and how they are spoken with, the disguise, `dns`, the networks that go direct, the gateway,
  what is let in. What is open stays open. Where the server does not answer to what was saved,
  everything goes on as before and yamabiko keeps trying, so the two ends can be changed one after
  the other. What the adapter and the program are made with waits for yamabiko to start again: the
  mode, `tun`, `tun-addr`, `tun-mtu`, `route.ipv6`, `conn-window`, `control`, `names.enabled` and
  `names.remember`. `/status` says under `settings` what waits, and what could not be had and why. A
  file that is edited by hand is read at the next start.
- **A desktop panel.** The panel in `gui/` shows which exit is in use and how
  each is doing, the paths to every server in use with the round trip and the
  last two minutes' traffic of each, what every program is connected to and by
  which way, the log, the settings and the subscription, and starts, stops and
  restarts yamabiko when the two are installed side by side. The elevated yamabiko process owns the adapter and
  the routes; the panel only talks to it.
- **Your own machines as one network** (with the adapter). On the panel's *Machines*
  page one machine starts a network, and each other one, servers among them, comes in by
  a line that is pasted once. What one has another opens by its name (`nas.internal`): a
  page, a shared folder, a remote desktop, `ssh`. Any of them can be the exit, or be seen
  to from another one, and one thing of one machine can be shared with somebody else.
  They connect straight where the routers allow it, or by way of one another.
  ([How it works](https://github.com/AFK-in-RL/tsubasa/blob/main/docs/how-it-works.md#a-network-of-ones-own-machines).)
- **Updates.** The panel says when there is a newer release, and yamabiko becomes it
  at a click, with every machine of your network before it. One that does not work
  gives its place back to the one before within a minute. Only what the author has
  signed is taken. Without the panel: `yamabiko -update`, and start it again.

## How names are sorted

In adapter mode, yamabiko reads the DNS questions applications ask, and
decides for each name, before the application connects, whether it goes
through the tunnel. [Routing](docs/routing.md) has the rules in full: how
one is written, which wins, the lists that are read, and what becomes of
rules written for another client.

- **Rules come first.** Those of `route.rules` about names:
  - `suffix,example.com,direct`: the name and every name under it
  - `domain,www.example.com,proxy`: that name alone
  - `keyword,tracker,block`
  - `list,cn.txt,direct`: every name in a file beside the config, in any of
    the forms such lists are published in
  - `list,https://lists.example.org/ads.txt,block`: the same, of a list at
    an address. yamabiko fetches it once the tunnel is up, keeps the copy
    beside the config and fetches it again when it is a day old
    (`route.refresh` names another age; `"0s"` fetches a list once); a start
    reads the copy and waits for nothing, and a copy no rule names any more
    is removed
  - `geosite,netflix,Osaka`: a category of the community's lists, kept the same way

  Among these the closest wins, whatever order they are written in. Where a rule
  about a program, a port or a device stands above them, a name is not settled at
  its question: each connection to it is asked.
- **A list's networks go its way too.** Lists are published with networks
  beside the names (`IP-CIDR,203.0.113.0/24`, or the range alone). Those of
  a list that goes direct get routes outside the tunnel; the rest go through
  it, by the lane the rule names where it names one, and where the rule is
  `block` connections to them are refused. The narrowest network that holds an
  address has it, and an address rule written out (`cidr,...`) stands over a
  list's network of the same width. The routes follow the lists as they
  change; a network that already has a route of its own keeps that one.
  IPv6 networks in a list are passed over.
- **Then a probe.** For a name no rule covers, yamabiko asks a resolver,
  through the tunnel, what a client on a domestic network would be told
  (`names.subnet` is the network the question names: left out, a network of
  the country `route.domestic` names, and with no country nothing is
  probed). If that address is one
  that goes direct, the name is served domestically: from then on
  its questions go to domestic resolvers outside the tunnel, and its traffic
  stays outside too. Every other name stays in the tunnel and is resolved
  there. A name asked for again after six hours goes as before, while another
  probe looks.
- **A whole site at once.** A probe sorts the name's site too (example.com
  for www.example.com), so the site's other names go the same way without
  each waiting for a probe. One of them whose domestic answer has no address
  that goes direct is probed on its own before the answer goes out; one
  sorted for the tunnel by its site is probed in the background, for next
  time.
- **A new name is not waited for.** A name for the tunnel that was not asked for
  in the last hour is answered at once, for one second, with an address that
  stands for it (in 198.19.0.0/16), while the question goes on. A connection to
  that address begins by the name: the server asks the same resolver and
  connects, a round trip before the application's own answer would have been
  here. Calls and pings wait for the answer, as they would have, and go to the
  real address. The first visit to a site takes as long as the next then: a page
  of 100 KB over a line of 100 ms, 218 ms where it took 318. A site that does not
  exist shows as a connection that was reset, the first time. It takes a server
  as new as this, and is for the machine's own programs: a device that has it for
  its gateway waits as before. `names.at-once = false` turns it off.
- **Every other answer is a resolver's own.** Where an answer's address would
  otherwise go the other way
  from its name, yamabiko adds a route for that one address before the
  application has the answer.
- **Remembered, encrypted.** What the probes found is kept across restarts
  (`names.remember`, on unless turned off): AES-256-GCM under a key that
  Windows' DPAPI seals for the account yamabiko runs as, or, on Linux, in
  files only root can read. Turned off, what was kept is deleted.

- **Over HTTPS where you say so.** A resolver written as an https address
  (`domestic = ["https://223.5.5.5/dns-query"]`) is asked as DNS over HTTPS,
  the same way out as before: from this machine straight to the resolver for
  the domestic ones, outside the tunnel, so that the network you are on
  neither reads the questions nor answers them itself. Its host may be a
  name (`https://dns.alidns.com/dns-query`), which your network's own
  resolvers are asked for; a probe's resolver is written by its address. The
  connection is opened when yamabiko starts and kept for three minutes after
  the last question; one the resolver closes meanwhile is opened again at
  once, so a question finds it there and takes one round trip, as over UDP.
  Measured to a public resolver that closes a connection after half a minute
  without a question: 7 ms over UDP and 7 to 8 ms over HTTPS, after pauses
  of 45, 90 and 150 seconds too, where a client that connects when it is
  asked took 24 to 27 ms.

`[names]` holds the resolvers asked and the network a probe asks for. The
panel's Names page shows which way each name went and why, and sends a site
another way from its row, at once.

**How often the probe is right.** Tried with the built-in list on 163 names
(domestic sites, sites elsewhere, and sites elsewhere that also have servers
inside), it agreed with a domestic resolver asked directly on 160. The other
three, `baidu.com`, `ctrip.com` and `huawei.com`, answer a probe as they
would a client elsewhere and so stay in the tunnel, as everything did before;
a rule puts them right. No name from elsewhere was sorted as domestic, and
names sorted for the tunnel are never asked of the domestic resolvers.

## Lanes

A lane is a name for a choice of exit. The node in use carries everything
that goes through the tunnel unless a rule says otherwise; a lane lets a rule
say otherwise.

```toml
[lanes]
work  = "Backup"
media = "Main"

[route]
rules = ["suffix,example.org,work", "list,media.txt,media", "cidr,203.0.113.0/24,work"]
```

A rule that ends in a lane's name, where it could say `proxy`, sends what it
rules through the tunnel by the node the lane is set to. A node's own name may stand
there too, where one rule wants one node.

- **Decided at the DNS question.** A name's lane is decided where every other
  rule about names is. The question itself goes by the lane's node, so the
  name resolves as it does from there, and the addresses in the answer are
  then the lane's: a connection to one of them goes by the lane's node. Every
  address an application is told is still one a resolver gave.
- **A session for each node in use.** A lane's node runs beside the node in
  use, with its own loss measurement, error correction and paths. Lanes set
  to the same node share its session, and a session that carries nothing
  sends keepalives and nothing else.
- **Closed, not sent elsewhere.** While a lane's node does not answer, the
  lane is closed: its connections are refused and go by no other node. A
  rule names a lane where the exit matters. A lane set to a node the
  configuration no longer has is closed in the same way, and yamabiko says so
  when it starts.
- **Of several nodes the nearest.** `media = ["Main", "Backup"]` keeps a session with
  each, and the lane goes by the one with the shortest round trip. It moves where
  another is nearer by more than 10 ms, and by more than either varies, or where the
  one in use answers no more. What is under way stays where it began. Between two
  exits on Linux it moved within four seconds of a delay put on one, or of its
  being cut off.
- **Set while it runs.** `POST /switch?exit=NODE&lane=LANE`, or the choice
  beside the lane on the panel's board, sets a lane to another node. Its new
  connections go there once the node answers, those under way finish where
  they are, and nothing changes if the node does not answer. The choice is
  written to the configuration. A configuration saved through the control
  address or the panel has its lanes take effect with its rules, without a
  restart.
- **One address, two names.** Where a lane's name and a name of no lane are
  answered with the same address, the address stays the lane's: the name of
  no lane works by any exit, the lane's may work by its own only. Between the
  names of two lanes the later answer has the address; `/status` counts how
  often that happened (`lane_conflicts`).
- **What goes by no lane.** A connection whose name yamabiko never saw (an
  application with encrypted DNS of its own, an address typed in) goes by the
  node in use. An address rule can name a lane for those:
  `cidr,203.0.113.0/24,work`; so can a list with networks in it
  (`list,media.txt,media`). A rule about a program has all that it opens go by
  a lane, whatever the names: `app,game.exe,work`.

Lanes need `nodes`, each exit as a `tsubasa://` link, and the adapter: a
configuration with `[lanes]` and `socks-listen`, or without `nodes`, is
refused. Two nodes in use at once should be different servers.

Tried on a real path with two exits. A name of no lane left by the node in
use and a lane's name by the lane's node, three times each, and the questions
about them were asked at the same exits. With the lane's node unreachable its
name failed, and nothing of it reached the other exit. A 6 MB download went
on to its end while its lane was set to the other node, and the next request
on that lane left by the new one.

## Limits

- **IPv6 is refused unless the config has it carried.** While the tunnel is
  up, yamabiko takes the machine's global IPv6 traffic into the adapter and
  refuses it there, so that applications fall back to IPv4 instead of
  reaching IPv6 destinations outside the tunnel; `route.ipv6 = "direct"` lets
  IPv6 bypass the tunnel instead. IPv6 on the local network is not touched.
  Where that route cannot be made and the machine has an IPv6 way out,
  yamabiko does not start rather than leave IPv6 beside the tunnel; a machine
  with no IPv6 way out starts anyway.
  Measured on Windows 11: a TCP connection to an IPv6 address is refused
  after about two seconds, which is Windows retrying before it believes the
  refusal; a UDP application is not told and has to time out. On Linux a
  connection fails in under a millisecond.
- **IPv6 through the tunnel** is `route.ipv6 = "tunnel"`, with the adapter's
  IPv6 address after its IPv4 one: `tun-addr = "10.9.0.2/24,fd09::2/64"`, an
  address in the IPv6 network of the server's adapter (a server started with
  `-tun-addr 10.9.0.1/24,fd09::1/64`; one with `-peers` lists the address for
  its client as it does the IPv4 one). The two are written together or the
  config is refused. Then:
  - TCP to an IPv6 address goes as a stream, opened by the exit from its own
    IPv6 address: the exit needs IPv6 of its own and no more. UDP, ICMPv6, and
    TCP with `streams.tcp = false` go as packets, which the exit's `-gateway`
    sends on as it does IPv4's.
  - What goes direct goes by IPv4. A name a rule sends direct, or a probe
    finds domestic, is told of no IPv6 address, and a question for the IPv6
    address of a name not sorted yet waits for the probe as the one for its
    IPv4 address does. There are no direct IPv6 networks.
  - A lane's names keep their lane over IPv6, and an address rule may name a
    lane for an IPv6 network (`cidr,2001:db8:7::/48,work`).
  - Questions asked of a resolver over IPv6 are read as the others are.
  - What is carried is global unicast IPv6 (2000::/3). Another site's unique
    local addresses are not routed in, and what the adapter says to its own
    link (multicast, link-local) is not sent.
  - With a unique local address on the adapter (fd00::/8), a system prefers
    IPv4 for a name that has both kinds of address: IPv6 is what reaches the
    names and addresses that have nothing else.

  Run on Linux. In namespaces, with two exits and their gateways: ICMPv6,
  UDP, and TCP both as streams and as packets; a name with IPv6 addresses
  alone; a direct name told of none; a lane by a name over either family and
  by an IPv6 network. And from a machine with no IPv6 of its own through an
  exit on the real network: a service reached over IPv6 saw the exit's IPv6
  address, and 2 MB came down over it. On FreeBSD 14.5 the adapter had its
  two addresses and the routes, both families answered as far as the exit,
  and a stop took all of it out; the network beyond the exit was not
  reached from there. Windows and macOS go the same way through the adapter
  and have not been run; nor has a phone, where the adapter is given the
  address the config names.
- **What listens on this computer is not reached from the server's side.** What
  comes out of the tunnel answers something that went out: a connection that
  begins there is turned away, whoever has it begin, and the log says so once;
  a UDP port is open to all once a program has sent by it, as games between
  players need. For a server with `-client-to-client`, whose other clients are
  to reach this one, `let-in = true` lets in what begins (in the panel:
  Settings, The adapter); this machine's firewall is then all there is before
  it. Your own machines on the *Machines* page need nothing.
- **DNS.** yamabiko gives its adapter resolvers (`dns`; by default `1.1.1.1`
  and `8.8.8.8`) so that names are resolved by resolvers of your choosing,
  through the tunnel, rather than by whichever the local network hands out.
  On Linux this goes through systemd-resolved. Where resolved does not manage
  DNS and the machine has a resolver of its own, as a router has, that goes on
  answering, and what it asks others is led into the tunnel; with neither, as on
  many a desktop, what its programs ask is, but for root's. On
  Windows the adapter is given the lowest interface metric so that
  its resolvers are asked first, but Windows may still ask another adapter's
  when they do not answer.
- **Routes after a crash.** yamabiko adds a route for every network that stays
  direct (some 5500 for `cn`) and removes them when it exits: on Windows 11,
  with 8797 of them, that took a tenth of a second going in and half
  a second for the whole exit. If it is killed, the next start removes what
  the last one left (on Windows, all 8797 after a forced kill, and the
  table was back to its 37 afterwards; the same on Linux); a reboot clears
  them in any case.
- **Names are read only where the system asks for them in the open**: UDP
  questions on port 53. A browser using encrypted DNS of its own, or a
  question sent over TCP, is not read, and its names go the way their
  addresses go. With `dns = []` the system's resolver is left as it is, and
  if that resolver is on the local network its questions never reach the
  adapter at all.
- **The first question for a site no rule names waits for its probe**, about
  one round trip to the server; later ones, for any name of the site, do not,
  unless there was none in more than a day.
  Routes for single addresses were tested on Linux, in network
  namespaces, and on Windows 11 with administrator rights: made, found in the
  system's own table, removed at stop, and removed by the next start after a
  kill.
- **Rules about who connects are tried on Linux**, between network namespaces, by
  two exits: programs, ports, a device behind the machine and conditions in Lua, with
  streams and with packets, and sixty connections of a program at once, TCP and UDP;
  each went by its rule. On Windows direct ones about programs are in everyday use on
  one machine; the others have not been tried there.
- **The proxy can serve the devices at home.** With `socks-listen` on an
  address they reach, it serves the private networks the machine is on and
  nothing beyond them, so a headless box can be the household's proxy.
  `yamabiko -new-key phone` makes a key for a device (256 random bits, given
  as the proxy password) and prints links its proxy app can import; the
  panel's Devices page does the same and shows each link as a QR code to
  scan. A key made or revoked takes effect within seconds, without a
  restart. Once there are keys, every device but the machine itself must
  give one, except those listed in `socks.no-key`. SOCKS5 and HTTP proxies
  send the password unencrypted, so on a network others share a key keeps
  them from using the proxy, not from reading the key.
- **Who comes from outside is answered by the way they came** (Linux, with
  nft). A service on this machine, or on one behind it whose port is let in,
  is reached from abroad as before, though all else goes into the tunnel.
- **The gateway of a home network** (Linux; on the router itself,
  [OpenWrt](deploy/yamabiko-openwrt.md)). With `gateway.enabled`, a device
  that takes the machine as its gateway -- a TV or a console that cannot be
  given a proxy -- is carried as the machine's own traffic is, into the
  tunnel or out directly, and its DNS, sent to whatever server, is sorted
  name by name as the machine's own is (see *How names are sorted*). It is
  carried by IPv4. By a server that is new enough, whoever sends to a port that
  a console has gone out by reaches it, which games between players need.
  Where the router at home gives out IPv6 as well, a device
  would go out by that, beside this machine, and ask the router's DNS
  servers; so those that use this machine as their gateway, and no others,
  are told that the router is gone for IPv6. They have it back when yamabiko
  stops, an Android phone when it next joins the network. `route.ipv6 =
  "direct"` leaves it to them. Out of its hands are DNS servers that the
  router hands out by DHCPv6 (set it to SLAAC), and an access point or a
  switch that lets none but the router advertise (RA guard): there, turn IPv6
  off in the router. Tried between network namespaces, with Linux as the
  device; not yet on a phone or a console.
- **SOCKS mode resolves names through the tunnel**, by way of
  `apps.smart-dns` (default `1.1.1.1`). On a network where the server cannot
  reach that resolver, names fail while connections to addresses still work;
  point it at one that can be reached.
- **FreeBSD has the adapter and the proxy, not the rest.** Tested in a
  FreeBSD 14.5 virtual machine: the adapter with its split routes, their
  removal at stop and by the run after a kill, the routes for single
  addresses that names are sorted with, and DNS. Routing by program is
  not there (a config that asks for it is refused at start), nor the gateway
  of a home network, nor the panel. The proxy and the sorting of names run
  the code they run on Linux and were not tried end to end there. DNS is set
  through `resolvconf` where it keeps `/etc/resolv.conf`; a file kept by
  hand, as on a host with a static address, is left alone, and names are
  then sorted only for questions asked of a resolver the tunnel carries. A
  yamabiko that is killed leaves its resolvers in `resolv.conf` until it
  runs again or `resolvconf -d yamabiko0` is given.
- **Lanes are tried on Linux and on Windows 11.** The run above had the adapter
  on Linux; on Windows they have carried one machine's everyday traffic, by two
  servers at once.
- **macOS has the adapter and the proxy, not the rest, and the adapter is
  new.** It is a utun, which the system names; the routes are made as on
  FreeBSD, and the resolvers of every network service that is on are set
  with `networksetup` and put back on exit. Run on a Mac in CI, as root:
  the device, its address, a split tunnel's routes, the IPv6 sink and the
  resolvers, made and taken out; and yamabiko end to end against an exit on
  the same machine -- a UDP packet through the adapter and its echo back,
  every route and the interface gone on exit, the routes a killed run left
  taken out by the next. Not run there: TCP through the adapter (with both
  ends on one machine it would loop), and anything by hand. There is no
  gateway and no routing by program.
- **A network of one's own machines has run on Linux and on Windows.** On a Mac and
  on FreeBSD it is the same code, and nobody has run it there yet; no phone has either.
  It needs the adapter.
- **iOS is a preview; Android is not there.** `mobile/vpn` is yamabiko as
  the system's VPN service on iPhone and iPad: the adapter mode over an adapter
  the system owns, with the desktop's panel for its application. The core is
  tested on a desktop; an earlier application is in use on
  one phone, a contributor's, and this one is on none yet. A release carries it
  unsigned, for the holder of an Apple Developer Program membership to sign,
  or for TrollStore on the versions of iOS that takes.
  `mobile/trial` is the proxy alone inside one application, which the build
  runs in a simulator. See `mobile/vpn/README.md`.

## Build

Go 1.27.5 or later.

```sh
go build ./cmd/yamabiko
```

A release is an archive per system and processor, holding the command built
without cgo, this README, the changelog and the example config, with a
`SHA256SUMS` file over the archives, and the author's signature under that;
`deploy/build-release.sh VERSION` makes all but the signature.

`cmd/` also holds two tools that are not part of an installation: `procdump`
shows which program yamabiko takes each connection of a machine to be of
(read-only, no privileges), and `gencountries` regenerates the built-in table
of each country's address ranges.

## Relation to tsubasa

yamabiko imports tsubasa's packages; what the two ends speak is tsubasa's
wire protocol, specified in that repository's `PROTOCOL.md`. `yamabiko
-version` prints the version of the build and of the protocol it speaks.

## Community

- A group, for questions and talk: <https://t.me/tsubasahub>
- A channel, for releases and notices: <https://t.me/tsubasafly>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/AFK-in-RL/yamabiko/stats/stars-dark.svg">
  <img src="https://raw.githubusercontent.com/AFK-in-RL/yamabiko/stats/stars.svg" alt="yamabiko: stars and forks over time" width="100%">
</picture>

## Support

If yamabiko is useful to you, you can send USDT or USDC on Solana to
`AQ4poB1f5ur8Q2AaRPVoMwq5ZkTLGYBMy7HPe3DW3YwQ`.
It is a thank-you: it buys no support and no commercial licence.

## License

The [PolyForm Noncommercial License 1.0.0](LICENSE)
(`PolyForm-Noncommercial-1.0.0`): a source-available licence, not an
open-source one. In short, and the licence text is what counts: anyone may
use, change and pass on yamabiko for a noncommercial purpose, such as
personal study, research and experiments, or a hobby project, and so may
charities, schools, public research organisations and government
institutions. Any commercial use, including use inside a company or a paid
service built on it, needs a separate licence from the author: ask through
this repository's issues. Copies passed on carry the licence and the
`Required Notice:` line in [NOTICE](NOTICE).

The author has published it under no other licence. A copy or a port of this
code that says it is under the MIT licence, the GPL or the AGPL, even in the
author's name, does not give those rights. A commercial licence comes from the
author only.

The libraries it is built from keep their own licences (BSD-style for the Go
standard library and golang.org/x, Apache 2.0 for gVisor and google/btree);
each release archive lists them, with their texts, in
`THIRD-PARTY-LICENSES.txt`.

If you send a change, you agree that the author may distribute it under these
terms and under any other terms, commercial licences included.
