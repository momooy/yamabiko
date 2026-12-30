# Changelog

A version is two numbers, as 300.01, and yamabiko's is that of the tsubasa it
is built against. The first is the generation of the wire formats: releases
of one generation work together, and it moves, by ten, when both ends have to
be upgraded. The second counts the builds of that generation that went to the
release tests; the ones that passed are the releases, so their numbers rise
with gaps. (312 and 313 are of the generation of 310.) As a Go module the same
release is `v1.300.1`. Releases before 300.01 were numbered as
[semantic versions](https://semver.org), the last of them 1.0.0-rc.3.

What yamabiko and the server it connects to settle in the handshake is still
the tsubasa **wire protocol version** and what each can do;
`yamabiko -version` prints the release and that version both.

## 313.90 — 2026-12-30

- **Made for Russia's firewall: where each connection has a few packets and then none, yamabiko goes on by one after another**,
  in the same session (with `look`). That is how it treats connections to many data centres abroad. yamabiko used to go from one
  name to the next for good, with a new session every second or two: simulated by what was measured there, 0 to 24 of 399
  requests were answered in 40 s, and now all are, as soon as with nothing between. For downloads it takes a
  name that gets through, which you have to know: `look-name` takes several, with commas, and one that works is found and
  remembered. The server is to be as new: with one of up to 313.71 most answers take one to three seconds.
  [Setups](https://github.com/AFK-in-RL/tsubasa/blob/main/docs/setups.md#where-each-connection-is-cut-after-a-few-packets) says
  what to do there. Settings, Paths and sessions has a switch for it (`renew-flows`).
- **A lane with several exits leaves one whose connections the network cuts** for one where they go on.
- **Names of your own network open with the tunnel up**, on every system: those under `.lan`, `.home.arpa`, `.local` and the like
  are asked of its own resolver. A rule for them comes first.
- **yamabiko starts on a network that has IPv6 alone**, or has it first. With networks that go direct it ended with an error, and
  as a service was started again until there was IPv4 too.
- **An update stays on a slow machine too.** Unless the new program is seen to work it goes back to the one before, and it had
  a minute for that from before it began: one that took most of it to come up always went back. The minute counts from
  when it can be asked now.
- **An update that has stopped coming says so after 20 s.** It could be minutes, and what it said then was a page of
  address.
- **The first page has all of "Home country" over its field** where the system does not say which country it is in. In
  English and in Japanese the end of it was cut off.

### Faster

- **On an x86 processor without AVX-512 yamabiko takes some 7 % less of the processor for a download that loses 20 %**, and with
  a server as new it goes 9 % faster by one whose server has none either (AMD's before Zen 4, Intel's before Ice Lake).
  Encryption takes a quarter less time where the processor has no wide AES instructions. The numbers are in tsubasa's changelog.
- **With many connections open and at rest yamabiko takes less of the processor**: with a download, pages and datagrams
  19 % less beside 128 of them, and 32 % less beside 512. (By PatchouliTC, tsubasa's pull requests 83 and 89.)
- **A connection that was cut costs less** (with `look`): the longest that a request took was 1.02 s, where it was 1.14
  (60 ms there and back, simulated).

### Fixed

- **An answer that stops with its first packets is asked about after a round trip or so.** Where its connection had been cut
  and nothing else was asked for, the page stood still until the next keepalive, for 28 s in one test.
- **Many uploads at once take less memory**: what waits to be sent is 8 MB for all of them, and not for each. Sixteen
  take 220 MB, for 400.
- **A first start takes a link that has an IPv6 network as well** (`ip=10.9.0.0/24,fd09::/64`), as a server with IPv6 in its
  tunnel gives it, and IPv6 goes through the tunnel then. It said that the configuration was invalid. (Found by
  Hy1an, issue 22.)
- **A list that did not come is asked for again in two seconds, not in a minute.** On Windows a first start asked before the
  system knew the tunnel's resolvers, and the rules by lists did nothing for that minute. (Found by Hy1an, issue 21.)
- **By a link that takes shorter datagrams (a phone's network, a tunnel in another) what goes packet by packet is not
  repaired many times over.** Simulated, 1 Mbit/s had 7 to 22 repairs to a packet for its first six seconds; it has one or
  two. (Found by aborkun, tsubasa's pull requests 80 and 81.)
- With `transport = "faketcp-auto"` and no WinDivert beside `yamabiko.exe` the log says so once, and not at each try. (Found by
  Hy1an, issue 20.)

## 313.71 — 2026-12-29

It works with a server of any 310, 312 or 313. **One of up to 313.43 should be updated**: whoever has a password of it
can stop it.

### Added

- **The panel on a Linux desktop**, for amd64 and arm64: the archives that end in `-panel`. (Those without are for servers and
  routers, as before.) Unpack one, open `yamabiko_gui`, paste the link and press **Start service**. It is among the
  applications from then on and has an icon in the tray where the desktop has a tray, what a rule asks about comes as a
  notification with both answers, and it is updated from within. Gone through on GNOME 48, on X11 and on Wayland; on KDE
  Plasma 6.3 the window, the tray and the notifications have been.
- **yamabiko as a service of Linux**, where systemd runs that: `sudo yamabiko -install -config yamabiko.toml`, and
  `-uninstall`. An administrator's password is asked for then and not at any start after it, it is started again when it
  crashes, and it starts with the system if that is wanted. The panel makes it one at the first start.
  ([yamabiko-linux.md](deploy/yamabiko-linux.md).)

### Changed

- **Rules by names hold on a Linux without systemd-resolved** and without a resolver of its own, as a Debian desktop is: what
  its programs ask the router is led into the tunnel. Up to now the names went past yamabiko there, and it said so in
  the log. Root's own programs are left as they are, and `dns = []` leaves all of it alone.

### Fixed

- **On an iPhone the VPN has more memory to spare before the system ends it.** 313.70 was ended on a phone
  still: "the VPN was ended by the system". yamabiko asks the system what is left before it takes more, and not only
  each time garbage was collected, for in between all that a phone has open may begin anew: when the VPN starts, or
  the network is another. What waited behind a lost packet is not there twice any more when that comes. Played on
  Linux with 45 MB to have, eight downloads at a time come to 37 MB, for 42 before, and are a quarter faster over
  150 ms there and back; and where the network became another again and again under load, 313.70 took too much in 6 of
  72 changes, this in 1 of 108. It has not been on a phone yet.
- **The log says more of a VPN that was ended**: how much memory was left at the least, and how much of the rest was
  yamabiko's own.

## 313.70 — 2026-12-29

It works with a server of any 310, 312 or 313. **Update the server as well**: up to 313.43 whoever has a password of
one can stop it, and some of what is faster takes a new one.

### Added

- **Rules by more than the name**, all in `route.rules`:
  - `port,22,home`, and `tcp,…` or `udp,…` for one of the two alone; `6881-6999` is several ports, `*` any;
  - `device,192.168.1.50,tv`: a device that has this machine for its gateway (Linux). With `block` or `ask` it holds
    for the home country's networks too, which go direct otherwise;
  - `country,jp,tokyo`: the networks registered in a country;
  - `geosite,netflix,tokyo`: a category of the community's lists, the ones that other clients know by the same
    word. The file is fetched and kept as a list is, once a rule asks for one. (`route.geosite` for another file.)
  - `lua,app == 'chrome.exe' and udp and port == 443,block`: whatever takes more than one of these, as a
    condition in Lua. It has the name, the address and its country, the port, the program and its path, the device,
    the time of day, and how far a server is: `rtt('Tokyo') < 80`.
  - `lua,route.lua`: a script that says itself where each connection goes, by a server or a lane, direct or
    nowhere, or by the first of several that answers: `return { 'Home', 'Tokyo', 'direct' }`. What it says
    nothing of goes by the next rule. It may stand in the line, too.
    A script can ask whatever a rule can say: `suffix('…')`, `list('…')`, `geosite('…')`, `cidr('…')`, `tree('…')`; and of a
    server `up('…')`, whether it answers. What is wrong with one is said as it is saved, comparisons that never hold and
    failures for some connections among it; one that is edited is gone by at once; and what it lets go nowhere from some time
    on ends as that comes. It may say what must hold, `-- app=mail.exe host=mail.example.com -> Home`: then that is tried
    each time, and a change that breaks it is not gone by.
- **A rule may ask first**: with `ask` for its way, what a program connects to for the first time waits until you
  have said whether it may. `tree,claude.exe,ask` is for an agent and whatever it starts. It is asked once for a site:
  above whatever page the panel shows, by a notification with both answers on it while its window is not in front
  (Windows), or with `yamabiko -ask` in a terminal. What you said holds from then on, and is on the Connections page to be
  changed or taken back. The program sees a slow connection meanwhile, and nothing else waits.
- `tree,steam.exe,direct`: a program and whatever it has started.
- **A script is known by its own name**, `app,fetch.py,…`, and not only as python or node. It is asked about by that, too, so that
  a yes to one is none to another.
- **What a rule has go nowhere is seen** on the Connections page for a minute, with the rule, and of a script the line.
- A text in the configuration may stand in single quotes, `'lua,app == "game.exe",direct'`, with double ones in it.
- **A rule may end in a server's own name**, `suffix,example.com,Osaka`, with no lane made for it.
- **A lane of several servers goes by the nearest** that answers: `video = ["Tokyo", "Osaka"]`. It moves where
  another is nearer by more than 10 ms and by more than either varies, or, within a few seconds, where the
  one in use answers no more. What is open stays where it is.
- **The rules are one table in the panel**, under Settings, Routing, in their order: a line is dragged to
  its place by its number, sent another way in its row, and changed or turned off at a tap. What yamabiko
  could not take is said as it is put in, in the panel's language. The home country has the first line,
  as its networks go direct before all rules, and can be dragged below another. Above the table a connection can be
  tried, a site, a program, a port: where it would go is said, and the line that has it is marked, by the
  table as it stands and before it is saved. Under each site on the Connections page is its rule.
- **Ask where a connection would go** without the panel: `/route/try?name=www.example.com&app=chrome.exe&port=443`
  at the control address. `/flows` has the rule of each connection that is open.
- **A lane may be named in any script**: `"vidéo" = "Tokyo"`, in quotes in the file.
- `DOMAIN-REGEX` lines in lists are read.
- **Fake-TCP on a Mac** (`transport = "faketcp"` or `"faketcp-auto"`), with nothing to install. The panel had
  both choices there, and they did nothing: with the first yamabiko did not connect, and the second
  stayed on UDP. Run on macOS 15 and 26, against a server that is played on the same machine; not yet
  over a line.

### Changed

- **A node with `via=` in its link is two to three times as fast** where a processor was the limit, and what the link names may be
  another machine of the server's network, which can read nothing (`to` in its `-peers` file).
- **Rules are read from the top, and the first that fits has the connection.** Of rules about names and
  networks the closest still has it, whatever their order, so that a configuration of before means what it
  did but for this: of several networks written out that hold an address the narrowest has it, where it was
  the first; and a rule about a name comes before one about the network that it is in. A rule for the home
  country, `country,cn,direct`, has its networks in the place that it is written at, below a program's say.
- **What a rule blocks is refused at once**, where a connection to a network that was blocked waited until it gave up.
- **Rules `cidr,…,direct` are there on a Mac and on FreeBSD too.** They are routes of the system's now, and what
  goes by them does not come into yamabiko.
- **A program that goes direct downloads from next door.** It was given addresses that are near the server, and went
  abroad for what the home country has too. That is tried there now as well, and the first that answers is taken.
- **Which way a program goes is chosen on the Connections page, and it may be a lane's.** The choice is in
  the program's row: as whatever has no rule, direct, by a lane or by a server. What it has open begins
  again there. The Apps page is gone. In the file it is a rule like the others: `app,game.exe,games`.
- **The table `[apps]` is taken over.** Its `direct` list works as it did, and the panel writes it as rules
  when it saves. What is in `smart` and `proxy` goes as whatever has no rule, and a rule `cidr,…,smart` is
  read as `proxy`.

### Faster

- **Several downloads at a time on an iPhone are twice as fast**, for they took more memory than there was, and
  most of the time went into finding some. Played on Linux, sixteen at once: 258 → 490 Mbit/s, and over
  150 ms there and back 133 → 300; one by itself over those 241 → 305.
- **Everywhere else yamabiko takes a third less memory under load**: a packet that came behind a lost one was held twice, and
  each that waited to be read had 64 kB for its 1.4.
- **Uploads are 2 to 3 times as fast where the processor was the limit**, and take half its time, on
  Windows and Linux (UDP): yamabiko gives the system dozens of datagrams at once, where it gave each by
  itself. On a PC with Windows, both ends on it: 982 → 2,923 Mbit/s. The server is to be of 313.05 or later. yamabiko
  asks it whether the first to go so have come, for some network cards and filters lose them: then all goes as before.
- **Connecting takes a single round trip more often on a line that loses much**, to a server it has been
  connected to from the same network (UDP, without a `look`): simulated, with half of all lost each way, in
  90 of a hundred cases where it was in 62. The server is to be new for it, too.
- **A page beside a download is there sooner where the way up is narrow**: the reports on what has arrived take a
  fifth less of it. Simulated, small requests, the slowest tenth of them: with 100 Mbit/s down and 1 up
  99 → 78 ms, with 1000 and 10 48 → 39. For this as well the server is to be new.

### The look

- **With `look = "quic"` no datagram that yamabiko sends is longer than a browser's**, which are of 1250
  bytes at the most, whatever the site. They were up to 1452, and one packet gave a session away.
  An upload that fills its line goes 1 % slower for it.
- **Without a `look-name` the site it asks for is one of 29 others**, all served by Akamai, whose
  machines stand in the networks of more than a thousand others: an address in some data centre is less
  out of place for them. What the server sends grows as theirs does, once it is of this version too.

### Fixed

- **On an iPhone the VPN no longer ends by itself in the middle of much traffic**, a speed test say. The system
  ends one the moment that it takes 50 MB, and what each connection had waiting was bounded, but not what they
  had together. Played on Linux with 43 MB to have, sixteen uploads at a time took 84, sixteen downloads 44, and a
  change of network with all of it under way 154. It is 40 at the most now: yamabiko asks the system what is left
  as it goes, and lets the server send ahead by as much as there is. Should there be none at all, new connections
  are answered a second later, and what has come out of order comes again. Not on a phone yet.
- **What ended a VPN on an iPhone is in the log of the next**: how much memory it had left at the least, and the
  error, if it was one of yamabiko's.
- **A server cannot stop yamabiko by what it reports.** A report that more bytes had come than there are
  ended the program, in 312.25 to 313.43. (Found by aborkun.)
- **A download that the network slows down goes on over fake-TCP within seconds** (`transport = "faketcp-auto"`,
  the server with `-transport auto`). Where UDP was held back some minutes into a download, yamabiko had found by
  then that fake-TCP was no faster, and did not try it again for ten minutes: one at 283 Mbit/s that was held to
  20 in its tenth minute stayed at that for twelve more. It is at 279 again after ten seconds.
- **Where fake-TCP is not to be had the log says why**, and the panel and the example say what it takes: the
  server has to be run with `-transport auto` as well.
- **Downloads do not stop for a fifth of a second now and then**, on a phone and on the devices behind a gateway: what
  did not fit a queue between yamabiko and the adapter was lost, on the one machine, and sent again. It waits its turn
  now. Eight downloads at once on a server of two cores: 1.6 before, 2.3 Gbit/s now.
- **A rule about a network holds for the first connection to a new site.** 313.43 connects to a name that was
  not asked for in the last hour before its address is known, and that connection went by the server in use,
  whatever a rule or a list said of the network that the site is in. Now it goes over to where the rule has it
  before the program has heard anything.
- **A rule about a program holds for each of its connections.** Of several that it opened at once the first
  was recognised, and the others were put down as nobody's and went through the tunnel: a program that was
  to go direct opened 60, and all 60 did.
- **After yamabiko has started again a program finds out at once that a connection of before is over.** What it
  said on one went into the tunnel, where nobody knows it: a site that answers with a reset ended it, and
  where the site or a firewall before it keeps silent the program heard nothing until its system gave up,
  a quarter of an hour on Linux. An application that keeps one connection open for its messages stood
  still for as long, while pages opened. Now the first thing it says is answered with a reset, and it
  connects again. (Not with `let-in = true`: there it may be a connection that began at the server's side.)
- **On Windows with one processor a change of the network does not end yamabiko** (`checkdead: runnable g`). The system says
  it from several threads at once, which Go took for a deadlock.
- **Two machines at one home come to be in one network whatever its router does.** Some routers show a machine at
  another port to everybody it talks to. Without IPv6 one behind such a router told nobody where it
  was, not its address at home either: a line pasted on the computer beside it did nothing. Now the two
  have each other in two seconds.
- **A computer that was away for hours is had again within half a minute, in a network without a server.** The machine
  at home looked for it ever more seldom, down to once in ten minutes: after 15 minutes away it
  took two. It needs to be new on the machine that stays. With a server in the network it was at once, and is.
- **A machine that cannot join says why.** The panel showed "Joining …", and that another invitation be requested,
  which would not have helped: now it says whether the internet does not answer, the other
  machine does not, or the routers in between do not let the two connect, and what does.
- **A connection on which nothing is said for half an hour goes on.** yamabiko forgot such a one, and what
  the program said next did not get to the other end: a terminal on a machine far away, over lunch.

## 313.43 — 2026-12-28

It works with a server of any 310, 312 or 313. The first visit to a site is faster where the server is
of this version too.

### The application for iPhone and iPad

- **It is the panel that yamabiko has on a desktop**: servers, lanes, rules, names, connections, your
  machines, and a form for every setting, in English, Chinese and Japanese, by day and by night as the
  system is. Until now whatever there was to set had to be written into a text. On an iPad the pages'
  tabs are at the top, on a phone at the bottom. It has been gone through in a simulator; no phone has
  run it yet.
- **Settings are changed with the VPN on or off.** While it is on, servers, rules, lanes, resolvers and
  the networks that go direct are in effect as they are saved, and what is open goes on; what waits
  for the next start, the address in the tunnel say, is said. With it off, the server to start on is
  chosen, and each can be tried.
- **A server's link opens it** (`tsubasa://…`), tapped or scanned with the camera, as an invitation does.
- A server whose link says fake-TCP is spoken with over UDP there, which it takes beside. Before, it was
  never reached.

### The panel

- **Night can follow the system**, where the line's colour is chosen.
- A narrow window has room for every page and dialog, and names may be as long as they are.

### Faster

- **The first visit to a site is as fast as the next.** Each name that was not asked for in the last
  hour cost a round trip of its own, and the page of a new site has three or four of them one after
  another. Now yamabiko answers such a name at once, for one second, with an address that stands for
  it, and the server asks where that is while it connects: a page of 100 KB over a line of 100 ms takes
  218 ms instead of 318, as one that was there before, and over a real line of 130 ms the front pages
  of 40 sites began 126 ms sooner. Whoever asks next has the real address. The server has to be of
  this version too; with an older one it is as before, and so it is for a device that has this machine
  for its gateway. A site that does not exist shows as a connection that was reset, the first time.
  `names.at-once = false`, or the panel's Settings, Names, has every name waited for. (On a phone it is
  the same; no phone has run it yet.)
- **A site that no rule names is not waited for again the next day.** What a probe found of it held for
  six hours, and then the first question was kept until another probe was back, a round trip. Now it is
  gone by for a day more while that one looks.

### Added

- **yamabiko runs on a router with OpenWrt, for every device behind it**, with nothing set on them:
  `deploy/yamabiko-openwrt.md` has the five steps. Two packages, the program and a script to start it;
  `yamabiko -init -gateway` makes the configuration of your server's link, and `yamabiko -join` lets the
  panel on your computer drive it. The router's resolver goes on answering the devices (their names,
  what it blocks, by IPv6 too), and only what it asks others goes through yamabiko. Run on OpenWrt
  25.12.7 in a virtual machine: started with the router and with a wrong clock, through lines that dropped and
  dialled in again, firewall reloads, a guests' network, a kill; not yet on a router of metal.
- **`[gateway]` needs only nft** (Linux). It wanted iptables; that does where there is no nft.

### Fixed

- **An update on a Mac is not stopped by the sockets of the run before.** On some releases of macOS it ended
  with `chmod: Failed to open file yamabiko.sock`, and the panel, which could not read the configuration any
  more, showed its first page. The configuration is still there: with this version
  `sudo /Applications/Yamabiko.app/Contents/Helpers/yamabiko -install` brings all of it back.
- **What is opened to another of your machines the moment one has joined goes through.** Now and then it
  was cut off once: what was said on the session that the invitation had made was taken for the machine's
  own.
- **`[gateway]` goes on when the firewall is loaded anew.** A router's is whenever the line dials in, and
  the devices could then reach nothing by the server until yamabiko was started again.
- **A service on a Linux machine is reached from outside while yamabiko runs**, on this one or behind
  it: SSH, or a NAS whose port the router lets in. The answers went into the tunnel, so that whoever
  came from a network that goes by the server had none. (It needs nft.)
- **Names are sorted on a Linux machine that has a resolver of its own** and no systemd-resolved: what
  that asks others goes through the tunnel.
- **`[gateway]` opens no way from one network at home to another.** It had the firewall forward all that
  came from each: guests could reach the rest of the house where the router keeps them apart. And
  a router that is behind another does not serve that one's network.
- **`[gateway]` serves a network that comes later than yamabiko**, a guests' Wi-Fi say, and follows the
  way out when that is another.

## 313.34 — 2026-12-28

A mend of 313.33. It works with a server of any 310, 312 or 313.

### Fixed

- **A server that you have given a route of its own is reached by it again**, by the second of two lines
  say. 313.33 took such a route for one by which a network leads traffic around the tunnel, and
  removed it: nothing got through at all. A network in `route.direct` that has a route of its own goes
  by that again too, and not into the tunnel. (On Windows such routes were left alone.)

## 313.33 — 2026-12-28

What you save is in effect at once, a disguise goes on where a network stops its site, and nobody
at the server's end can open a connection to your computer. It works with a server of any 310, 312
or 313; for what is new, update the server too.

### When you update

- **A device that others reach by a server with `-client-to-client` needs `let-in = true`** (in the
  panel: Settings, The adapter). Your own machines on the panel's Machines page need nothing.
- **A script of yours that drives yamabiko at an address and port** (`control = "127.0.0.1:9301"`)
  has to ask the socket file beside the configuration: `curl --unix-socket yamabiko.sock -X POST
  "http://localhost/switch?exit=NAME"`. What tells how it does is at the address as before, and the
  panel finds the file by itself. Where the configuration is not yours to write, on Linux with
  yamabiko started by the system say, the panel only shows; make it your group's to write.

### Added

- **A disguise as a visit to a site no longer stands still when a network stops that site's name.**
  Everything did, for three minutes, whenever a connection began in it. Now yamabiko goes on at another
  port of the server, in the name of another site, 0.4 to 2.6 s later. It does not use that name again
  for a day, and the panel says so beside it.
- **What you save is in effect at once.** Which servers there are and how yamabiko speaks with them, the
  disguise, DNS, the networks that go direct, the gateway and the rest: what is open goes on, and
  yamabiko does not have to start again, for which Windows asked an administrator each time. Where the
  server does not answer to the new settings everything goes on by the ones before, the panel says why,
  and yamabiko keeps trying: a password or a disguise can be changed here first and on the server after.
  Ten settings still wait for a start, the adapter's address among them. The panel says when, and
  yamabiko starts again by itself.
- **The site can be left empty** (`look-name`; in the panel: Settings, Transport and disguise). yamabiko
  then chooses among sixteen, others for each server and password, and with several paths each has its
  own. The other port takes a server as new as this; with an older one the three minutes have to pass,
  once.

### Faster

- **Uploading while you download.** What you open beside the two comes a third to nearly a half
  sooner, 35 ms instead of 63 on a line of 300 and 20 Mbit/s, and the download no longer slows down
  for the upload. Nor for one of another machine behind the same line, with the server updated.
- **On an iPhone encryption takes a fortieth of the processor's time.** Go's standard library does
  not look there for the instructions that every iPhone has for it, and did without: a packet took
  17 µs and takes 0.4, which at 100 Mbit/s was a seventh of a core. (Measured in a simulator on an
  M1; no phone has run it yet.) Who builds the application needs `mobile/bind.sh` for it.

### Fixed

- **Whoever has the server cannot open a connection to your computer.** A shared folder or a remote
  desktop that is there for the network at home was there for the server too, unless the computer's own
  firewall kept it. Only answers come in now, and games and calls that go from one player to another
  connect as they did.
- **A network that you are on cannot have your traffic go around the tunnel.** Its DHCP could, by a
  route narrower than the tunnel's, and nothing showed it
  ([TunnelVision, CVE-2024-3661](https://nvd.nist.gov/vuln/detail/CVE-2024-3661)). Such a route is
  covered as soon as it comes, and the log says so; `route.direct` is for what is to go by the
  network. (Tried on Linux; the other systems have the same code.)
- **Somebody on the same network cannot speak to your address in the tunnel** (Linux), and so learn which
  connections you have there ([CVE-2019-14899](https://nvd.nist.gov/vuln/detail/CVE-2019-14899)).
- **Other programs and users of your computer cannot drive yamabiko, nor have your servers'
  passwords from it.** They could where the configuration has an address and port for `control`, as
  those from before 310.29 do. Now that address only tells how yamabiko does, and it is driven by a
  socket file beside the configuration, for who may write that and nobody else. (Other machines and
  web pages could not before either.)
- **The panel reaches a yamabiko in `Program Files`** by its socket file, where only an administrator
  may write and the panel is not run as one. (Tried with a folder of such rights.)
- **yamabiko begins anew when its adapter can no longer be read.** It went on for hours with nothing
  getting out, until somebody started it again (reported by Huhu911op, issue 13: on Windows an event
  that the adapter is read by was closed. Who closes it is not known; the log now says which it is).
- **With `streams.udp = true` the server asks for names as well.** They alone were left to packets, so
  behind a server that cannot forward UDP, which that setting is for, no name was found (reported by
  Tjl2357954871, issue 14).
- **`dns` may name a resolver at the server's own address in the tunnel**, `10.9.0.1` say. Every name
  asked for there went direct and no rule was looked at (found by Reihard, issue 17).
- **As a proxy yamabiko takes new settings also while the server does not answer.** It ended there
  and then, and the settings were lost: just when it was the server's address that was wrong.
- **The panel shows the configuration while yamabiko is not running**: which servers there are
  and which one it starts on, the settings, the applications and the rules about names, all of
  it read-only until yamabiko runs. The forms were empty before, as if nothing had been set.

## 313.05 — 2026-12-27

Your machines become one network, yamabiko starts with the system and updates itself, and what
is open stays open through a night's sleep. It works with a server of any 310 or 312; for what
is new, update the server too.

### When you update

- **Change the site of your look (`look-name`) if it is www.google.com, www.youtube.com or
  www.facebook.com**, which the documentation of 312.25 named as good. Some networks stop those
  names: everything stands still for three minutes then. The site has to open from your line
  without the tunnel, as www.fastly.com or developer.mozilla.org may.
- **Take `prefix` out of `[obfs]` if your configuration has it**; yamabiko says so when it
  starts. With `"tls"` each UDP packet began with `17 03 03`, by which one rule finds them all,
  and so did those of every link with `obfs=tls`. Links need no change.
- **On a Mac the first start makes yamabiko a service** and asks for an administrator's
  password, and no later start does. Its configuration is `/Library/Application
  Support/yamabiko/yamabiko.toml` from then on, and the one in your own Library becomes a link
  to it. macOS may say that an item was added that can run in the background. (Suggested by
  Arcueid0221, issue 12.)

### Added

- **Your machines can be one network**, on the panel's new **Machines** page: one of them starts
  it, and each other one, a server or a computer with yamabiko, comes in by a line that is
  pasted there once. What one has you open from any other by its name, `nas.internal`: a page, a
  shared folder, a remote desktop, `ssh`; the page lists what there is. They connect straight
  where the routers allow it, and by way of one another where not, or where that is quicker. No
  machine is the centre, and none has to be a server. (With the adapter. A server needs tsubasa
  of this version, with `-mesh`.)
- **Any of them can be the exit**, of this machine or another one, straight or by way of a
  third, which can read none of it. The page shows the ways there and how long each takes.
- **One machine is seen to from another**: its exit, settings, connections and log, and a
  server's own commands. One that is not reached again with new settings goes back to the old
  ones in a minute.
- **One thing can be shared with somebody else**, a page on one machine, a folder, the internet
  by its line, by a line or a QR code that is good for one machine and a day. They have that and
  nothing more, and you take it back when you like.
- **A computer that sleeps finds everything as it was**, for up to a day: an `ssh` is there, a
  download goes on, and the first page takes 110 ms where it took 1.3 to 5.6 s, over a round
  trip of 80 ms. It was cut after two minutes, at any gap in the network too. For what is open
  the server has to be new as well.
- **yamabiko becomes its newest release by itself**, and so does every machine of your network:
  the panel says when there is one, and does it at a click, or `yamabiko -update` does. A
  release that does not work gives its place back within a minute. Only what the author has
  signed is taken. (From this version on; this one is still put in by hand.)
- **On Windows and on a Mac yamabiko can start with the system**, before anyone signs in, from
  the panel or by `yamabiko -install`. It is started and stopped without an administrator's
  rights then, and started again when it crashes. `deploy/yamabiko-windows.md` and
  `deploy/yamabiko-macos.md` say what goes where.

### Faster

- **A connection to the server is there after one round trip instead of two**, with a server as
  new, and no packet of it that is lost is waited for: over three real paths 69, 57 and 59 ms in
  the mean, where it was 382, 121 and 122.
- **A call or a game no longer holds back the pages and downloads beside it.** Over 200 Mbit/s
  and 60 ms a first page of 300 kB took 0.9 s and takes 0.28. The server has to be new.
- **On a network that takes shorter packets yamabiko is as fast as on any other**: a mobile one,
  often, or a tunnel under this one. Downloads had as few as 4 Mbit/s there, whatever the line.
- **What a bad line loses of games, calls and HTTP/3 is back sooner**, mostly for fewer bytes:
  with one packet in ten lost a download over HTTP/3 had 62 Mbit/s of 200, and has 154. With a
  server as new.
- **Games and calls that go from one player to another connect straight**, with a server as new
  (`-gateway`, on Linux), and so does a console that has yamabiko's `[gateway]` for its own.
- **A port of the server's that is blocked costs a second or two**, not all the time that it is,
  with a server as new and nothing to set.
- **`streams.udp = true` is as fast as UDP in packets**, with a server as new: a download over
  HTTP/3 had 13 Mbit/s by it, and has 160. With an older one leave it off, as it is unless you
  set it.
- **With `transport = "faketcp"` yamabiko is back within a second** of a server that was started
  again, where it took up to 6, and a connection is there sooner where the line loses packets.
- **Devices that have yamabiko for their gateway download 22 % faster** by a machine with one
  core (Linux with nftables), and error correction on a Mac takes a tenth to two thirds less
  time.

### The disguise

- **What told yamabiko from a browser, there for anyone to read, is gone**: four things in the
  hello and the packets that follow (found by kumuweifengchun-sudo, tsubasa's pull request 45),
  how the first packets are laid out, and on Windows, macOS and FreeBSD a mark in the header of
  every packet. tsubasa's changelog has them one by one. No connection takes longer for it. One
  thing in the hello stays with a server up to 312.25, which answers no other; `hello=browser`
  in a link, as `tsubasa-tun -link` writes it, says that a server is newer.
- **Who probes your server by TCP finds the site you named there**, whatever they send, with
  nothing to set. The server has to be new.
- **Over TCP (`transport = "faketcp"`) a connection under a look opens as any other does**,
  packet by packet, and also over a link that takes no packet of 1440 bytes, where there was
  none at all.

### Fixed

- **yamabiko goes on when the computer changes networks.** On Linux nothing got through any more
  once the interface that it had started on was gone, a cable pulled with Wi-Fi on, a laptop
  taken elsewhere, and two or three cores were busy until it was started again. A download goes
  on now after half a second. What goes direct leaves by the new network too. (macOS, FreeBSD
  and Windows have the same code, tried on Linux alone.)
- **On a Mac yamabiko no longer ends by itself** some minutes after the panel has started it
  (reported by Arcueid0221, issue 12).
- **The panel opens on a Windows without the Microsoft C++ runtime.** It stopped for want of
  MSVCP140.dll.
- **Started before the machine has a network, yamabiko waits for it** on every system.
- **Devices that have yamabiko for their gateway no longer go out beside it by IPv6** (Linux).
  The router's IPv6 is kept from those devices, and from no others, until yamabiko stops;
  `route.ipv6 = "direct"` leaves it to them. DNS servers handed out by DHCPv6 it cannot keep:
  set the router to SLAAC.
- **UDP that goes out directly has room for a burst**, as a browser asks for HTTP/3: of 873
  packets 55 were there, and now all are.
- **As a proxy without root on Linux, as in a container, it downloads faster on one core**: 513
  Mbit/s for 309, over 166 ms. The log says how to have the rest.
- **A link that yamabiko cannot read is no longer quoted in its log**, password and all, nor the
  address of a subscription (found by ObjectiveCharm, tsubasa's pull request 56).

### The panel

- On a Mac the red button puts it away and does not end it, and it is its own title bar, as
  elsewhere. Its icon is the mark on a white plate with a green rim, as stations have for their
  numbers. The iOS application, which had none, has it too, and says its version.

## 312.25 — 2026-12-25

Downloads up to twice as fast, pages sooner, a disguise that keeps to a browser's
ways, and far less memory. It works with a server of any 310; for the speed, update
both ends.

### When you update

- **`transport = "tcp"` and `"auto"` are gone**, and `transport=tcp` in a link: they
  are read as `udp`, and the log says so. Where UDP does not get through, write
  `faketcp-auto`.
- **Two devices on one server: start it with `-multi`, and give each a `tun-addr` of
  its own.** The command in the README lacked it. Pages opened on both and DNS failed
  on one, and nothing said why; the server's log does now.
- **Look at `[fec]` in your file.** The first start used to write `min = 1`, which
  sends repairs also where nothing is lost: for a game twice as many bytes again. Make
  it 0 (in the panel: Settings, loss repair).
- **Take the new `yamabiko.service`.** Under the old one routing by application saw no
  program, and every connection went by the default group. Installing the program
  leaves the old one in place.
- Go 1.27.5 or later is needed to build it.

### Faster

- **Downloads are up to twice as fast.** On real paths: 273 Mbit/s before and 558
  now over 190 ms that lose nothing, 123 and 179 over 230 ms that lose 6 to 29 %, 75
  and 128 over one that others keep busy in the evening. A larger `conn-window` helps
  where a path loses; it did harm there, and could stop the connection for good. On
  Linux a download takes half the processor time.
- **With `paths` above 1 they go by every path that adds something**, with a server as
  new, and uploads too: 170 and 303 Mbit/s with four, late in the evening.
- **What is asked for beside a download does not wait for it.** On that path the
  slowest tenth of small requests took 715 ms, and take 378 with one path and 373 with
  four; pages of 100 kB took 264 ms where a path loses in spells, and take 179
  (simulated).
- **Pages are there sooner**, with a server as new. The first after connecting took
  269 ms over 65 ms and takes 217, and one after some minutes of nothing 170 and 144
  (simulated). Next to none comes a round trip late for what was lost; one in fifty did.
- **Browsers use TCP through the tunnel**, by which eight sites were there a fifth
  sooner, and a download had 112 Mbit/s where HTTP/3 had 65. `streams.http3 = true` lets
  HTTP/3 through (in the panel: Settings, Streams).
- **A download keeps its rate** when the path's round trip gets longer (67 of 100
  Mbit/s were left, and 96 are; simulated), and after a change of session.
- **Fake-TCP is twice as fast**, with a server as new: 482 to 582 Mbit/s before and
  967 to 1064 now between two Linux machines. It goes by all of `paths`, and over
  IPv6; on Windows it takes a third less processor time. With `"faketcp-auto"` a long
  download finds out whether it is the faster. On Windows that loads WinDivert's
  driver, beside which a game's anti-cheat may refuse to run: keep to `"udp"` where
  that matters.
- **Games and calls are on time where a path loses.** Over 60 ms with 10, 30 and 50 %
  lost each way the slowest of a hundred datagrams took 86, 219 and 380 ms, there and
  back, and take 62. Each end does it for what it sends: update the server too.
- **`streams.udp = true` is worth trying**, with a server as new. Games and calls go
  as datagrams on streams: over three real paths that lose 14 to 21 % none of a game's
  was lost for good, and the slowest hundredth came 3, 3 and 72 ms late, for 24, 22 and
  108. With an older server leave it off.

### The disguise

- **It is set here alone**, with a server as new, which knows what each client wears,
  answers in the same, and is to whoever probes it the site that you name. With an
  older one both ends still have to agree.
- **"As a visit to a site" does as Chrome does.** It opens as that does, ends once
  nothing has been open for half a minute, and comes back with what is asked for next,
  on another network too. One in use is left for another every 10 to 20 minutes, at a
  rest (`hop`). It costs no speed: 1044 Mbit/s for 900, where a processor is the limit.
- **Any tunnel gives itself away less**, with a server as new. At rest one flow speaks
  once in 10 to 20 seconds, where all spoke together every five, and each packet has a
  third less around what it carries.

### The program and the panel

- **Far less memory.** With 125 000 names in lists yamabiko held 122 MB on Linux, and
  holds 34 to 45. The panel has about 30 MB for 77, and 1 to 3 while it is hidden. It
  is told when something changes, where it asked every second.
- **On Windows the tunnel no longer waits behind other programs.** With every
  processor busy (a game, a build) one packet in ten took 13 to 60 ms through it, and
  takes 0.3. yamabiko runs above normal priority, unless somebody has set another.
- **A node may have more than one address**: `also=` in its link names an IPv6 one,
  say. A session goes by each, and goes on where one does not get through.
- **With several nodes and no `active`, the first to answer is used.** They are tried in
  their order, a second apart. It was the first, whether it answered or not.
- **Many connections opened at once all go through**, with a server as new: of 600
  it closed some 70. And one whose port had just been in use no longer hangs for up
  to a minute.
- **A connection that is broken off no longer looks as if it had ended.** To the
  application and to the site it did, always, and half a file, where nothing says how
  long it is, passed for a whole one. Either sees a reset now, as without a tunnel; a
  program that uses the proxy still sees an end. And with a server as new the short
  answers that a site resets the connection behind all arrive, where three in five did
  not, and those by which it refuses an upload, where four in five did not.
- **A node with IPv6 alone in the list no longer keeps yamabiko from starting** on a
  network that has none.
- **A path that loses much is no longer taken for dead while little goes by it.** With
  `paths = 4` and 30 % lost each way one was left alone for some seconds about once in
  ten minutes (simulated).

### iOS

All three were reported by wwalt1a. The new package has not been on a phone yet.

- **The tunnel no longer turns itself off on a change of network.** The system ends a
  VPN that passes 50 MB: with two hundred connections opened again and a download it
  came to 58, and comes to 38 (played on Linux). If the system ends it all the same,
  the application says so.
- **It is on while its exit does not answer**, too, and another can be chosen. It gave
  up after twenty seconds.
- **The application shows its tunnel** where TrollStore installed it: the exit, the
  bytes, the lanes and the log.

## 310.34 — 2026-12-23

A new panel, a first start that takes a link, and half the work for the
processor. It works with a server of any 310; for the speed, update both ends.

- **A download takes half the processor time or less**: between two ends on one
  core of a Xeon it went from 1200 to 2600 Mbit/s. On a processor without AVX2
  error correction is seven to nine times as fast.
- **A first start takes a link.** The panel asks for a server's link, or a
  subscription's address, and starts. The server prints the link with `-link`;
  `yamabiko -init` does the same without the panel.
- **The Windows archive has `wintun.dll`**: unpack it and open the panel.
- **The connections page says what each program is connected to, by which way
  and how fast**, and marks what could not be reached. A site is sent another
  way from its row.
- **The panel's tracks are by server**, drawn as a station's departure
  timetable, with what each track loses both ways.
- **Each server has a score**: from 100, a point goes for every 1 % the line
  lost in the last two minutes, every 15 ms of round trip, and every 1 % of the
  time nothing got through. The scorecard (`report`) has it too, and is in the
  log, where the panel says.
- **A name that goes the wrong way is put right where it is seen**, and a new
  rule holds at once, for names already looked up too.
- **One choice of disguise**: none, the obfuscation, or a visit to a site.
- **A server that does not answer no longer leaves the panel with nothing to
  do**: it says which one it waits for, and another can be chosen.
- **What was typed and not saved stays** after a look at another page.
- **On Windows it uses a quarter of the processor time it did when nothing is
  going on**, and opens a socket to a server in half a millisecond, not 70.
- **The iOS package can be installed with TrollStore as it is**, and has run on
  a phone, one and for a short while. (By wwalt1a, pull request 1.)
- **The proxy's address stays through a turn as an adapter**, and the gateway's
  switch through one as a proxy: a new key, `mode`, says which of the two
  yamabiko is. (Reported by flage256, issue 2.)
- **The log can be kept in a file** (`-log FILE`); the panel shows its last
  lines when yamabiko is gone.
- **The check of the nodes is right about nodes behind relays** (`via=`).
- The panel shows its version, its words are gone over in all three languages,
  and its icon stands on a plate of its own.

## 310.30 — 2026-12-22

This is 310.29 with a warning, and nothing else; it works with a server of
310.29.

- **yamabiko warns when TCP goes as packets and not as streams**, in three
  lines, red on a terminal and in `journalctl`, whatever `verbose` is: when it
  starts with an exit that takes no streams (a server without `-streams`),
  when it moves to one, and when `streams.tcp = false`. It says what to do
  about it. Before, a line was missing from the log and nothing else showed
  it; most of the speed on a path that loses comes from streams.
- **Getting started has a fourth step**: look in the log whether TCP goes as
  streams.

## 310.29 — 2026-12-22

yamabiko and the server it connects to have to be upgraded together: a build
numbered 310 or later and a server of 1.0.0-rc.3 or of a build numbered 300
or 301 make no session, and yamabiko's log says why (the wire protocol is
version 2). What changed is in tsubasa's changelog; for yamabiko it means
this:

- **The panel as a Mac application** (`Yamabiko.app`, for both processors,
  in `yamabiko-VERSION-macos-panel.zip`). yamabiko is inside it; the
  configuration is `~/Library/Application Support/yamabiko/yamabiko.toml`;
  **Start service** asks for an administrator's password through the
  system's own prompt. It is signed to run locally and no more (there is no
  developer identity behind it), so a Mac that downloaded it has to be told
  once to open it: see "On a Mac" in `gui/README.md`. Built on GitHub's
  Macs, where its tests run and it is started once; not yet used on a Mac
  by hand.
- **`transport = "faketcp-auto"` uses fake-TCP where fake-TCP is the
  faster, and UDP where it is not.** It went to fake-TCP when UDP lost much
  or answered nothing, and stayed. It now carries the session on fake-TCP
  for a few seconds when UDP has lost packets, counts what arrives, and
  stays only if that is clearly more (or as much, clearly sooner) and UDP,
  tried once more, delivers less again; and tries UDP the same way every
  ten minutes or so. A network that holds UDP to a rate and leaves TCP
  alone is found within half a minute of traffic; one that only loses
  packets, on either wire alike, keeps the session on UDP. The panel's
  Settings page names the choice "UDP, or fake-TCP where it is faster".
- **`reorder-hold` and `reorder-depth`** set how long a packet that has not
  come is waited for before those behind it pass (40 ms unless set), and how
  many are held behind it (256). Both are on the panel's Settings page. A
  packet behind a lost one now waits that long exactly; it waited up to
  twice as long on the server.
- **What yamabiko writes back as root stays the user's** (Linux, macOS,
  FreeBSD). The configuration saved from the panel, and the lists it
  downloads, were written as root's where yamabiko had been started with an
  administrator's rights: the panel, which is the user's, could then not
  read the configuration again, and the control socket, which goes to the
  configuration's owner, went to root.
- **An exit of several clients reaches this machine as soon as the tunnel is
  up.** yamabiko tells the exit the addresses of its adapter (`tun-addr`)
  when a session is made. Before, the exit learned them from the first
  packet sent from them: a machine that had sent nothing through the tunnel
  yet, or whose yamabiko had just been started again, could not be reached
  by the exit's other clients.
- **The chain's hops in the panel and in `/metrics` are asked for when they
  are looked at.** A relay no longer sends them every two seconds; the first
  look after a pause shows the hops as they were last told, and the next
  ones as they are.
- **An upload and a download at once both go at nearly full speed.** The
  one's traffic, coming the other way, made the round trips of the other's
  packets longer, which was taken for a path it had filled. On an emulated
  path of 100 Mbit/s each way, the two together: 167 Mbit/s with 1.0.0-rc.3,
  165 with 300.04, 178 now (the median of six runs each).
- **Downloads through the exit are a little faster, and wait less behind
  each other.** On an emulated path of 100 Mbit/s, 91.0 to 91.1 Mbit/s
  where 90.4 to 90.5 went, and 89.6 to 89.9 at 2 % loss where 89.1 to 89.3
  went, with a fraction of the queue at the bottleneck: what tsubasa's
  changelog calls the queue kept for the sender's own gaps, and the loss
  share that follows the path, not chance.
- **`cc.enabled` paces at the rate the path was measured to deliver.** With
  it on, a download the adapter's way read 15.9 to 16.4 Mbit/s where 78.8
  went without it; now 77.8 to 78.6, and what else is asked during it is
  answered sooner than with it off. Still experimental, and off by default.
  `cc.compete` is gone; a file that has it is still read.
- **A download behind a rate limit, or over a path that loses half its
  packets, is steadier.** Behind a limiter that lets bursts through, about a
  fifth of what the exit sent was for the burst and was dropped; it is a
  thirtieth, and what arrived waits a third less behind what did not when
  the path loses nothing else. On a path losing half and more at random,
  one download in eight started at a few Mbit/s of a hundred and stayed
  there; in 200 simulated starts none does at 50 or 60 % lost. tsubasa's
  changelog has the figures.
- **The panel's count of applications sent direct no longer has
  `direct_replies` and `direct_flows`** (`/v1/status`, under `apps`): they
  counted a translation table that was never in use.
- **An upload after a download begins at full speed.** After a large
  download, an upload on the same connection to the exit started near
  nothing and took about three seconds to reach the path's rate (a speed
  test's upload phase, a photo sent after a page loaded). Fixed in tsubasa's
  stream layer; 300.04 has it.
- **A server that stops answering is found out within a second, and a line
  that stops for a while keeps its session.** yamabiko gave a server up
  after five seconds without anything from it while it was sending, and
  when idle only after a keepalive had gone unanswered for fifteen. It now
  asks as soon as an answer it was owed is late, and gives the server up
  when more questions go unanswered than chance explains. With several
  addresses for an exit it goes to the next only when that one answers and
  the first does not. On an emulated path of 100 Mbit/s each way, the next
  address carried the traffic 0.8 s after the first stopped answering,
  where it took 5.5 s, and a download that lost the line for one second or
  three went on as before.
- **A download over a path that loses half its packets or more at random
  reaches the path's rate.** It used to stop at a small part of it: in
  simulation, over 40 Mbit/s losing three packets in five each way, twelve
  downloads of six seconds all came to 40 Mbit/s, where seven of twelve
  had stayed under 15.

- **An exit far away is reached.** With an exit that serves one client
  (`tsubasa-tun` without `-multi`), a handshake that took more than a
  quarter of a second left yamabiko unable to connect at all: it sent a
  second handshake, took the first answer, and the exit had already closed
  that session for the second. The fix is in the exit, which has to be
  upgraded with yamabiko.
- **The first page after connecting does not wait for seconds.** On an
  emulated line of 78 ms that loses 5 to 12 % of its packets and holds up
  the first of them, one connection in thirteen waited half a second to
  four for its first answer. None of 360 now waits for more than 0.4 s.
- **Downloads left paused, and connections an application never reads, no
  longer stop the others.** Four of them, each sent as much as it was let
  before it stopped being read, held all that yamabiko lets the exit send
  ahead of what is read, and nothing more came on any connection until one
  of them was read again. Now each takes a quarter of what is left at the
  most, however many there are. On an emulated path of 100 Mbit/s and
  160 ms, after four downloads paused one after another a fifth read 0 to
  1.3 MB in 10 s; now 114 MB, as fast as one alone.
- **`conn-window`** (the panel's "Connection window"; 32M unless set) is how
  far downloads may run ahead of what applications have read, all
  together; one has a quarter of it. Told to keep within a memory limit,
  as on a phone, yamabiko takes a quarter of the limit: 9 MB on the phone
  where it was 32.

- **The panel and yamabiko need no port.** `control = "unix:yamabiko.sock"`
  is a socket file beside the config, which only the config file's owner
  may use (on Windows, whoever may write in its folder); the example
  configs use it. The panel no longer asks at 127.0.0.1:9301 whatever the
  config says: it reads `control` from the config beside it (or the one
  `YAMABIKO_CONFIG` names), a socket file or an address and port, so a
  machine where something else has port 9301 can give yamabiko another
  one. A config that names an address and port goes on as it did. A socket
  file left by a run that was killed is replaced; a file there that is no
  socket, or one another yamabiko still answers at, stops the start and is
  said. Run on Windows 11, the panel's settings form over a real yamabiko
  through its socket, and on Linux, where the socket was given to the
  config file's owner.
- **The example configuration starts on macOS and FreeBSD.**
  `yamabiko.example.toml` had an address rule (`cidr,8.8.8.0/24,direct`), and
  such rules are refused at the start on those systems. On Windows and Linux
  it took the questions yamabiko asks of `8.8.8.8` through the tunnel out of
  it. A configuration copied from the example should lose the rule.
- **An array in the configuration may run over several lines**, each with a
  comment of its own. It had to be on one line, and `rules` with a rule to a
  line was refused.
- **`[apps]` with `enabled = false` is off.** Its lists were in force all the
  same as soon as `route.rules` had an address rule (`cidr`), and on a phone
  yamabiko did not start with them.
- **Error correction takes a tenth to a fifth less processor time** on a
  processor with AVX2 and no GFNI. The numbers are in tsubasa's changelog.

## 301.01 — 2026-12-21

yamabiko 301.01 and a server of 300.07, 300.05, 300.04 or 1.0.0-rc.3 work
together; nothing on the wire changed.

- **Error correction on a Mac with an Apple processor is about two and a
  half times as fast** where repairs are made three at a time, using the
  processor's matrix unit, and on any arm64 a little faster. The numbers
  are in tsubasa's changelog.
- **A stream packet's frames take no allocation** as it arrives or is
  rebuilt (by PatchouliTC).

## 300.07 — 2026-12-20

yamabiko 300.07 and a server of 300.05, 300.04 or 1.0.0-rc.3 work together;
nothing on the wire changed.

- **A connection to the exit no longer keeps the streams it has closed**
  when their last packets arrived behind one that was lost: what those
  packets carried was never taken as delivered, so the streams stayed for
  as long as the connection did. Fixed in tsubasa's stream layer; found by
  aborkun.
- **Error correction makes its repairs with less copying**, and on arm64 a
  little faster. The numbers are in tsubasa's changelog.

## 300.05 — 2026-12-20

yamabiko 300.05 and a server of 300.04 or 1.0.0-rc.3 work together;
nothing on the wire changed.

- **Error correction takes a third to a sixth of the processor time it did**
  on a processor with AVX-512 and GFNI, making repairs of what is sent and
  rebuilding what was lost of what arrives. The numbers are in tsubasa's
  changelog.

## 300.04 — 2026-12-20

### New

- **The country that is home, by its code** (`route.domestic = "jp"`; the
  panel's *Home country*). The networks kept off the tunnel were mainland
  China's, and so were the resolvers and the network the names desk went by.
  The key names any country, or `"none"`; left out it is `"cn"`, and
  `route.china-direct`, which it takes the place of, is still read (`true`
  is `"cn"`, `false` is `"none"`). Three things go by it:
  - the networks: a table of every country's is built in, from the five
    regional registries' delegations (239 countries, 180 509 networks, 567 kB
    in the program). It says who holds a network, not where its hosts are: a
    site served from a network registered elsewhere, as those behind the
    large content networks are, goes through the tunnel unless a rule or a
    probe says otherwise. For `"cn"` the table joins registrations that
    touch, 5515 routes where the list had 8795, and has the 18 networks
    registered to it at other registries than its own;
  - the resolvers for names that go direct (`names.domestic` left out): for
    `"cn"` the two there were, otherwise the machine's own network's,
    read from the system when yamabiko starts (two public ones, asked
    outside the tunnel, where they cannot be read);
  - the network a probe asks as for (`names.subnet` left out): for `"cn"` as
    it was, otherwise the start of the country's largest registration since
    2000, which is a carrier's in the countries looked at. With no country
    there is none, and nothing is probed. Asked from abroad as for ten
    countries' networks, four of each country's own sites: where a site
    answers by the asker's network the country's addresses came back (three
    of four for `cn`, as with the network picked by hand, and none of four
    with no network named), and elsewhere the answer was the same either way.

  A resolver that is asked through the tunnel (`dns`, `names.probe`,
  `apps.smart-dns`) is cut out of the country's networks: 8.8.8.8 is
  registered in the United States, and with that for home its questions
  would have left beside the tunnel. A config with `china-direct = false`
  now has the names desk go by no country: the machine's resolvers, and no
  probes unless `names.subnet` names a network.
- **A list may be named by its address.**
  `list,https://lists.example.org/ads.txt,block` is the rule it was, its
  value an address. yamabiko fetches the list once the tunnel is up, as any
  program on the machine would, keeps the copy beside the config (`fetched/`)
  and fetches it again when it is a day old, or at once when a config that
  names a new one is saved. `route.refresh` (the panel's *Lists*, under
  Routing) names another age, and `"0s"` fetches a list once. A start reads
  copies and waits for nothing; an address that does not answer, or answers
  with what is no list, leaves the copy it has and is asked again sooner (a
  minute later, then two, up to the hour); a copy no rule names any more is
  removed. Where the adapter is the system's, as on a phone, the list comes
  through the tunnel, its host's name asked of the adapter's resolver, and
  the copy is kept with the application's own files.
- **The networks in a list go the list's way.** Lists are read as they are
  published: `DOMAIN-KEYWORD` lines are keywords of the list's rule, and
  `IP-CIDR` lines, or ranges alone, are its networks. Those of a list that
  goes direct get routes outside the tunnel; those of a list that names a
  lane go by that lane; those of one that blocks have their packets dropped,
  as a closed lane's are (the application waits its connection out). The
  narrowest network that holds an address has it, and an address rule
  written out stands over a list's network of the same width. The routes
  are a set of their own beside the split routes, replaced as the lists
  change, journaled as those are so that a run that was killed leaves none
  behind, and a network that has a route already keeps it. A resolver that
  is asked through the tunnel is left out of a direct list's routes, as it
  is out of the home country's networks. IPv6 networks and
  lines of other kinds (programs, network numbers) are passed over with a
  count in the log. Run on Linux over a real path, where a list for a lane
  sent its addresses by the lane's exit and a blocked one's were not
  reached; and on FreeBSD 14.5, where a direct list's route was made, taken
  out at a stop, and removed by the next run after a kill. The routes on
  Windows and macOS are written as the split routes are and have not been
  run.
- **Resolvers over HTTPS.** An entry of `names.domestic` or `names.probe`
  written as an https address (`"https://223.5.5.5/dns-query"`) is asked as
  DNS over HTTPS, RFC 8484, and takes the way the entry beside it does: the
  domestic ones straight from this machine, outside the tunnel, so that the
  network you are on no longer reads those questions or answers them itself;
  a probe's through the tunnel. A domestic one may be at a name
  (`"https://dns.alidns.com/dns-query"`), which the machine's own network's
  resolvers are asked for; a probe's is written with an address, since its
  name could only be looked up outside the tunnel. The certificate is checked
  against the address or the name, and what is no answer to the question is
  refused.

  It is as quick as UDP because the connection is there before the question.
  It is opened when yamabiko starts and kept for three minutes after the
  last question; one the resolver closes meanwhile is opened again at once,
  resuming its session; one whose path has gone, as when the machine changes
  networks, is pinged, found out and dropped. Measured from a machine 7 ms
  from a public resolver that closes a connection after half a minute
  without a question (a ping does not keep it): 7.7 ms over UDP; over HTTPS
  7.0 ms on a kept connection, 7 to 10 ms for the first question after the
  start (35 to 80 ms with the connection made by the question), and 7 to
  8 ms after pauses of 45, 90 and 150 seconds (24 to 27 ms). Of three other
  public resolvers, one closed an idle connection within three minutes, and
  not within ten while pinged; one within five, pinged or not; one within
  ten, and not while pinged. A probe's resolver has its connection opened
  once the tunnel's routes are made: with the tunnel 150 ms there and back,
  the first name no rule names took 171 to 187 ms (167 to 195 ms over UDP,
  351 to 375 ms with the connection made by the probe).

  When yamabiko stops, the connections are ended before the tunnel's routes
  are taken out, each by a reset, which is sent once. A probe's resolver is
  reached through the tunnel, and a connection to it closed the usual way
  repeats its last packets until they are acknowledged: after the routes had
  gone, that was beside the tunnel. Stopped with such a connection open,
  eight times: no packet for the probes' resolvers left beside the tunnel,
  where one or two did each of six times before.
- **IPv6 through the tunnel** (`route.ipv6 = "tunnel"`, with the adapter's
  IPv6 address after its IPv4 one: `tun-addr = "10.9.0.2/24,fd09::2/64"`;
  the panel's *IPv6* has the third choice). IPv6 was refused, or left to the
  network. Carried, TCP to an IPv6 address goes as a stream the exit opens
  from its own IPv6 address, and UDP, ICMPv6 and TCP without streams go as
  packets through the exit's `-gateway`. What goes direct goes by IPv4: a
  name a rule sends direct, or a probe finds domestic, is told of no IPv6
  address, and a question for the IPv6 address of a name not sorted yet
  waits for the probe as the one for its IPv4 address does. A lane's names
  keep their lane over IPv6, an address rule may name a lane for an IPv6
  network, questions asked of a resolver over IPv6 are read by the names
  desk, and what the adapter says to its own link is kept out of the tunnel.
  Where the adapter is the system's it is given the address the config
  names. The gateway for the devices at home carries their IPv4, as before.
  Run on Linux, in namespaces with two exits and from a machine with no
  IPv6 through an exit on the real network (the README's *Limits* has what
  was asked of it), and on FreeBSD 14.5 as far as the exit; not run on
  Windows, macOS or a phone, nor with the proxy (`socks-listen`), whose
  inner stack is given the address too.

### Changed

- **Version numbers.** This release is 300.04, not 1.0.0: see the top of
  this file. A package that carried 1.0.0-rc.3 is upgraded by it.
- **The panel is built with Flutter 3.50.** Flutter has moved Material out
  of its framework into a package of its own, `material_ui`, and the panel
  and the trial application take it from there. Nothing on a page has
  changed. Building either takes Flutter 3.47 or later.
- **What is for the adapter's own network goes as packets**, whatever
  `streams.tcp` says. A stream is opened by the exit, so another client of
  the same exit (its `-client-to-client`) would see the exit's address where
  yamabiko's own belongs.

### Fixed

- **FreeBSD, macOS: a node reached over IPv6.** The route that keeps the
  node on the default gateway was written without the gateway's interface
  where the gateway is a link-local address, as an IPv6 one nearly always
  is. The system took it for the loopback's, yamabiko found its route
  missing and stopped, and the wrong route stayed in the table. Found and
  checked on FreeBSD 14.5; on macOS the route passed its test on a Mac
  (after the tag), and yamabiko over IPv6 has not run there.
- **An idle yamabiko comes back by itself when its exit is started again.**
  It made a new session only when it was sending and heard nothing; with no
  traffic it stayed on a session the exit no longer had. Its keepalive now
  asks, and one left unanswered for as long as keepalives are apart is taken
  to mean the session is gone. The exit must be one that answers keepalives
  (rc.3 or later).
- **Error correction on a processor with AVX2 and no AVX-512** (most of
  those sold before 2022, and many servers): each of its multiplications
  waited 60 to 100 ns on the processor, more than the multiplication took.
  Repairs are made and missing packets rebuilt 1.4 to 1.9 times as fast.
  Three more corrections to the tunnel's rate control come with the same
  tsubasa; its changelog has all four. (Found by aborkun.)

## 1.0.0-rc.3 — 2026-12-19

Built against tsubasa 1.0.0-rc.3: a session no longer opens with
datagrams of one length, and keepalives and calibration keep no fixed beat
(see tsubasa's changelog). A node reached over UDP or fake-TCP without
obfuscation is warned about when yamabiko starts or moves to it. Wire protocol
1, as before: a server of an earlier build still works, but TCP goes to it as
packets, not as streams, until it is of this build too, and yamabiko's log
says so (tsubasa's changelog, under *Changed*). From the same changes: with
`fec.enabled` a path that has lost nothing for long is sent repairs only
where they cost little, one to a hundred packets of a full stream and none
of a thin one (`fec.min` is 0 by default; a configuration that names it
keeps what it names); a
one-way stream is not taken for a dead path; and when the machine's network
changes yamabiko has its new session in a second or two, not after five of
silence.

### New

- **The line's upload speed, told to it** (`max-rate = "30M"`, or *Upload at
  most* in the panel's settings). What yamabiko sends as streams then never
  goes above it on the wire, IP and UDP headers counted; below it the rate
  is found as before. Downloads are the exit's: tsubasa-tun's `-max-rate`.
  Unset, nothing changes.

- **A node behind a chain of relays, with the session still its own**
  (`via=` in a node's link). A link may name a chain of relays
  (`tsubasa-middle`) in place of the server:
  `tsubasa://own-password@relay.example:15300?via=chain-password#Home`. Its
  address is the chain's first relay and `via` the chain's password; the
  session is with the server at the chain's end (an exit of this build, its
  `-carry-listen`), under the node's own password, which no relay has. The
  relays carry bytes they cannot read, the exit knows yamabiko by its own
  password, and TCP goes as streams end to end, where through relays alone
  it goes as packets; each hop repairs its own loss and has its own look.
  The adapter's MTU is 1343 where a node has `via` and `tun-mtu` is not set,
  at the default `mtu`; less with a smaller one.
  The panel keeps such a node's `via` and has no field for it: add the node
  as a link. tsubasa's changelog has what was measured, in an emulated
  chain and over a real one.
- **The flows that lose least, found each way.** Where an exit listens on a
  range of ports (`tsubasa-tun -listen :15300-15307`, an exit of this build),
  yamabiko keeps one flow more than it uses to a port drawn from the range,
  on trial, and each end moves its traffic to a flow that proves clearly
  better for its own direction: routers choose a flow's way by its ports,
  and choose again for the way back. Nothing is set in yamabiko; `paths`
  is then the most flows that carry traffic each way. What is found belongs
  to the session, so a hop or a reconnection looks again. tsubasa's changelog
  has what was measured.
- **`hop = "10m"`: a new session from fresh ports every so often.** At
  intervals drawn around the one given, yamabiko leaves its session to an
  exit for a new one made from new source ports, with a handshake of its own,
  the new one serving before the old is let go; connections under way go on
  across it. The panel's settings have the field. With an exit of this build
  nothing is lost at a hop, in the adapter's packets as in the streams: the
  exit keeps the old session until it hears yamabiko on the new one, and
  yamabiko tells it which session the new one takes the place of. An exit
  older than this loses, in adapter mode, what is sent in the two round trips
  a session takes to make. tsubasa's changelog has what was measured.
- **The QUIC look.** `look = "quic"` with `look-name`, in the obfuscation's
  place and over UDP: a session opens as a browser's HTTP/3 handshake to the
  named site and every packet after has the form of a QUIC packet. It needs a
  server of this build run with `-look quic -look-site`. A `tsubasa://` link
  carries it as `look=quic&sni=NAME`, each node has its own, the node check
  measures such a node by that handshake, and the panel's settings have both
  fields. tsubasa's changelog has what was measured and what the look does
  not do.
- **Fake-TCP on Windows** (`transport = "faketcp"`), through WinDivert:
  `WinDivert.dll` and `WinDivert64.sys` (from WinDivert's own release, 2.2.2)
  go beside `yamabiko.exe`, and yamabiko runs as administrator.
  `deploy/yamabiko-windows.md` has the steps. On one Windows 11 computer with
  Secure Boot on it carried 22 to 27 Mbit/s against UDP's 53 to 64 on the same
  path, which carried plain TCP at about 1: what held it was the path's way
  with TCP, not the client.
- **Fake-TCP with a look.** `look = "tls"` with `transport = "faketcp"`: the
  flow opens with Chrome's TLS ClientHello, its SYN carries a token the exit
  knows its clients by, and to anyone else the exit's port is closed or, with
  the exit's `-look-site`, is the site. yamabiko warns at start when a
  fake-TCP flow would open with bytes that look random (no look, and no
  `obfs.prefix = "tls"`).
- **A new session on a port that answers.** With an exit on a range of ports,
  yamabiko remembers them: when the port its session began on stops answering
  -- a censor blocks a judged flow's port for some minutes -- the next
  session goes to a port whose flow carries the traffic, or, after a
  handshake that is not answered, to the exit's next port. Over fake-TCP too,
  with an exit of this build on a range.

- **The board draws what each track carried, and each lane to its node.**
  With several paths, a track's row shows the datagrams it carried over the
  last two minutes, every track against one scale: which of them has the
  traffic can be seen, and since when. A lane's row is a line to the node it
  is set to: whole where the lane is there, in dashes where it waits for the
  node or is closed. A closed lane says how many packets it has refused.

- **The panel's settings are a form throughout.** The Settings page had
  the exits, the nodes, the lanes and the rules as lines of text to be
  written as the file writes them, and a dozen keys were not in it at all.
  It is now seven sections -- servers, routing, names, adapter or proxy,
  wire, loss repair, upkeep -- and every key of the file is a control of its
  kind: a switch, a choice, a number, a length of time with its unit, a list
  to add to and take from, rows for an exit's name and address, a lane and
  its server, a range and where it goes. A server is its fields in a dialog
  (name, address, password, transport, obfuscation or look), and a link
  pasted in becomes one; a server that is not changed keeps its link as it
  was written, so that a subscription still knows its own. Keys the form
  did not have before: the adapter's resolvers, IPv6, the names desk's
  resolvers, network and time to keep answers, streams, the gateway, the
  proxy's networks and devices without keys, the loss left after repair and
  the request for more, the log's detail. The password can be set there,
  and is never sent to the panel. What the file leaves out is shown as what
  yamabiko takes in its place, and stays left out until it is changed. A
  form that could not be read cannot be saved over the file.

### Fixed

- **Streams after the exit restarts.** yamabiko kept its stream connection
  across a new session to the same exit, which a restarted exit no longer
  had: every connection through it failed for as long as the exit went on
  answering. Both ends now see it and start afresh; between two network
  namespaces requests were answered again 6 s after a restart, where none was
  in the 150 s after.
- **A fake-TCP rule left behind on Linux.** yamabiko ended before its
  fake-TCP wire had closed and taken its firewall rule away; it now waits for
  its wires, two seconds at most.
- **A reset from the path no longer ends a fake-TCP flow** unless it is at the
  very byte expected next, as RFC 5961 has real stacks do.

### After the tag

The archives and the iOS package were built again from a commit after the
tag, with tsubasa's fix below.

- **Fixed: speed tests no longer stall every connection after them.** A
  stream reset with data still on its way to yamabiko kept that data counted
  against the connection's window: a speed test, which drops its connections
  when it is done, wore the window away, and then nothing came on any
  stream until the session was made again. All that arrives of a reset
  stream is now taken as read (tsubasa's changelog has the measurements).
- **An example of routing by lanes**, `deploy/yamabiko-lanes.toml.example`.

## 1.0.0-rc.2.5 — 2026-12-16

The last package before rc.3. It needs tsubasa 1.0.0-rc.2.5 to build; a
server of any release candidate works with it.

### New

- **Lanes: more than one exit at a time.** A lane is a name for a choice of
  exit. `[lanes]` sets each to one of the nodes, and a rule of `route.rules`
  that ends in a lane's name, where it could say `proxy`, sends what it rules
  through the tunnel by that node: `suffix,example.org,work`,
  `list,work.txt,work`, `cidr,203.0.113.0/24,work`. Everything else goes by
  the node in use, as before. A lane's node runs beside the one in use on a
  session of its own, and one that carries nothing sends keepalives only. A
  name's lane is decided at its DNS question, which goes by the lane's node
  too, so that the name resolves as it does from there; no address is made
  up. While a lane's node does not answer, the lane's connections are refused
  and go by no other node. `POST /switch?exit=NODE&lane=LANE` sets a lane to
  another node without a restart, the connections under way finishing where
  they are; `/status` lists the lanes; the panel shows them on the board,
  offers them in a rule's choice and has them in the form. Lanes need `nodes`
  and the adapter.
- **iOS, a preview.** `mobile/` has the proxy mode as a framework for iOS
  and a trial application around it: a configuration, Start and Stop, a
  fetch through the proxy with its time and rate, the log, and a report to
  paste into an issue, with the password, the keys and every address left
  out. It is a proxy on the phone itself, not a VPN: what is pointed at it
  goes through the tunnel, the rest does not. The release carried the
  application unsigned until the package of *Added after the tag* took its
  place; `mobile/README.md` says how to put it on a phone, what has been
  checked and what has not.

### Fixed

- **An idle client kept a processor busy** where the server takes streams:
  see tsubasa's changelog. An idle rc.2.1 client on a machine of two
  processors took 40 s of processor time in 30 s; this one takes 0.03 s.
- The other repairs to streams in tsubasa 1.0.0-rc.2.5 are yamabiko's as
  well: it sends its uploads through the same code.

### Changed

- **A warning at start** for a UDP or fake-TCP node used without `obfs`.

### Added after the tag

- **macOS.** The adapter mode runs on macOS (tsubasa's new adapter there: a
  utun, FreeBSD's routes, resolvers set with `networksetup`), tested on a
  Mac end to end against an exit on the same machine; the README's limits
  say what was run and what was not. The release's macOS archives are
  built from the commit that has it. `go install` of the tag
  `v1.0.0-rc.2.5` builds the proxy mode alone on a Mac.
- **iOS as a VPN: written and compiled, not run.** `mobile/vpn` is yamabiko
  as the system's VPN service on iOS, an application and its packet tunnel
  extension, so that every application's traffic goes through the tunnel
  and goes on when the application is not in front. Under it is the adapter
  mode over an adapter the system owns (`yamabiko.RunTunnel`): the same
  tunnel, names, streams and lanes, with no call that changes the system.
  What a desktop does with routes is done per packet: the system is asked
  to keep the direct networks outside the adapter, and what arrives for one
  all the same is sent out by the client itself (`route.split = "client"`
  takes everything in from the start). The core is tested on a desktop, and
  the build compiles the application and its extension. **Nothing has run
  on a phone**, and signing it needs membership of the Apple Developer
  Program: a free Apple ID is not given the capability. The release page
  carries it unsigned (`yamabiko-vpn-unsigned.ipa`) in place of the trial
  application's package, which is no longer offered there: a proxy inside
  one application was of no use to the others on the phone. Its source
  stays in `mobile/trial`, where the build runs it in a simulator.
  `mobile/vpn/README.md` says what is checked and what is not.

### Fixed after the tag

- **The panel's Start button did nothing on Windows** where yamabiko needs
  administrator rights, which is the adapter mode. The panel asks for the
  rights through PowerShell and started it detached; a PowerShell with no
  console runs nothing and ends as if all were well, so no prompt came and
  yamabiko was not started. It is now started with a console that is not
  shown, and a start that is refused or fails is said in the panel. The
  release's Windows archive has been replaced by one whose panel has the
  fix, beside the `yamabiko.exe` of the tag; the release page says which
  archive is which. Run in testing: PowerShell as the panel starts it, and
  the panel's command without its request for rights. The system's prompt
  for rights was answered by no one there. The Windows archives of rc.2
  and rc.2.1 keep the fault: with them, start `yamabiko.exe` from a
  terminal opened as Administrator, and the panel finds it.

## 1.0.0-rc.2.1 — 2026-12-15

rc.2 built against tsubasa 1.0.0-rc.2.1, whose streams no longer stand still
on a path losing a fifth of its packets (see tsubasa's changelog): yamabiko
sends uploads through the same code. Nothing else changes; a server of any
release candidate works with it.

## 1.0.0-rc.2 — 2026-12-14

The second release candidate. It needs tsubasa 1.0.0-rc.2 to build; a server
of either release candidate works with it.

### New

- **TCP as streams.** Where the server runs with `-streams`, a TCP
  connection ends in yamabiko and the server opens it again, with one layer
  retransmitting instead of two; see tsubasa's changelog. `streams.tcp =
  false` keeps TCP in packets. UDP stays in packets, where the tunnel's loss
  recovery protects it; `streams.udp = true` sends it as datagrams on the
  stream connection instead, which lost more when measured.
- **Moves without a restart.** With the adapter, moving to another exit or
  node reaches the new one beside the one in use and moves once it answers.
  New connections use the new one; those under way finish where they began.
  Nodes, each with its own password and transport, no longer take a restart.
  `/switch` answers with what moved, and `/status` lists what is finishing.
- **The proxy for the devices at home.** With `socks-listen` on an address
  the local network reaches, the proxy serves the private networks the
  machine is on and nothing else. A device can be given a key (`yamabiko
  -new-key NAME`, or the panel's Devices page, which shows it as a QR code);
  keys are made and revoked while it runs (`/socks/keys`, `/socks/qr`).
  SOCKS5 carries UDP too (UDP ASSOCIATE).
- **The gateway of a home network** (Linux, `gateway.enabled`): devices that
  take the machine as their gateway are carried as its own traffic is, their
  DNS sorted name by name.
- **DNS answers are kept** and given again while they are renewed
  (`names.serve-stale`), so that a name asked often is answered at once.
- **An exit at an IPv6 address.**
- **The panel** speaks English, Chinese and Japanese, has a Devices page,
  shows a move as a change of trains, and is its own title bar. The Windows
  archive carries the panel beside yamabiko.
- **FreeBSD:** the adapter and the proxy, without routing by application,
  the gateway or the panel. README's *Limits* says what was tried there.
- **Packages:** manifests for winget, Chocolatey and Nixpkgs in
  `packaging/`.

### Fixed

- **Windows: direct traffic and new sessions went through the tunnel** on a
  machine where a disconnected adapter still had a default route (Wi-Fi
  switched off beside a cable, for one). The routes that keep direct
  addresses and the servers off the tunnel were made on that adapter and had
  no effect, so addresses meant to go direct went through the tunnel, and a
  reconnect or a move opened its session inside the tunnel. The gateway is
  now chosen among connected adapters, by metrics read rightly, and
  yamabiko's own sockets are bound to the way out besides; a move whose
  socket would still leave by the adapter is refused, in words.

## 1.0.0-rc.1 — 2026-12-12

The first release candidate, and the first under this name in a repository of
its own: until now yamabiko was developed inside tsubasa's.

It is released under the PolyForm Noncommercial License 1.0.0: free to use,
change and pass on for any noncommercial purpose; commercial use needs a
licence from the author (see the README).

### What 1.x promises

- **Config keys** keep their names and meaning. New ones may be added.
- **The control address's endpoints** (`/status`, `/switch`, `/config`,
  `/connections`, `/nodes`, `/subscription`, `/logs`, `/quit`) keep their
  paths and the fields they return. New fields may be added.
- **Not covered:** anything marked experimental below.

### What is in it

- A client for tsubasa tunnels on Windows and Linux: a network adapter that
  carries all traffic, or a local SOCKS5 / HTTP-CONNECT proxy that needs no
  privileges.
- Split routing by destination (domestic addresses direct, the rest
  tunnelled; your own ranges and rules) and by application.
- Several servers, switched without taking the adapter down, and left by
  themselves when the one in use goes silent.
- A subscription: a URL that serves a list of servers, remembered and
  fetched again on request.
- Names sorted at the DNS question: rules by name, suffix, keyword or list
  file, and names no rule names sorted by asking, through the tunnel, what a
  client on a domestic network would be told, a whole site at a time. Real answers only,
  and a route for a single address where its name is to go the other way.
  What the probes found is kept across restarts, encrypted for the user.
- Every transport tsubasa has: UDP, UDP over several paths at once, a TLS
  stream, UDP under a TCP header (Linux).
- A local control address and a desktop panel over it: every server's
  condition, the session's paths, traffic, the log, the settings, and
  starting, stopping and restarting yamabiko.

### Experimental

- **The `direct` group of per-application routing.** See README's limits.
- **`cc.enabled`, congestion control.** tsubasa's; off by default.

### Known limitations

README's *Limits* section is the full list. The one a first user meets: the
tunnel carries IPv4, and IPv6 is refused while it is up so that applications
fall back; on Windows a TCP connection learns of the refusal after about two
seconds and a UDP application is not told at all.
