// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import Flutter
import UIKit

/// yamabiko on a phone and on a tablet: the panel it has on a desktop (gui/), in an
/// application that has the system's VPN for it (Panel.swift, Vpn.swift).
@main
final class YamabikoApp: UIResponder, UIApplicationDelegate {
  private(set) lazy var panel = Panel()

  func application(
    _ application: UIApplication, configurationForConnecting session: UISceneSession,
    options: UIScene.ConnectionOptions
  ) -> UISceneConfiguration {
    let configuration = UISceneConfiguration(name: nil, sessionRole: session.role)
    configuration.delegateClass = Front.self
    return configuration
  }
}

/// What there is of it on the screen.
final class Front: UIResponder, UIWindowSceneDelegate {
  var window: UIWindow?
  private var panel: Panel? { (UIApplication.shared.delegate as? YamabikoApp)?.panel }

  func scene(
    _ scene: UIScene, willConnectTo session: UISceneSession, options: UIScene.ConnectionOptions
  ) {
    guard let scene = scene as? UIWindowScene, let panel else { return }
    panel.opened(by: options.urlContexts)
    let window = UIWindow(windowScene: scene)
    window.rootViewController = Around(panel.engine)
    window.makeKeyAndVisible()
    self.window = window
  }

  /// The line of an invitation or of a share, and a server's link, are addresses of this
  /// application's: the camera opens them from the code on another machine.
  func scene(_ scene: UIScene, openURLContexts contexts: Set<UIOpenURLContext>) {
    panel?.opened(by: contexts)
  }

  func sceneWillEnterForeground(_ scene: UIScene) { panel?.returned() }
}

/// Holds the panel, clear of the buttons that a window has at its corner on a tablet.
private final class Around: UIViewController {
  private let panel: FlutterViewController

  init(_ engine: FlutterEngine) {
    panel = FlutterViewController(engine: engine, nibName: nil, bundle: nil)
    super.init(nibName: nil, bundle: nil)
  }

  required init?(coder: NSCoder) { nil }

  override func viewDidLoad() {
    super.viewDidLoad()
    viewRespectsSystemMinimumLayoutMargins = false
    view.directionalLayoutMargins = .zero
    addChild(panel)
    panel.view.frame = view.bounds
    panel.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
    view.addSubview(panel.view)
    panel.didMove(toParent: self)

    // The panel is black until it has drawn something: the launch screen's colour goes on.
    let blank = UIView(frame: view.bounds)
    blank.autoresizingMask = panel.view.autoresizingMask
    blank.backgroundColor = .systemBackground
    view.addSubview(blank)
    panel.setFlutterViewDidRenderCallback { blank.removeFromSuperview() }
  }

  override func viewDidLayoutSubviews() {
    super.viewDidLayoutSubviews()
    guard #available(iOS 26.0, *) else { return }
    let clear = view.layoutGuide(for: .margins(cornerAdaptation: .vertical)).layoutFrame.minY
    let more = max(0, clear - view.safeAreaInsets.top)
    if panel.additionalSafeAreaInsets.top != more { panel.additionalSafeAreaInsets.top = more }
  }

  override var childForStatusBarStyle: UIViewController? { panel }
  override var childForStatusBarHidden: UIViewController? { panel }
  override var childForHomeIndicatorAutoHidden: UIViewController? { panel }
}
