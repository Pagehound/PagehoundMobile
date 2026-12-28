import XCTest

final class FlowTests: XCTestCase {
  @MainActor func signIn() -> XCUIApplication {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    let server = app.textFields["Server"]
    XCTAssertTrue(server.waitForExistence(timeout: 10))
    server.tap()
    server.typeText("127.0.0.1:29432")
    let username = app.textFields["Username"]
    username.tap()
    username.typeText("reader")
    let password = app.secureTextFields["Password"]
    password.tap()
    password.typeText("synthetic-fixture")
    app.buttons["Sign in"].tap()
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 12))
    return app
  }

  @MainActor func testAppearance() throws {
    // Seed the isolated web account with Light / Autumn / Same as main first.
    let app = signIn()
    let synced = XCTNSPredicateExpectation(
      predicate: NSPredicate(format: "value == %@", "Autumn"), object: app.buttons["Account"])
    wait(for: [synced], timeout: 8)
    capture("Website style")
    app.buttons["Account"].tap()
    app.buttons["Appearance"].tap()
    let save = app.buttons["Save appearance"]
    XCTAssertTrue(save.waitForExistence(timeout: 8))
    let style = app.descendants(matching: .any).matching(identifier: "appearance-style").firstMatch
    XCTAssertTrue(style.exists)
    XCTAssertFalse(save.isEnabled)
    style.tap()
    app.buttons["Dark"].firstMatch.tap()
    XCTAssertTrue(save.isEnabled)
    save.tap()
    let saved = XCTNSPredicateExpectation(
      predicate: NSPredicate(format: "exists == true AND enabled == false"), object: save)
    wait(for: [saved], timeout: 8)
    capture("Saved dark variant")
    app.navigationBars.buttons.firstMatch.tap()
    capture("Saved library")
    app.buttons["Account"].tap()
    app.buttons["Sign out"].tap()
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 5))
  }

  @MainActor func testLibrary() throws {
    let app = signIn()
    let server = app.textFields["Server"]
    capture("Shelf")
    app.buttons["Bracken"].firstMatch.tap()
    let together = app.buttons["Together"].firstMatch
    XCTAssertTrue(together.waitForExistence(timeout: 8))
    if !together.isSelected { together.tap() }
    app.navigationBars.buttons.firstMatch.tap()
    app.buttons["Listen"].tap()
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 15))
    capture("Player")
    app.buttons["Back 15 seconds"].tap()
    app.buttons["Bookmark position"].tap()
    app.buttons["Switch to reading"].tap()
    XCTAssertTrue(app.staticTexts["High tide"].waitForExistence(timeout: 8))
    capture("Narration")
    app.buttons["Hide marker"].tap()
    app.buttons["Pause"].tap()
    app.buttons["Use this reading position"].tap()
    app.buttons["Next section"].tap()
    XCTAssertTrue(app.staticTexts["Low tide"].firstMatch.waitForExistence(timeout: 8))
    app.buttons["Bookmark page"].tap()
    app.buttons["Play"].tap()
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 8))
    app.swipeUp()
    // The second section starts at 25s. A real scroll maps to track two
    // around 42s, then a periodic observation runs before the final pause.
    let moved = app.buttons.matching(
      NSPredicate(format: "label CONTAINS ' of ' AND label CONTAINS '0:4'")
    ).firstMatch
    XCTAssertTrue(moved.waitForExistence(timeout: 8))
    capture("Manual reading while listening")
    let advanced = app.buttons.matching(
      NSPredicate(format: "label CONTAINS ' of ' AND label CONTAINS '1:0'")
    ).firstMatch
    XCTAssertTrue(advanced.waitForExistence(timeout: 23))
    app.buttons["Pause"].tap()
    capture("After autosave and pause")
    app.navigationBars.buttons.firstMatch.tap()
    app.navigationBars.buttons.firstMatch.tap()
    app.buttons["Account"].tap()
    app.buttons["Sign out"].tap()
    XCTAssertTrue(server.waitForExistence(timeout: 5))
  }

  @MainActor func capture(_ name: String) {
    let file = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
    file.name = name
    file.lifetime = .keepAlways
    add(file)
  }
}
