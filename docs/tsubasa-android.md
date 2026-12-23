# Android protect integration

This branch adds `mobile.Protector` and `StartTunnelProtected` so an Android
`VpnService` can protect every outbound socket via `VpnService.protect(fd)`,
preventing VPN routing loops. The original `StartTunnel` entry point is
unchanged for iOS.

Known limitation: node hostname resolution uses the system resolver and has
no protect hook; prefer IP literals or resolve in the Kotlin layer.
