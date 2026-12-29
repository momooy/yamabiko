// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import Foundation

/// What the application and its tunnel extension agree on.
enum Shared {
  /// Keys of the VPN configuration's providerConfiguration: yamabiko's
  /// configuration as text, and the keys derived from its passwords
  /// (MobileDeriveKeys), which the extension must not derive itself.
  static let configKey = "config"
  static let keysKey = "keys"
}

/// What the application asks its extension (handleAppMessage): a request to yamabiko's
/// control plane, answered in the extension's own process, after it has taken the keys that
/// come with it, if any do.
struct TunnelRequest: Sent {
  var method: String
  var target: String
  var body = ""
  var keys = ""
}

/// The answer: the status code and the body, as the control plane gave them.
struct TunnelAnswer: Sent {
  var status: Int
  var body: Data
}

/// Something that one of the two sends the other.
protocol Sent: Codable {}

extension Sent {
  var data: Data? {
    let coder = PropertyListEncoder()
    coder.outputFormat = .binary  // a body may be a picture
    return try? coder.encode(self)
  }

  init?(_ data: Data) {
    guard let sent = try? PropertyListDecoder().decode(Self.self, from: data) else { return nil }
    self = sent
  }
}
