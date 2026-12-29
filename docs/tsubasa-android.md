# yamabiko inside an Android VPN application

A Clash client for Android runs yamabiko's proxy mode beside its own engine.
`mobile.Protector` is `VpnService.protect`: `Proxy.StartProtected` and
`Proxy.StartOnDemand` give it every socket towards the exit before it connects,
so that none loops into the adapter.

The adapter mode (`StartTunnel`) has no such hook. Up to 310.30 this fork had
`StartTunnelProtected`, which nothing used; from 313 on that mode opens sockets
in more places than it covered, and it is gone rather than half right.

An exit's host name is resolved by the system, which has no protect hook:
prefer an IP address.

## Several exits at once

`mobile.NewProxy` makes a proxy that is independent of the package's own
`Start`/`Stop`; a Clash client runs one for each tsubasa node of a profile.
What two of them share in one process, as read in 313.43:

- the keys derived from passwords (`pskFor`), behind a lock, one derivation at
  a time (64 MiB each);
- what is known of each exit's hello and of the look's sites (`Hellos`,
  `Sites`), by exit, behind locks;
- the pools and tables of `relay`, `internal/fec` and `internal/mimic`, which
  are `sync.Pool`s or written once;
- the standard logger, which `ProxyOptions.Logf` replaces. What still goes to it
  is the control plane's and `streams.tcp = false`'s warning.

A SOCKS session, its netstack, its queue and its relay client belong to one
proxy.

`Proxy.StartOnDemand` has a tunnel only while a connection uses it. A tunnel
that is up opens a socket to the exit every second where the system does not say
when the network changes, as Android does not to an application, to see whether
the way out has, and gives it to `protect`; it does so whether or not anything
goes through it, but not while it rests (`Proxy.SetResting`).
