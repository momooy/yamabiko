import Cocoa
import FlutterMacOS

class MainFlutterWindow: NSWindow {
  override func awakeFromNib() {
    let flutterViewController = FlutterViewController()
    self.contentViewController = flutterViewController
    // No title bar over the panel: the bar across its top is one
    // (lib/windowbar.dart), and has the window's buttons in it.
    self.styleMask.insert(.fullSizeContentView)
    self.titlebarAppearsTransparent = true
    self.titleVisibility = .hidden
    placeButtons()
    // As the Windows runner opens it, 1280 by 720, where every page's tabs
    // fit; less on a screen that has less.
    var size = NSSize(width: 1280, height: 720)
    if let screen = NSScreen.main?.visibleFrame.size {
      size = NSSize(width: min(size.width, screen.width), height: min(size.height, screen.height))
    }
    self.setContentSize(size)
    self.center()

    RegisterGeneratedPlugins(registry: flutterViewController)

    // What is asked while the panel is not in front (lib/notice.dart): its icon
    // in the Dock jumps until somebody looks.
    let notice = FlutterMethodChannel(name: "yamabiko/notice", binaryMessenger: flutterViewController.engine.binaryMessenger)
    var calls: Int?
    notice.setMethodCallHandler { call, result in
      if let before = calls { NSApp.cancelUserAttentionRequest(before) }
      calls = call.method == "show" ? NSApp.requestUserAttention(.criticalRequest) : nil
      result(calls != nil)
    }

    super.awakeFromNib()
  }

  /// Puts the window's three buttons in the middle of the panel's bar, 40 down
  /// from its top.
  private func placeButtons() {
    let buttons = [ButtonType.closeButton, .miniaturizeButton, .zoomButton].compactMap { standardWindowButton($0) }
    guard buttons.count == 3, let bar = buttons[0].superview else { return }
    let step = buttons[1].frame.minX - buttons[0].frame.minX
    for (i, button) in buttons.enumerated() {
      button.translatesAutoresizingMaskIntoConstraints = false
      button.leftAnchor.constraint(equalTo: bar.leftAnchor, constant: 20 + CGFloat(i) * step).isActive = true
      button.centerYAnchor.constraint(equalTo: bar.topAnchor, constant: 40).isActive = true
    }
    // The title bar there still is, though nobody sees it, is made as high as
    // the panel's: they take no clicks below it, and it moves the window.
    let more = NSTitlebarAccessoryViewController()
    more.view = NSView(frame: NSRect(x: 0, y: 0, width: 0, height: 76 - (frame.height - contentLayoutRect.height)))
    addTitlebarAccessoryViewController(more)
  }
}
