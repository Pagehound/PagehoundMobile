import XCTest

final class FlowTests: XCTestCase {
  @MainActor func testLibrary() throws {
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
    capture("Shelf")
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
