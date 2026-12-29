// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import Foundation
import Yamabiko

/// What the application keeps: the configuration, and what the panel is set to.
enum Kept {
  /// Nothing in it can be read while the phone is locked: what is made in a folder has the
  /// folder's protection.
  static let folder: URL = {
    let files = FileManager.default
    let folder = files.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
    try? files.createDirectory(at: folder, withIntermediateDirectories: true)
    try? files.setAttributes([.protectionKey: FileProtectionType.complete], ofItemAtPath: folder.path)
    return folder
  }()
  static let file = folder.appendingPathComponent("yamabiko.toml")

  static var configuration: String {
    get throws { try String(contentsOf: file, encoding: .utf8) }
  }

  /// Makes the first configuration, of what was pasted.
  static func begin(with pasted: String, home: String) async throws {
    let text = try await away { () throws -> String in
      var error: NSError?
      let text = MobileFirstConfig(pasted, home, &error)
      if let error { throw error }
      return text
    }
    try text.write(to: file, atomically: true, encoding: .utf8)
  }
}

extension TunnelAnswer {
  /// What was said, where it was not refused.
  var said: String {
    get throws {
      let words = String(decoding: body, as: UTF8.self)
      guard status < 300 else {
        throw NSError(domain: "yamabiko", code: status, userInfo: [NSLocalizedDescriptionKey: words])
      }
      return words
    }
  }
}

/// Does what may take a while, a derivation or a question over the network, beside the panel.
func away<T: Sendable>(_ what: @escaping @Sendable () throws -> T) async throws -> T {
  try await Task.detached(priority: .userInitiated, operation: what).value
}

/// How the VPN is, by the names the panel has for it.
enum VpnState: String { case off, starting, on, stopping }
