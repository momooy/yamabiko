// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import XCTest

/// Goes through the application as a finger would, on a phone or a tablet that is simulated: it is
/// opened by a server's link (LINK, as TEST_RUNNER_LINK of xcodebuild's environment), started, seen
/// on every page, and stopped. The test's result has a picture of each.
final class Look: XCTestCase {
  private let app = XCUIApplication()

  override func setUp() { continueAfterFailure = false }

  /// What has this label, alone or before others that were put together with it.
  private func one(_ label: String) -> XCUIElement {
    app.descendants(matching: .any)
      .matching(NSPredicate(format: "label == %@ OR label BEGINSWITH %@", label, label + "\n"))
      .firstMatch
  }

  private func see(_ label: String, within seconds: TimeInterval = 15) {
    XCTAssert(one(label).waitForExistence(timeout: seconds), "there is no \(label)\n" + app.debugDescription)
  }

  private func tap(_ label: String) {
    see(label)
    one(label).tap()
  }

  private func shoot(_ name: String) {
    Thread.sleep(forTimeInterval: 1.5)  // for what moves to have come to rest
    let picture = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
    picture.name = name
    picture.lifetime = .keepAlways
    add(picture)
  }

  func testThroughItsPages() throws {
    app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
    app.launch()
    see("所在国家", within: 60)
    shoot("01-first")
    let link = ProcessInfo.processInfo.environment["LINK"] ?? "tsubasa://pw@192.0.2.1:443#here"
    app.open(try XCTUnwrap(URL(string: link)))
    see("开始运行")
    shoot("02-linked")
    tap("开始运行")
    see("运行状况", within: 40)
    see("运行中", within: 40)
    Thread.sleep(forTimeInterval: 5)  // for the figures to move
    shoot("03-on")
    app.swipeUp()
    shoot("04-below")
    for (n, page) in ["机器", "域名", "连接"].enumerated() {
      tap(page)
      shoot("1\(n)-\(page)")
    }
    tap("设置")
    shoot("20-settings")
    for (n, section) in ["分流", "隧道", "传输", "维护"].enumerated() {
      tap(section)
      shoot("2\(n + 1)-\(section)")
    }
    tap("服务器")
    tap("添加服务器")
    app.textFields.firstMatch.tap()
    shoot("30-adding")
    tap("取消")
    XCUIDevice.shared.appearance = .dark
    tap("运行")
    Thread.sleep(forTimeInterval: 3)
    shoot("40-night")
    XCUIDevice.shared.orientation = .landscapeLeft
    shoot("41-lying")
    XCUIDevice.shared.orientation = .portrait
    XCUIDevice.shared.appearance = .light
    app.switches.firstMatch.tap()
    see("已停止")
    shoot("50-off")
    XCTAssertEqual(app.state, .runningForeground)
  }
}
