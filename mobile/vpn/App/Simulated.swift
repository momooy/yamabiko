// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

#if targetEnvironment(simulator)

import Foundation
import Yamabiko

/// A simulator has no VPN. The tunnel runs in the application's own process there, on an
/// adapter that nothing comes out of: the servers, the names and the panel are what they are
/// on a phone, and no other application's traffic goes through it.
@MainActor
final class Vpn {
  var changed: ((VpnState, String) -> Void)?
  private(set) var now = VpnState.off

  private func turns(_ to: VpnState, _ why: String = "") {
    now = to
    changed?(to, why)
  }

  func load() async {}
  func forget() {}

  func start() async throws {
    guard now == .off else { return }
    let text = try Kept.configuration
    let state = Kept.folder.appendingPathComponent("tunnel", isDirectory: true)
    try FileManager.default.createDirectory(at: state, withIntermediateDirectories: true)
    turns(.starting)
    do {
      try await away {
        var error: NSError?
        _ = MobileStartTunnel(text, state.path, Nothing(), &error)
        if let error { throw error }
      }
      turns(.on)
    } catch {
      turns(.off, error.localizedDescription)
    }
  }

  func stop() async {
    guard now == .on else { return }
    turns(.stopping)
    try? await away { MobileStopTunnel() }
    turns(.off)
  }

  func apply() async throws -> String? {
    try await ask(TunnelRequest(method: "POST", target: "/take", body: try Kept.configuration))?.said
  }

  func ask(_ request: TunnelRequest) async -> TunnelAnswer? {
    guard now == .on else { return nil }
    return try? await away {
      MobileTunnelControl(request.method, request.target, request.body).map {
        TunnelAnswer(status: $0.status, body: $0.body ?? Data())
      }
    }
  }
}

private final class Nothing: NSObject, MobilePacketFlowProtocol {
  func writePacket(_ packet: Data?) {}
  func changeSettings(_ settings: String?) {}
}

#endif
