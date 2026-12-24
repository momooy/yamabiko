# Android protect integration

This branch adds `mobile.Protector` and `StartTunnelProtected` so an Android
`VpnService` can protect every outbound socket via `VpnService.protect(fd)`,
preventing VPN routing loops. The original `StartTunnel` entry point is
unchanged for iOS.

Known limitation: node hostname resolution uses the system resolver and has
no protect hook; prefer IP literals or resolve in the Kotlin layer.

## Several exits at once

`mobile.NewProxy` makes a proxy that is independent of the package's own
`Start`/`Stop`; a Clash client runs one for each tsubasa node of a profile.
What two of them share in one process, as read in 310.30:

- the keys derived from passwords (`pskFor`), behind a lock, one derivation at
  a time (64 MiB each);
- the pools and tables of `relay`, `internal/fec` and `internal/mimic`, which
  are `sync.Pool`s or written once;
- the standard logger, which `ProxyOptions.Logf` replaces. What still goes to it
  is the control plane's and `streams.tcp = false`'s warning.

A SOCKS session, its netstack, its queue and its relay client belong to one
proxy.

`Proxy.StartOnDemand` has a tunnel only while a connection uses it. A tunnel
that is up opens a socket to the exit every second, to see whether the way out
has changed, and gives it to `protect`; it does so whether or not anything goes
through it.
