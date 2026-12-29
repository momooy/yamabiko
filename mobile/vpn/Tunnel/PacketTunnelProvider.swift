// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import Foundation
import NetworkExtension
import Yamabiko
import os

/// The system's VPN service for yamabiko. The system owns the adapter: this
/// class tells it what the adapter is to have, hands the Go core (package
/// mobile, bound by gomobile as Yamabiko) every packet the system reads from
/// the adapter, and writes to the adapter every packet the core gives it. The
/// tunnel, the names, the streams and the lanes are the core's, the same code
/// the yamabiko command runs with an adapter of its own.
final class PacketTunnelProvider: NEPacketTunnelProvider {
  private let log = Logger(subsystem: "yamabiko", category: "tunnel")
  private let adapter = Adapter()
  private var watch: DispatchSourceTimer?
  private var reading = false
  private let settings = DispatchQueue(label: "yamabiko.settings")
  private var given = false  // the adapter has its first settings
  private var later: Wanted?  // what the core wanted it to have before it had those

  override func startTunnel(
    options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void
  ) {
    guard
      let proto = protocolConfiguration as? NETunnelProviderProtocol,
      let conf = proto.providerConfiguration,
      let config = conf[Shared.configKey] as? String
    else {
      completionHandler(problem("the VPN configuration carries no yamabiko configuration"))
      return
    }
    MobileSetMemoryLimit(memoryLimit())
    take(keys: conf[Shared.keysKey] as? String ?? "")
    adapter.flow = packetFlow
    adapter.change = { [weak self] json in self?.change(json) }
    let state = stateDirectory()

    // StartTunnel waits a few seconds for the exit, and is up without it then.
    DispatchQueue.global(qos: .userInitiated).async {
      var error: NSError?
      let settings = MobileStartTunnel(config, state, self.adapter, &error)
      if let error {
        completionHandler(self.problem(error.localizedDescription))
        return
      }
      guard let wanted = Wanted(json: settings) else {
        MobileStopTunnel()
        completionHandler(self.problem("the core said nothing of what the adapter is to have"))
        return
      }
      self.apply(wanted, outside: wanted.outside) { error in
        if let error {
          MobileStopTunnel()
          completionHandler(error)
          return
        }
        self.reading = true
        self.read()
        self.watchCore()
        completionHandler(nil)
        self.settings.async {
          self.given = true
          if let later = self.later { self.applyLater(later) }
          self.later = nil
        }
      }
    }
  }

  override func stopTunnel(
    with reason: NEProviderStopReason, completionHandler: @escaping () -> Void
  ) {
    log.notice("stopped, for reason \(reason.rawValue, privacy: .public)")
    reading = false
    watch?.cancel()
    watch = nil
    DispatchQueue.global(qos: .userInitiated).async {
      MobileStopTunnel()
      completionHandler()
    }
  }

  /// The application's questions, through the core's control plane in this process (no
  /// port is opened). One that waits for news has a thread to itself while it does.
  override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)?) {
    guard let request = TunnelRequest(messageData) else {
      completionHandler?(nil)
      return
    }
    DispatchQueue.global(qos: .userInitiated).async {
      self.take(keys: request.keys)
      let answer = MobileTunnelControl(request.method, request.target, request.body)
      completionHandler?(
        TunnelAnswer(status: answer?.status ?? 500, body: answer?.body ?? Data()).data)
    }
  }

  /// Takes the keys that the application derived: deriving one here would take 64 MiB, more
  /// than this process is allowed.
  private func take(keys: String) {
    var error: NSError?
    if !keys.isEmpty, !MobilePrimeKeys(keys, &error) {
      log.error("the keys from the application were not taken: \(error?.localizedDescription ?? "?", privacy: .public)")
    }
  }

  // MARK: the adapter's settings

  /// What the adapter is to have from now on: an exit was chosen where there was
  /// none, or without one the machines of the network are others.
  private func change(_ json: String) {
    guard let wanted = Wanted(json: json) else { return }
    settings.async {
      if self.given { self.applyLater(wanted) } else { self.later = wanted }
    }
  }

  private func applyLater(_ wanted: Wanted) {
    apply(wanted, outside: wanted.outside) { error in
      if let error {
        self.log.error("the system did not take the adapter's new settings: \(error.localizedDescription, privacy: .public)")
      }
    }
  }

  /// Gives the adapter its address, routes and resolvers. The networks to
  /// keep outside are the servers and, unless the configuration sends
  /// everything in, the direct networks -- some thousands. Should the system
  /// refuse a list that long, it is tried again with the servers alone: the
  /// core sends out by itself what arrives for a direct network.
  private func apply(_ wanted: Wanted, outside: [String], done: @escaping (Error?) -> Void) {
    let servers = wanted.outside.filter { $0.hasSuffix("/32") }
    let remote = servers.first.map { String($0.dropLast(3)) } ?? "127.0.0.1"
    let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: remote)

    let v4 = NEIPv4Settings(addresses: [wanted.address], subnetMasks: [mask(wanted.prefix)])
    // Without an exit only what is for the other machines comes in.
    v4.includedRoutes = wanted.inside.map { $0.compactMap(route) } ?? [NEIPv4Route.default()]
    v4.excludedRoutes = outside.compactMap(route)
    settings.ipv4Settings = v4

    if wanted.ipv6 {
      // IPv6 comes into the adapter too, so that nothing goes beside the
      // tunnel. The core carries it where the config says so, and the adapter
      // then has the address the config gives it; otherwise the core refuses
      // it, applications fall back to IPv4, and any address will do.
      let v6 = NEIPv6Settings(
        addresses: [wanted.address6 ?? "fd79:616d:6162::2"],
        networkPrefixLengths: [NSNumber(value: wanted.prefix6 ?? 64)])
      v6.includedRoutes = [NEIPv6Route.default()]
      settings.ipv6Settings = v6
    }
    if !wanted.dns.isEmpty {
      let dns = NEDNSSettings(servers: wanted.dns)
      // Every name is asked of these, by way of the adapter; without an exit
      // the names of the other machines, "nas" as well as "nas.internal".
      dns.matchDomains = wanted.names ?? [""]
      dns.searchDomains = wanted.names
      settings.dnsSettings = dns
    }
    settings.mtu = NSNumber(value: wanted.mtu)

    setTunnelNetworkSettings(settings) { error in
      if let error, outside.count > servers.count {
        self.log.error(
          "the system did not take \(outside.count, privacy: .public) networks to keep outside (\(error.localizedDescription, privacy: .public)): trying with the servers alone")
        self.apply(wanted, outside: servers, done: done)
        return
      }
      done(error)
    }
  }

  private func mask(_ prefix: Int) -> String {
    let bits: UInt32 = prefix <= 0 ? 0 : (prefix >= 32 ? ~0 : ~UInt32(0) << UInt32(32 - prefix))
    return "\(bits >> 24).\((bits >> 16) & 0xff).\((bits >> 8) & 0xff).\(bits & 0xff)"
  }

  /// "198.51.100.0/24" as a route.
  private func route(_ network: String) -> NEIPv4Route? {
    let parts = network.split(separator: "/")
    guard parts.count == 2, let prefix = Int(parts[1]), (0...32).contains(prefix) else {
      return nil
    }
    return NEIPv4Route(destinationAddress: String(parts[0]), subnetMask: mask(prefix))
  }

  // MARK: packets

  /// Reads the adapter for as long as the tunnel runs: each packet goes to
  /// the core.
  private func read() {
    packetFlow.readPackets { [weak self] packets, _ in
      guard let self, self.reading else { return }
      for packet in packets {
        MobileInputPacket(packet)
      }
      self.read()
    }
  }

  /// A core that has ended by itself takes the VPN down with it, with the
  /// reason it gave.
  private func watchCore() {
    let timer = DispatchSource.makeTimerSource(queue: .global(qos: .utility))
    timer.schedule(deadline: .now() + 2, repeating: 2)
    timer.setEventHandler { [weak self] in
      guard let self, self.reading, !MobileTunnelRunning() else { return }
      self.reading = false
      let why = MobileTunnelLastError()
      self.cancelTunnelWithError(self.problem(why.isEmpty ? "the tunnel ended" : why))
    }
    timer.resume()
    watch = timer
  }

  // MARK: small things

  /// What the Go runtime is told to keep within, in megabytes. The system ends
  /// this process the moment it passes its allowance, 50 MB on the versions
  /// known, and leaves no report of it: to the person the VPN has turned itself
  /// off. So the core gets what is left of that now, less what it goes over its
  /// limit by for a moment (2 MB) and what the rest of the process grows by.
  private func memoryLimit() -> Int {
    let left = Int(os_proc_available_memory()) >> 20  // zero where the system does not say
    return left == 0 ? 34 : max(left - 4, 16)
  }

  /// Where the core keeps what its probes found, between runs.
  private func stateDirectory() -> String {
    guard
      let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)
        .first
    else { return "" }
    let dir = base.appendingPathComponent("yamabiko", isDirectory: true)
    do {
      try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    } catch {
      return ""
    }
    return dir.path
  }

  private func problem(_ text: String) -> NSError {
    log.error("\(text, privacy: .public)")
    return NSError(domain: "yamabiko", code: 1, userInfo: [NSLocalizedDescriptionKey: text])
  }
}

/// What the core says the adapter is to be given (yamabiko.TunnelSettings).
private struct Wanted: Decodable {
  let address: String
  let prefix: Int
  let mtu: Int
  let dns: [String]
  let outside: [String]
  let ipv6: Bool
  let address6: String?
  let prefix6: Int?
  let inside: [String]?
  let names: [String]?

  init?(json: String) {
    guard let data = json.data(using: .utf8),
      let wanted = try? JSONDecoder().decode(Wanted.self, from: data)
    else { return nil }
    self = wanted
  }
}

/// The adapter, as the core writes to it.
private final class Adapter: NSObject, MobilePacketFlowProtocol {
  weak var flow: NEPacketTunnelFlow?
  var change: ((String) -> Void)?

  func changeSettings(_ settings: String?) {
    if let settings { change?(settings) }
  }

  func writePacket(_ packet: Data?) {
    guard let packet, !packet.isEmpty, let flow else { return }
    // The bytes are the core's and valid during this call alone: copied.
    let copy = packet.withUnsafeBytes { Data(bytes: $0.baseAddress!, count: $0.count) }
    let family = (copy[copy.startIndex] >> 4) == 6 ? AF_INET6 : AF_INET
    flow.writePackets([copy], withProtocols: [NSNumber(value: family)])
  }
}
