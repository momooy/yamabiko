// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import Flutter
import UIKit
import Yamabiko

/// The panel, and what it asks of the application around it (gui/lib/phone.dart).
@MainActor
final class Panel {
  let engine = FlutterEngine(name: "panel")
  private let vpn = Vpn()
  private let channel: FlutterMethodChannel
  private var greeted = false
  private var line: String?  // that the application was opened by, before the panel was there

  init() {
    engine.run()
    channel = FlutterMethodChannel(name: "yamabiko", binaryMessenger: engine.binaryMessenger)
    vpn.changed = { [channel] now, why in
      channel.invokeMethod("vpn", arguments: [now.rawValue, why])
    }
    channel.setMethodCallHandler { [weak self] call, result in
      Task { @MainActor in
        do {
          result(try await self?.answer(call))
        } catch {
          result(FlutterError(code: call.method, message: error.localizedDescription, details: nil))
        }
      }
    }
  }

  /// The application is in front again.
  func returned() { vpn.forget() }

  func opened(by contexts: Set<UIOpenURLContext>) {
    guard let line = contexts.first?.url.absoluteString else { return }
    if greeted {
      channel.invokeMethod("opened", arguments: line)
    } else {
      self.line = line
    }
  }

  private func answer(_ call: FlutterMethodCall) async throws -> Any? {
    let ask = call.arguments as? [String: String] ?? [:]
    switch call.method {
    case "hello":
      await vpn.load()
      greeted = true
      return [
        "folder": Kept.folder.path,
        "name": UIDevice.current.name,
        "home": Locale.current.region?.identifier ?? "",
        "vpn": [vpn.now.rawValue, ""],
        "configured": FileManager.default.fileExists(atPath: Kept.file.path),
        "opened": line.map { $0 as Any } ?? NSNull(),
      ] as [String: Any]
    case "tunnel":
      let request = TunnelRequest(
        method: ask["method"] ?? "", target: ask["target"] ?? "", body: ask["body"] ?? "")
      guard let answer = await vpn.ask(request) else { return nil }
      return said(answer)
    case "settings":
      let path = Kept.file.path
      return try await said(
        away {
          let answer = MobileSettings(path, ask["method"], ask["target"], ask["body"])
          return TunnelAnswer(status: answer?.status ?? 500, body: answer?.body ?? Data())
        })
    case "first":
      try await Kept.begin(with: ask["pasted"] ?? "", home: ask["home"] ?? "")
    case "apply":
      return try await vpn.apply()
    case "start":
      try await vpn.start()
    case "stop":
      await vpn.stop()
    case "open":
      guard let address = call.arguments as? String, let url = URL(string: address) else {
        return false
      }
      return await UIApplication.shared.open(url)
    default:
      return FlutterMethodNotImplemented
    }
    return nil
  }

  private func said(_ answer: TunnelAnswer) -> [String: Any] {
    ["status": answer.status, "body": FlutterStandardTypedData(bytes: answer.body)]
  }
}
