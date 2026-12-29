# yamabiko on a router with OpenWrt

On the router yamabiko serves every device behind it, with nothing set on them: what is to go by
your server goes into the tunnel, and the rest out by the line, which the router's kernel passes on as
before.

It needs an x86-64 or ARM64 processor, 40 MB of the disk, 90 MB of memory while it starts and some 30
after, and OpenWrt 24.10 or later. It was run on 25.12.7, a virtual machine that dials in by PPPoE. 24.10
comes with the same parts, and has not been tried; nor has a router of metal.

## Installing it

**1. Two packages** that OpenWrt does not come with:

```sh
apk update && apk add kmod-tun ip-full
```

(24.10: `opkg update && opkg install kmod-tun ip-full`.)

**2. The program**, from the `linux-amd64` or `linux-arm64` archive of the
[releases](https://github.com/AFK-in-RL/yamabiko/releases), and the script that starts it. In the
folder that the archive unpacks to, on the router:

```sh
cp yamabiko /usr/bin/ && cp deploy/openwrt/yamabiko.init /etc/init.d/yamabiko && chmod +x /usr/bin/yamabiko /etc/init.d/yamabiko
```

**3. A configuration**, of your server's link. `-home` names the country whose networks go out by the
line, and may be left out:

```sh
mkdir -p /etc/tsubasa && echo 'tsubasa://…' | yamabiko -config /etc/tsubasa/yamabiko.toml -init -gateway -home jp
```

**4. Start it**, now and with the router:

```sh
/etc/init.d/yamabiko enable && /etc/init.d/yamabiko start
```

`logread -e yamabiko` shows its log. It is at work once that has `the exit takes streams` and
`gateway for [192.168.1.0/24]`, with your network in it.

**5. Keep it over a new firmware.** The two packages are to be installed again after one.

```sh
printf '/etc/tsubasa/\n/usr/bin/yamabiko\n/etc/init.d/yamabiko\n' >> /etc/sysupgrade.conf
```

## Seeing to it from your computer

OpenWrt's own web page has nothing of yamabiko. The panel on your computer drives it: on the *Machines*
page it makes a line for a new machine, and the router takes it:

```sh
echo 'tsubasa-join:…' | yamabiko -config /etc/tsubasa/yamabiko.toml -join
```

From then on the router is on that page, with its servers, settings and log. It is there too that it
becomes a newer release; without the panel, `yamabiko -update && /etc/init.d/yamabiko restart`.

## What to know

- **The router's resolver goes on answering the devices**, by IPv4 and IPv6: their names, `nas.lan`, what
  you have set there and what it blocks stay as they are. What it asks others goes through yamabiko, which
  sorts it. If it asks them encrypted (DNS over HTTPS or TLS), or runs as root, yamabiko finds at its start that
  it is not asked, and takes the devices' questions itself; names of the house are then not found.
- **All private networks behind the router are served**, one for guests too, and what the router's
  firewall keeps apart stays apart. `gateway.lan` names others.
- **What comes in from outside works as before**, by IPv4 and IPv6: a port that is let in to a NAS, or a
  service of the router's. It is answered by the line and not by the tunnel.
- **The devices are carried by IPv4.** What they begin by IPv6 to the internet is refused while yamabiko
  runs, and they take IPv4. `route.ipv6 = "direct"` has it go out by the line instead.
- **When it stops, or the server does not answer.** Stopped, all is as it was before, and the
  house is online by the line alone. With a server that does not answer, what is to go by it fails, and
  the rest works.
