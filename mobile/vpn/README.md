# yamabiko as a VPN on iOS

**State: on two phones so far.** A contributor runs it on iOS 16.4, installed
with TrollStore. Of 310.34, over a day: it carries traffic and goes on after
sleep; the extension came to 32 to 35 MB of the 50 it may take; the system put
8 % of the battery down to it, with much testing that day. Three things were
wrong, and are put right since: the tunnel could end by itself on a change
between Wi-Fi and mobile data (most likely for want of memory), it did not
start while the first of its nodes did not answer, and the application showed
nothing of it. Of 313.43, whose application is the desktop's panel: it runs, and on the
other phone the system ended the VPN, most likely for its memory. What is done about
that (below) has not been on a phone yet. The Go side is tested on a desktop; the
application is compiled by the continuous build, the only Mac it has met, and gone
through there in a simulator, which has no VPN.

The trial beside it (`../trial`) runs the proxy inside one application and
carries that application's own fetches. This is the other thing: the
system's VPN service, so that every application's traffic goes through the
tunnel and goes on when the application is not in front.

## What it is made of

- **The core** is yamabiko's own, the code the command runs with an adapter:
  `yamabiko.RunTunnel` (`internal/yamabiko/tunnel.go`) behind package
  `mobile`'s `StartTunnel`, `InputPacket`, `StopTunnel`, `TunnelControl`,
  `Settings`, `FirstConfig`, `DeriveKeys` and `PrimeKeys`, bound with gomobile.
  On a phone the adapter is the system's: the core is handed each packet,
  hands back the packets for the adapter, and says what address, routes and
  resolvers the adapter is to have. It changes nothing of the system.
- **`Tunnel/`** is the packet tunnel extension, a `NEPacketTunnelProvider`:
  it gives the adapter what the core asks for, reads the adapter into the
  core and writes the core's packets to it.
- **`App/`** is the application, for iPhone and iPad: the panel yamabiko has on
  a desktop (`gui/`, in Flutter), with its pages, its forms for every setting and
  its three languages. On a phone the tabs are below; what a phone has not is left
  out (`gui/lib/phone.dart`). The Swift around it turns the VPN on and off, keeps
  the configuration, and carries what the panel asks to whom it is for.
- **`Look/`** goes through the application's pages in a simulator and takes a
  picture of each. There the tunnel runs in the application itself, on an adapter
  that nothing comes out of (`App/Simulated.swift`).
- **`project.yml`** describes the Xcode project for XcodeGen. No project file
  is kept, and no team or signing identity is named anywhere.

The configuration is the application's. It is changed with the VPN on or off, by
the same code that a desktop's yamabiko changes its own with (`Settings`), and a
VPN that runs is handed what was saved: servers, rules, lanes, resolvers and the
networks that go direct are in effect at once, and what is under way goes on. What
the adapter is made with, its address say, waits for the next start, and the panel
says so. The system's VPN is given it as well, for a start from the system's
settings.

## What the core does differently on a phone

A desktop yamabiko keeps the direct networks outside the tunnel with routes
of the system and moves single addresses with routes too. Here:

- The system is asked to keep the direct networks outside the adapter (the
  extension gives them as excluded routes; the built-in list is some
  thousands of them). If the system refuses a list that long, the extension
  gives the servers alone. A packet for a direct network that reaches the
  core all the same is sent out by the core: a userspace stack ends the
  connection and opens it again on a socket of the extension's, which the
  system keeps outside its own adapter. `route.split = "client"` asks for
  that from the start, with no list given to the system.
- A single address the names desk sends the other way than its network is
  looked up for each packet. Towards the tunnel that works only where the
  packet arrives: with the system keeping a network outside, a name ruled
  `proxy` or into a lane that resolves into that network goes outside, and
  the core's log says so once.
- The probes that sort names no rule names are asked from a stack of the
  core's inside the tunnel, since the extension's own sockets go outside.
- Deriving a key from a password takes 64 MiB, more than an extension may
  use. The application derives the keys and hands them to the extension in
  the VPN configuration.
- The control plane listens on no port. The application asks its extension
  through provider messages, which reach nobody else.
- The tunnel is up three seconds after it is turned on at the latest, also
  when no exit has answered: the application says so, and another can be chosen
  there. With several nodes and no `active`, they are tried a second apart and
  the first to answer is it.

- The phone can be one of its owner's machines (*A network of one's own machines* in
  `docs/how-it-works.md`): the code on another machine is scanned with the camera, which
  opens the application (`tsubasa-join:`, `tsubasa-share:`), or its line is pasted. What
  the phone has of the network is kept in the extension's directory. A configuration then
  needs no exit (`exits = []`), and one is made where there is none: the adapter
  is given the other machines' addresses and the questions for their names, everything
  else stays with the system, and the extension gives it the rest when an exit is chosen,
  and takes that back when none is. No phone has run this yet.

Lanes, streams, the names desk with its rules and probes, nodes and exits,
moves without a restart, the list of connections, and rules by name, network, country,
port, time: as with the command. Not here: rules about programs (`app,…`, and
conditions that ask for `app`), since the system does not say whose a connection is; the
gateway, the proxy for other devices, the
transports under TCP headers (a server whose link says one is spoken with over
UDP, which it takes beside), and what `control` and `metrics` listen on.

## What has been checked, and what has not

On a desktop, with no phone and no Mac:

- the core over an adapter that is played, against an exit: a page through the
  tunnel, a page of a direct network sent out from the core, a blocked name
  answered at once, IPv6 refused, and carried (`route.ipv6 = "tunnel"`), a probe
  asked from inside the tunnel, the control plane asked without a port; and a
  configuration that is changed and handed on while it runs, with a connection
  open all the while;
- the calls that the extension makes, in its order. That it gives the adapter
  its IPv6 address is compiled, and has not run;
- the panel in an application that is made up: the first start, the VPN turned
  on and off from either side, what is saved with it off, and every page and
  dialog on five screens in three languages, with nothing over an edge.

`GOOS=ios go build ./mobile ./internal/yamabiko` passes, and the Swift is
written against the header gobind generates from package `mobile`.

The continuous build (the `mac` workflow) goes through the application in a
simulator (`Look/`), against an exit on the same Mac, and keeps the pictures. It
compiles the application and the extension for a phone without signing them, and
keeps the result as `yamabiko-vpn-unsigned.ipa`. The VPN and the extension have
run in neither.

Not checked by anyone:

- on a device, what has changed since 313.43; and the excluded routes being
  taken;
- memory above all. The system ends an extension the moment it passes 50 MB, and
  leaves no report of it: the VPN has turned itself off. 313.70 was ended on a phone
  still. The core asks the system what is left each time garbage was collected, keeps
  within that less 5 MB, and asks again before it takes more: between two collections all
  that the phone has open may begin anew. The exit may send ahead of what the applications
  have read by as much as there is room for, a third of all that at the most (`conn-window`
  sets it). With less than 7 MB left a new connection is not heard (the program asks again
  in a second), uploads wait, and what comes ahead of a gap is as lost. Played on Linux with
  a phone's pages of 16 kB and 45 MB to have, eight downloads at a time come to 37 MB
  (313.70: 42). With the network another every 1.4 seconds and two hundred connections
  opened anew each time, it passed the 45 once in 108 changes, by 0.4 MB; 313.70 did in 6
  of 72, by up to 4. A run that did not come to its end is told of in the log of the next:
  the least memory it had left, how much it held by its own count, and the error if it was
  one of the core's.

## Building

It needs macOS with Xcode, XcodeGen, Go, Flutter, and membership of the Apple
Developer Program: the Network Extensions capability is not given to a free
Apple ID, so a build signed with one does not install.

    sh mobile/bind.sh     # the Go core, Yamabiko.xcframework at the root of the repository
    mkdir -p mobile/vpn/Frameworks
    cp -R Yamabiko.xcframework mobile/vpn/Frameworks/
    sh mobile/vpn/panel.sh     # the panel, beside it; "panel.sh debug" for a simulator
    cd mobile/vpn
    xcodegen generate
    open YamabikoVPN.xcodeproj

In Xcode, set your team on both targets, and bundle identifiers of your own:
the extension's must be the application's with `.tunnel` after it. Both
targets carry the Network Extensions entitlement with
`packet-tunnel-provider`.

To compile without signing, as the continuous build does:

    xcodebuild -project YamabikoVPN.xcodeproj -scheme YamabikoVPN \
      -configuration Release -sdk iphoneos -derivedDataPath build CODE_SIGNING_ALLOWED=NO build
    sh pack.sh build/Build/Products/Release-iphoneos/YamabikoVPN.app yamabiko-vpn-unsigned.ipa

The unsigned package from that build is on the release page
(`yamabiko-vpn-unsigned.ipa`). It is for the holder of a membership to
sign: with identifiers of their own on the application and its extension,
and a profile for each that carries the Network Extensions entitlement.

[TrollStore](https://github.com/opa334/TrollStore), on the versions of iOS it
supports (of those yamabiko runs on: 16.0 to 16.6.1, 16.7 RC and 17.0),
installs the package as it is, from 310.34 on. It keeps the entitlements a
binary carries, and one built with signing off carries none; `pack.sh` puts
them in. The package of 310.34 lacked the two that say which application it is
(`application-identifier` and `com.apple.developer.team-identifier`): the
tunnel ran, and the application was let ask it nothing.

Any other phone does not install it unsigned. A developer identity's
signature replaces these.

## The configuration

The application makes it of a server's link, a subscription's address or an
invitation, pasted or opened (`tsubasa://…` is an address of the application's), and
has a form for each setting. It is yamabiko's own TOML for the adapter mode, which
can be edited as it is written too:

    nodes  = ["tsubasa://PASSWORD@192.0.2.1:15300?obfs=tls#first", "tsubasa://PASSWORD@192.0.2.2:15300?obfs=tls#second"]
    active = "first"
    tun-addr = "10.9.0.3/24"

    [fec]
    enabled = true

    [lanes]
    work = "second"

    [route]
    rules = ["suffix,example.org,work"]

A server that has an IPv4 and an IPv6 address is best written as one node with
both (`…@192.0.2.1:15300?obfs=tls&also=2001:db8::1#home`): a session goes by
each, and on a network where one of them does not get through it goes on by the
other.

`tun-addr` is the address the system's adapter is given: another than your other
devices have, or DNS fails on one of them. The configuration, password and all, is
kept in the application's own files and in the VPN configuration the system keeps
for it.
