# yamabiko on Linux

On a desktop the panel does all of this from a server's link
([gui/README.md](../gui/README.md), *On Linux*). This page is for running
yamabiko without it, and says what goes where. A router is a matter of its own:
[yamabiko-openwrt.md](yamabiko-openwrt.md).

By hand, with a configuration like `deploy/yamabiko.toml.example`:

```sh
sudo yamabiko -config yamabiko.toml
```

## As a service

yamabiko needs root's rights for its adapter, and a service of the system has
them. Where systemd runs the system, this makes it one:

```sh
sudo yamabiko -install -config yamabiko.toml
```

An administrator's password is asked for when the service is made, given another
program by hand or taken away, and not when yamabiko is started, is stopped or
updates itself. It starts with the system, before anyone signs in, and again when
it crashes; with `-by-hand` as well it starts only when it is asked to. The panel
makes it one at the first start that makes an adapter.

What it runs and reads is out of the reach of ordinary programs:

| | |
|---|---|
| `/usr/local/libexec/yamabiko` | the program |
| `/var/lib/yamabiko` | the configuration (`yamabiko.toml`) with its lists, the log (`yamabiko.log`), two sockets |
| `/etc/systemd/system/yamabiko.service` | what systemd is told of it |

The user it was installed for (`-for USER`; whoever ran `sudo`, if not given) can
read the configuration and the log and drive yamabiko, and nobody else can but
root. The configuration it was installed from is not read again: change the new
one, in the panel's settings or with `sudo`.

What systemd runs all the time is a small process that starts yamabiko when its
user says so, on one of the sockets. The other is yamabiko's own:

```sh
cd /var/lib/yamabiko
curl -X POST --unix-socket keeper.sock http://localhost/start
curl -X POST --unix-socket yamabiko.sock http://localhost/quit
```

`sudo yamabiko -install` without `-config` puts another yamabiko in the old one's
place and leaves its configuration. `sudo yamabiko -uninstall` takes the service
and the program away and leaves `/var/lib/yamabiko`, which has the servers'
passwords in it.

A `yamabiko.service` that you have made yourself is left alone, and `-install`
says that it is in the way. `deploy/systemd/yamabiko.service` is one to begin such
a unit with: it has yamabiko run with fewer rights, for a machine that nobody
sits at.

## Names

yamabiko answers the questions about names, which the rules by names go by.
Where systemd-resolved has them it is told so. A machine with neither that nor a
resolver of its own, as a Debian desktop is, has each program ask the router: what
they ask is led into the tunnel then, by an nft table that goes when yamabiko does.
Root's own programs are left as they are. `dns = []` leaves all of it alone.
