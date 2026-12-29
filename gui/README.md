# yamabiko GUI (Flutter)

A desktop control panel for the tsubasa client. It is a thin UI over
**yamabiko-core**'s local HTTP control API: the Go core owns the TUN and the
routing (it runs elevated) and exposes
`/status`, `/switch`, `/logs`, `/quit` and the rest; this Flutter app just
drives it.

Flutter renders its own pixels (no system WebView), so there's no WebView2 /
WebKitGTK dependency to worry about.

## How it looks

![The service page](docs/service.png)

yamabiko and tsubasa are named for two Shinkansen services, and the panel is
drawn the way a railway draws things for its passengers. The exit in use is a
station sign, with the exits before and after it in the list as the stations
either side; every exit has a mark on the service board -- a ring for running,
a triangle for slow, a cross for no answer; each server has a timetable of its
session's tracks, in service, on standby or closed, and the score of its last
two minutes; a chain of relays is a line map. The colour is a line's, and the
palette button offers five more lines and night service.

The board lists the configuration's lanes under the station sign: for each,
the node it is set to, whether it is in service, closed because that node has
not answered, or still at its last node while the new one is awaited, the loss
its node's session sees, and a choice of the node to set it to. The Names page
offers the lanes beside direct, proxy and block in a rule's choice and says
which lane a name took.

The **Settings** page is the configuration as a form, in seven sections:
servers, routing, names, adapter or proxy, wire, loss repair, upkeep. Every
setting the file has is in it, as the control its kind of value takes: a
switch, a choice, a number, a length of time as a number and its unit, a list
to add to and take from, rows for what comes in pairs (an exit's name and
address, a lane and its server, a range and where it goes). A server is
edited as its fields, not as its link, and a link pasted in becomes one. What
the file leaves out is shown as what the program takes in its place and stays
left out until it is changed. The password is set by typing one and is never
shown. What yamabiko will not take is said in its own words before anything
is written. **Raw TOML** on the same page is the file itself.

![The settings page](docs/settings.png)

The pictures here are of made-up data.

## Prerequisites

- Flutter SDK 3.47 or later; the panel is written and tested with 3.50.3,
  and takes Material from its own package, `material_ui`. Desktop toolchain:
  on Windows, Visual Studio with the "Desktop development with C++" workload.
- `flutter doctor` should be green for your target (windows/macos/linux).

## Build & run

The Windows and macOS runners are checked in. Build or run one directly:

```sh
cd gui
flutter pub get
flutter run -d windows
```

The panel asks the core where the `control` key of the `yamabiko.toml` beside
it (or the one `YAMABIKO_CONFIG` names) says: at a socket file (`unix:PATH`, PATH
taken from that file's folder where it is relative), or, with an address and port
there, at the socket file that yamabiko has beside it. A dart-define names one
outright, and at an address (`http://127.0.0.1:9301`) the panel only shows:

```sh
flutter run -d windows --dart-define=YAMABIKO_CONTROL=unix:C:\yamabiko\yamabiko.sock
```

Release build:

```sh
flutter build windows         # output under build/windows/.../Release/
```

## Running the core

Start **yamabiko-core** separately (elevated) with the control endpoint enabled
in its TOML:

```toml
control = "unix:yamabiko.sock"
exits   = ["main=landing.example:15300", "backup=backup.example:15300"]
active  = "main"
```

Then this app shows the live path (RTT / bandwidth / loss / window / per-hop /
FEC recovery) and moves to another exit or node without a restart: the new one
is reached beside the one in use, the sign changes once it answers, and
connections under way finish on the one they began on.

The panel speaks English, Chinese and Japanese: English until another is
chosen with the language button in the bar, beside the one for the line
colour. Its window has no title bar of the system's: the bar across the top
moves the window and carries its three buttons, on a Mac at the left.

The panel and yamabiko are two programs: yamabiko owns the adapter and the
routes and needs administrator rights for them; the panel only talks to it.
Installed side by side they act as one. Put `yamabiko` (`yamabiko.exe`, with
`wintun.dll`, on Windows) in the folder the panel's executable is in. With no
configuration there, the panel asks for a server's link, or the address of a
subscription, and the country whose networks stay off the tunnel, and has
yamabiko write one (`yamabiko -init`, which reads the link on its standard
input).

![The first start](docs/first.png)

With a `yamabiko.toml` there -- `YAMABIKO_CORE` and `YAMABIKO_CONFIG` name
others -- the panel offers **Start service** when yamabiko is not running. It
starts yamabiko directly when the configuration only listens as a proxy
(`socks-listen`), and through the system's prompt for administrator rights
(UAC on Windows, an administrator's password on a Mac, `pkexec` on Linux)
when it creates an adapter. Until then the servers and the settings can be
viewed and not changed: the yamabiko beside the panel reads them for it
(`yamabiko -fields`).

On Windows and on a Mac it can start with the system: **Start with Windows** or
**Start with macOS**, beside the start button and in the menu of the pill at the
top right, makes yamabiko a service, which asks for an administrator's rights
once and not again. (On a Mac it is one from the first start in any case; see
below.) It has a configuration of its own from then, in
`C:\ProgramData\yamabiko` or `/Library/Application Support/yamabiko`, which the
panel changes as before. A newer yamabiko beside the panel is offered to it,
and the same menu takes it out of the services again. What goes where is in
[deploy/yamabiko-windows.md](../deploy/yamabiko-windows.md) and
[deploy/yamabiko-macos.md](../deploy/yamabiko-macos.md).

Closing the panel leaves the tunnel up. To stop yamabiko, or to start it
again, open the menu on the **In service** pill at the top right; yamabiko
puts the routes and DNS back as it does on an interrupt. With nothing beside
the panel to start, the menu offers only the stop.

Settings are in effect as they are saved, and nothing that is open is cut. A
strip says so where one waits for the next start, the adapter's address say,
and offers it: yamabiko then starts again by itself, with the rights it has.
Where the server does not answer to what was saved, the strip gives the
reason; everything goes on as before, and yamabiko keeps trying.

When there is a newer release a strip says so, with those machines of your
network that run an older one. **Update** has each of them become it, one after
another, then yamabiko here, and then the panel, which opens again by itself.
Where one could not, the strip says why, and the next click goes on without it.
The panel asks for the newest release, by way of yamabiko, when it opens and
after that once a day at most, when its window is looked at.

The **Machines** page has your own machines as a line has its stations: this one,
and the others by how far they are, those that are had by way of another on a branch.
Each has what there is on it to open, at a tap: a page, shared folders, a remote desktop,
`ssh`. **Add a machine** gives the line, or the code to scan, that brings another in, and
one thing of a machine can be shared with somebody else the same way. The exit of a
machine is chosen as a journey is: where to, straight or by way of which other, and how
long each takes. A machine opens at its row: another yamabiko on these same pages, and a
server on its clients, settings, connections, log and commands.

![The machines page](docs/machines.png)

The **Log** page shows what yamabiko has logged since it started, a thousand
lines back at most, and follows it. The panel starts yamabiko with
`-log yamabiko.log`, beside its configuration; when yamabiko is gone the page
shows the end of that, a crash's account included. The chart on the service page is the
last two minutes of the application's traffic through the tunnel.

![The log page](docs/log.png)

The **Names** page shows which way each name has been going and why (a rule,
or a probe), and beside that list, the rules about names. One field finds in
both, and with Enter says which way a name would go before anything asks for
it. A name that goes the wrong way is sent another from its row: the choice
there writes the rule for its site. Rules take effect when they are saved,
without a restart.

![The names page](docs/names.png)

The **Connections** page has what each program is connected to just now, the
busiest first: how many connections, the servers they go by or that they go
direct, and how fast. A program opens to its sites, and a site is sent
another way from its row: the choice writes the rule for it, and closes what
was open to it, so that the next connection goes there. What could not be
reached is marked. What goes direct by the system's own routes does not pass
through yamabiko, so it is listed without its speed.

![The connections page](docs/connections.png)

The **Devices** page is for a yamabiko that serves other machines on the
network as their proxy (`socks-listen`). It makes a key for each device,
shows the server, port, user name and key to type into the device's proxy
settings, or the same as a QR code to scan, and revokes a key. Both take
effect within seconds, without a restart.

![The devices page](docs/devices.png)

## On a Mac

The panel is `Yamabiko.app`, with yamabiko inside it
(`Contents/Helpers/yamabiko`). The first **Start service** makes yamabiko a
service of the Mac, and the system asks for an administrator's password: then,
and when the panel brings a newer yamabiko to it, but not at any other start.
macOS may also say that an item was added that can run in the background, which
is this. The service has its configuration and its log in
`/Library/Application Support/yamabiko`.

To begin with a configuration of your own in place of a link, put it at
`~/Library/Application Support/yamabiko/yamabiko.toml` before the first start;
`Contents/Resources/yamabiko.example.toml` is one to start from. The service
takes a copy, and a link to that takes the place of yours. One that only
listens as a proxy needs no rights and no service, and stays there.
`YAMABIKO_CORE` and `YAMABIKO_CONFIG` name others, as elsewhere.

The application is signed to run locally and no more: there is no developer
identity behind it and Apple has not seen it. A Mac that downloaded it does
not open it at a double click. Once, either

```sh
xattr -dr com.apple.quarantine /Applications/Yamabiko.app
```

or open it, dismiss what the system says, and allow it under System Settings,
Privacy & Security, **Open Anyway**.

The menu-bar icon has Show and Quit. Whether the panel itself opens with the
system is set under System Settings, General, Login Items.

To build it, on a Mac with Xcode, Flutter and Go:

```sh
sh tools/macos/panel.sh OUT VERSION   # OUT/Yamabiko.app, OUT/yamabiko-VERSION-macos-panel.zip
```

It is built on GitHub's Macs, where its tests run, and where its window, the service
and an update have been tried.

## Verification

Build the panel for a release from clean (`flutter clean`, then `flutter
build windows --release`). A release build keeps of the icon font only the
icons the code uses, and Flutter has left an older build's font in place:
the panel then shows blanks for the icons added since. `go run
./gui/tool/checkicons <Release folder>`, from the repository's root, checks a
built panel for that, and `deploy/build-release.sh` runs it before it packs
one.

Run `flutter analyze` and `flutter test` before a release, and try the start of
yamabiko by hand: no test gets past the prompt for an administrator's rights. The
API contract is defined by `internal/yamabiko/control.go`.

The Windows runner is built and used. The macOS one is built and tried on
GitHub's Macs (see "On a Mac"). There is no Linux runner; its packaging and tray
need their own validation.
