# yamabiko on a Mac

The panel, `Yamabiko.app`, does all of this from a server's link
([gui/README.md](../gui/README.md), *On a Mac*). This page is for running
yamabiko without it, and says what goes where.

By hand, with a configuration like `deploy/yamabiko.toml.example`:

```sh
sudo yamabiko -config yamabiko.toml
```

## As a service

yamabiko needs root's rights for its adapter, and a service of the Mac has
them from the system. An administrator's password is asked for when the
service is made, given another program by hand or taken away, and not when
yamabiko is started, is stopped or updates itself. It can start with the Mac, before anyone signs in, and is
started again when it crashes. The panel makes it one at the first start that
makes an adapter. Without the panel:

```sh
sudo yamabiko -install -config yamabiko.toml
```

With `-by-hand` as well it does not start with the Mac, only when it is asked to.

What it runs and reads is out of the reach of ordinary programs:

| | |
|---|---|
| `/Library/PrivilegedHelperTools/yamabiko` | the program |
| `/Library/Application Support/yamabiko` | the configuration (`yamabiko.toml`) with its lists, the log (`yamabiko.log`), two sockets |
| `/Library/LaunchDaemons/io.github.afk-in-rl.yamabiko.service.plist` | what the system is told of the service |

The user it was installed for (`-for USER`; whoever ran `sudo`, if not given) can
read the configuration and the log and drive yamabiko, and nobody else can but
root. The configuration it was installed from is not read again: change the new
one, in the panel's settings or with `sudo`.

What the system runs all the time is a small process that starts yamabiko
when its user says so, on one of the sockets. The other is yamabiko's own:

```sh
cd "/Library/Application Support/yamabiko"
curl -X POST --unix-socket keeper.sock http://localhost/start
curl -X POST --unix-socket yamabiko.sock http://localhost/quit
```

macOS lists it as yamabiko, from an unidentified developer, among what may run
in the background (System Settings, General, Login Items), and may say so when
it is added. Turned off there, yamabiko stops. A start from the panel puts it
back, and asks for the password; so does `sudo yamabiko -install`.

The service becomes a newer release by itself where the panel says that there is
one and is told to, and asks for no password. `sudo yamabiko -install` without
`-config` puts any other yamabiko in the old one's place and leaves its
configuration. `sudo yamabiko -uninstall` takes the
service and the program away and leaves `/Library/Application Support/yamabiko`,
which has the servers' passwords in it.
