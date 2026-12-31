import XCTest

final class FlowTests: XCTestCase {
  @MainActor func freshLaunch() -> XCUIApplication {
    continueAfterFailure = false
    let app = XCUIApplication()
    app.launch()
    if !app.textFields["Server"].waitForExistence(timeout: 2) {
      tap(app.buttons["Account"])
      tap(app.buttons["Sign out"])
      confirmRemoval(app)
    }
    return app
  }

  @MainActor func submitLogin(username name: String = "reader", port: Int = 29432) -> XCUIApplication {
    let app = freshLaunch()
    let server = app.textFields["Server"]
    XCTAssertTrue(server.waitForExistence(timeout: 10))
    server.tap()
    server.typeText("127.0.0.1:\(port)")
    let username = app.textFields["Username"]
    username.tap()
    username.typeText(name)
    let password = app.secureTextFields["Password"]
    password.tap()
    password.typeText("synthetic-fixture")
    app.buttons["Sign in"].tap()
    return app
  }

  @MainActor func signIn() -> XCUIApplication {
    let app = submitLogin()
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 12))
    return app
  }

  @MainActor func confirmRemoval(_ app: XCUIApplication) {
    let button = app.buttons["Sign out and remove downloads"].firstMatch
    if button.waitForExistence(timeout: 2) { button.tap() }
  }

  @MainActor func revealReader(_ app: XCUIApplication) {
    let tools = app.buttons["Reading options"].firstMatch
    if !tools.exists {
      app.coordinate(withNormalizedOffset: CGVector(dx: 0.42, dy: 0.32)).tap()
    }
    XCTAssertTrue(tools.waitForExistence(timeout: 3))
  }

  @MainActor func testReadingFocus() {
    let app = signIn()
    tap(app.buttons["Bracken"].firstMatch)
    tap(app.buttons["Read Along"].firstMatch)
    let choice = app.buttons["Start at listening position"]
    if choice.waitForExistence(timeout: 1) { choice.tap() }
    let paragraph = app.staticTexts.matching(
      NSPredicate(format: "label BEGINSWITH 'The sand was still wet'")
    ).firstMatch
    XCTAssertTrue(paragraph.waitForExistence(timeout: 8))
    Thread.sleep(forTimeInterval: 0.6)
    capture("Reading focus")
    let tools = app.buttons["Reading options"].firstMatch
    XCTAssertFalse(tools.exists)
    XCTAssertFalse(app.buttons["Pause"].exists)
    let top = paragraph.frame.minY
    paragraph.tap()
    XCTAssertTrue(tools.waitForExistence(timeout: 3))
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 3))
    XCTAssertEqual(paragraph.frame.minY, top, accuracy: 1)
    XCTAssertGreaterThanOrEqual(top - tools.frame.maxY, 24)
    capture("Reader controls")
    XCTAssertTrue(tools.waitForNonExistence(timeout: 8))
    XCTAssertFalse(app.buttons["Pause"].exists)
    revealReader(app)
    tap(app.buttons["Pause"].firstMatch)
    tap(app.buttons["Contents"].firstMatch)
    tap(app.buttons["Low tide"].firstMatch)
    let second = app.staticTexts["Low tide"].firstMatch
    XCTAssertTrue(second.waitForExistence(timeout: 5))
    XCTAssertGreaterThanOrEqual(second.frame.minY - tools.frame.maxY, 24)
    capture("Next section")
    let line = second.frame.minY
    for _ in 0..<10 {
      second.tap()
      XCTAssertFalse(tools.exists)
      second.tap()
      XCTAssertTrue(tools.exists)
      XCTAssertEqual(second.frame.minY, line, accuracy: 1)
    }
    app.swipeUp()
    XCTAssertFalse(tools.exists)
    capture("Manual reading")
    Thread.sleep(forTimeInterval: 1)
    let first = app.coordinate(withNormalizedOffset: .init(dx: 0.003, dy: 0.48))
    let end = app.coordinate(withNormalizedOffset: .init(dx: 0.88, dy: 0.49))
    first.press(forDuration: 0.1, thenDragTo: end)
    XCTAssertTrue(app.buttons["Book options"].firstMatch.waitForExistence(timeout: 5))
  }

  // Uses Bracken from the expanded synthetic library.
  @MainActor func testBookDetails() {
    let app = signIn()
    tap(app.buttons["Bracken"].firstMatch)
    let rating = app.buttons["Your rating"].firstMatch
    XCTAssertTrue(rating.waitForExistence(timeout: 8))
    let book = app.staticTexts.matching(
      NSPredicate(format: "label BEGINSWITH %@", "Bracken begins with a letter")
    ).firstMatch
    XCTAssertTrue(book.waitForExistence(timeout: 5))
    XCTAssertLessThan(rating.frame.maxY, app.buttons["Read"].firstMatch.frame.minY)
    XCTAssertGreaterThanOrEqual(rating.frame.height, 44)
    capture("Book details")
    if app.buttons["More"].firstMatch.exists {
      tap(app.buttons["More"].firstMatch)
      XCTAssertTrue(app.buttons["Less"].firstMatch.waitForExistence(timeout: 3))
    }
    XCTAssertTrue(book.label.contains("June & her brother"))
    XCTAssertTrue(book.label.contains("still running."))
    XCTAssertFalse(book.label.contains("<"))
    XCTAssertFalse(book.label.contains("color:red"))
    capture("Description")
    tap(app.buttons["Sea Glass"].firstMatch)
    XCTAssertTrue(app.staticTexts["Sea Glass"].firstMatch.waitForExistence(timeout: 5))
    tap(app.navigationBars.buttons.firstMatch)
    XCTAssertTrue(app.buttons["Less"].firstMatch.waitForExistence(timeout: 5))
    if app.buttons["Less"].firstMatch.exists { tap(app.buttons["Less"].firstMatch) }
    func expect(_ value: String) {
      XCTAssertTrue(
        app.buttons.matching(
          NSPredicate(format: "label == %@ AND value == %@", "Your rating", value)
        ).firstMatch.waitForExistence(timeout: 6))
    }
    tap(rating)
    tap(app.buttons["3 stars"].firstMatch)
    expect("3 of 5 stars")
    capture("Three stars")
    tap(rating)
    capture("Rating choices")
    tap(app.buttons["Clear rating"].firstMatch)
    expect("Not rated")
    capture("Unrated")
    tap(rating)
    tap(app.buttons["4 stars"].firstMatch)
    expect("4 of 5 stars")
    capture("Rated")
    tap(app.buttons["Manage editions"].firstMatch)
    tap(app.buttons["Edit metadata"].firstMatch)
    let field = app.descendants(matching: .any).matching(
      NSPredicate(format: "value BEGINSWITH %@", "<P><I>Bracken</I>")
    ).firstMatch
    XCTAssertTrue(field.waitForExistence(timeout: 6))
    tap(app.buttons["Cancel"].firstMatch)
  }

  @MainActor private func checkAccountActions(
    _ app: XCUIApplication, reconnect: String? = nil, downloads: Bool = true
  ) {
    XCTAssertFalse(app.buttons["Account settings"].exists)
    var expected = [String]()
    if downloads { expected.append("Downloads") }
    expected += [reconnect ?? "Appearance", "Sign out"]
    for name in expected {
      let buttons = app.buttons.matching(identifier: name)
      XCTAssertTrue(buttons.firstMatch.waitForExistence(timeout: 5), name)
      XCTAssertEqual(buttons.count, 1, name)
      XCTAssertGreaterThanOrEqual(buttons.firstMatch.frame.height, 44, name)
    }
    XCTAssertFalse(app.buttons[reconnect == nil ? "Reconnect" : "Appearance"].exists)
    if !downloads { XCTAssertFalse(app.buttons["Downloads"].exists) }
  }

  @MainActor func testAccountWithoutDownloads() {
    let app = submitLogin(username: "guest")
    tap(app.buttons["Account"])
    checkAccountActions(app, downloads: false)
    capture("Guest account")
    tap(app.buttons["Sign out"])
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 8))
  }

  @MainActor func testDownloads() throws {
    let app = signIn()
    tap(app.buttons["Account"])
    checkAccountActions(app)
    capture("Online account")
    XCTAssertTrue(app.links["Privacy policy"].waitForExistence(timeout: 5))
    tap(app.navigationBars.buttons.firstMatch)
    tap(app.buttons["Account"])
    tap(app.buttons["Downloads"])
    let audio = app.switches["Audiobooks"].firstMatch
    XCTAssertTrue(audio.waitForExistence(timeout: 8))
    XCTAssertEqual(audio.value as? String, "0")
    XCTAssertEqual(app.switches["EPUBs"].firstMatch.value as? String, "1")
    XCTAssertEqual(app.switches["Read Along timing"].firstMatch.value as? String, "1")
    capture("Download settings")
    audio.tap()
    Thread.sleep(forTimeInterval: 2)
    XCTAssertEqual(audio.value as? String, "1")
    audio.tap()
    Thread.sleep(forTimeInterval: 1)
    tap(app.navigationBars.buttons.firstMatch)
    tap(app.navigationBars.buttons.firstMatch)
    tap(app.buttons["Bracken"].firstMatch)
    tap(app.buttons["Book options"])
    tap(app.buttons["Downloads"])
    func save(_ name: String) {
      let remove = app.buttons["Remove " + name].firstMatch
      if remove.waitForExistence(timeout: 2) { return }
      let download = app.buttons["Download " + name].firstMatch
      tap(download)
      tap(app.buttons["Download"].firstMatch)
      XCTAssertTrue(remove.waitForExistence(timeout: 15))
    }
    save("EPUB")
    save("Audiobook")
    save("Read Along timing")
    capture("Saved editions")
    app.terminate()
    app.launch()
    tap(app.buttons["Account"])
    tap(app.buttons["Downloads"])
    tap(app.buttons["Open offline library"].firstMatch)
    XCTAssertTrue(offlineLine(app).waitForExistence(timeout: 10))
    XCTAssertFalse(app.buttons["Activity"].exists)
    XCTAssertTrue(app.buttons["Collections"].exists)
    tap(app.buttons["Library"])
    XCTAssertTrue(app.buttons["Filter library"].waitForExistence(timeout: 5))
    XCTAssertFalse(app.buttons["Upload book"].exists)
    tap(app.buttons["View options"])
    for name in ["Refresh library", "Administration", "Library tools"] {
      XCTAssertFalse(app.buttons[name].exists, name)
    }
    tap(app.buttons["Show list"])
    tap(app.buttons["Home"])
    tap(app.buttons["Account"])
    checkAccountActions(app, reconnect: "Reconnect")
    capture("Offline account")
    XCTAssertTrue(app.links["Privacy policy"].waitForExistence(timeout: 5))
    // A reconnection keeps the page that is open.
    tap(app.buttons["Reconnect"])
    XCTAssertTrue(app.buttons["Appearance"].waitForExistence(timeout: 12))
    tap(app.buttons["Downloads"])
    tap(app.buttons["Open offline library"].firstMatch)
    XCTAssertTrue(offlineLine(app).waitForExistence(timeout: 10))
    capture("Offline library")
    tap(app.buttons["Bracken"].firstMatch)
    XCTAssertTrue(app.buttons["Read Along"].waitForExistence(timeout: 8))
    Thread.sleep(forTimeInterval: 0.75)
    XCTAssertFalse(app.buttons["Your rating"].exists)
    capture("Offline details")
    tap(app.buttons["Read Along"])
    XCTAssertTrue(app.staticTexts["High tide"].firstMatch.waitForExistence(timeout: 8))
    revealReader(app)
    XCTAssertTrue(app.buttons["Pause"].firstMatch.waitForExistence(timeout: 12))
    XCTAssertTrue(app.staticTexts["High tide"].firstMatch.waitForExistence(timeout: 8))
    capture("Offline Read Along")
    tap(app.buttons["Pause"].firstMatch)
    tap(app.buttons["Reading options"])
    capture("Offline typography")
    tap(app.buttons["Done"])
  }

  @MainActor func offlineLine(_ app: XCUIApplication) -> XCUIElement {
    app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'Offline. Library from today, '")).firstMatch
  }

  // Needs scripts/outage.py in front of the fixture.
  func connection(_ mode: String) throws {
    var request = URLRequest(url: URL(string: "http://127.0.0.1:29435/" + mode)!)
    request.timeoutInterval = 3
    let done = expectation(description: mode)
    nonisolated(unsafe) var ready = false
    URLSession.shared.dataTask(with: request) { _, reply, _ in
      ready = (reply as? HTTPURLResponse)?.statusCode == 200
      done.fulfill()
    }.resume()
    wait(for: [done], timeout: 5)
    if !ready { throw XCTSkip("Run scripts/outage.py for this test.") }
  }

  @MainActor func testOfflineLibrary() throws {
    try connection("up")
    let app = submitLogin(port: 29434)
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 15))
    app.terminate()
    try connection("refuse")
    app.launch()
    XCTAssertTrue(offlineLine(app).waitForExistence(timeout: 10))
    XCTAssertTrue(app.buttons["Bracken"].firstMatch.waitForExistence(timeout: 5))
    XCTAssertFalse(app.buttons["Listen"].exists)
    XCTAssertFalse(app.buttons["Activity"].exists)
    capture("Offline home")
    tap(app.buttons["Library"])
    // An audiobook, which isn't downloaded automatically.
    let recording = app.buttons["Signals"].firstMatch
    for _ in 0..<8 where !recording.isHittable { app.swipeUp() }
    tap(recording)
    XCTAssertTrue(app.staticTexts["Connect to read or listen."].waitForExistence(timeout: 5))
    XCTAssertFalse(app.buttons["Read"].exists)
    capture("Offline undownloaded book")
    app.navigationBars.buttons.element(boundBy: 0).tap()
    tap(app.buttons["Collections"])
    XCTAssertTrue(offlineLine(app).waitForExistence(timeout: 5))
    XCTAssertFalse(app.buttons["New collection"].exists)
    capture("Offline collections")

    // Asking for a connection that isn't there keeps the library open.
    tap(app.buttons["Reconnect"])
    XCTAssertTrue(app.buttons["Dismiss"].waitForExistence(timeout: 10))
    app.buttons["Dismiss"].tap()
    XCTAssertTrue(offlineLine(app).exists)

    // The library comes back where the reader is.
    tap(app.buttons["Library"])
    let title = app.buttons["Winter Light"].firstMatch
    for _ in 0..<8 where !title.isHittable { app.swipeUp() }
    XCTAssertTrue(title.isHittable)
    Thread.sleep(forTimeInterval: 1)
    let place = title.frame.minY
    capture("Before the connection returns")
    try connection("up")
    let more = app.buttons["View options"]
    Thread.sleep(forTimeInterval: 40)
    capture("After the connection returns")
    XCTAssertEqual(title.frame.minY, place, accuracy: 1)
    for _ in 0..<12 where !more.isHittable { app.swipeDown() }
    tap(more)
    XCTAssertTrue(app.buttons["Refresh library"].waitForExistence(timeout: 3))
    app.terminate()

    // A server that never answers must not hold back the library.
    try connection("silent")
    app.launch()
    XCTAssertTrue(offlineLine(app).waitForExistence(timeout: 9))
    tap(app.buttons["Account"])
    tap(app.buttons["Sign out"])
    confirmRemoval(app)
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 10))
    XCTAssertFalse(app.buttons["Open offline library"].exists)
    app.terminate()
    app.launch()
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 10))
    XCTAssertFalse(app.buttons["Open offline library"].exists)
    try connection("up")
  }

  // A place reached offline goes on after the connection returns, with one
  // review in Downloads.
  @MainActor func testOfflineListening() throws {
    try connection("up")
    let app = submitLogin(port: 29434)
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 15))
    tap(app.buttons["Bracken"].firstMatch)
    tap(app.buttons["Book options"])
    tap(app.buttons["Downloads"])
    let saved = app.buttons["Remove Audiobook"].firstMatch
    if !saved.waitForExistence(timeout: 2) {
      tap(app.buttons["Download Audiobook"].firstMatch)
      tap(app.buttons["Download"].firstMatch)
      XCTAssertTrue(saved.waitForExistence(timeout: 20))
    }
    app.terminate()
    try connection("refuse")
    app.launch()
    XCTAssertTrue(offlineLine(app).waitForExistence(timeout: 10))
    tap(app.buttons["Listen"].firstMatch)
    XCTAssertTrue(app.buttons["Pause"].firstMatch.waitForExistence(timeout: 10))
    Thread.sleep(forTimeInterval: 5)
    tap(app.buttons["Pause"].firstMatch)
    app.navigationBars.buttons.element(boundBy: 0).tap()
    let left = app.staticTexts.matching(NSPredicate(format: "label ENDSWITH ' left'")).firstMatch
    XCTAssertTrue(left.waitForExistence(timeout: 5))
    let place = left.label
    capture("Offline place")
    try connection("up")
    tap(app.buttons["Reconnect"])
    XCTAssertTrue(app.buttons["Activity"].waitForExistence(timeout: 12))
    XCTAssertEqual(left.label, place)
    capture("Same place online")
    tap(app.buttons["Account"])
    tap(app.buttons["Downloads"])
    let review = app.buttons["Use device place"].firstMatch
    for _ in 0..<4 where !review.isHittable { app.swipeUp() }
    tap(review)
    XCTAssertTrue(review.waitForNonExistence(timeout: 10))
  }

  // Needs a fixture started with --copies.
  @MainActor func testTwoFilesOfOneBook() throws {
    let relay = (try? connection("up")) != nil
    let app = submitLogin(port: relay ? 29434 : 29432)
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 15))
    let books = app.buttons.matching(identifier: "The Tall Tower")
    func find() throws {
      tap(app.buttons["Library"])
      let search = app.textFields["Search books"]
      if (search.value as? String) != "Tower" {
        tap(search)
        search.typeText("Tower\n")
      }
      guard books.firstMatch.waitForExistence(timeout: 5) else {
        throw XCTSkip("Start the fixture with --copies for this test.")
      }
      XCTAssertEqual(books.count, 1)
    }
    func back() { app.navigationBars.buttons.element(boundBy: 0).tap() }
    func file(_ format: String, _ detail: String = "") -> XCUIElement {
      let rows = app.buttons.matching(NSPredicate(format: "label == %@", format))
      return (detail.isEmpty ? rows : rows.matching(NSPredicate(format: "value CONTAINS %@", detail))).firstMatch
    }
    try find()
    capture("One tile")
    tap(books.firstMatch)
    XCTAssertTrue(app.staticTexts["Editions"].waitForExistence(timeout: 5))
    XCTAssertTrue(app.buttons["Listen"].exists)
    XCTAssertFalse(file("Audiobook").exists, "It is on this page")
    capture("Editions")

    // The second file has a page of its own. Nothing moves over to the first.
    tap(file("Ebook"))
    XCTAssertTrue(app.buttons["Listen"].waitForNonExistence(timeout: 5))
    XCTAssertTrue(app.buttons["Read"].exists)
    XCTAssertTrue(file("Ebook", "With audiobook").waitForExistence(timeout: 5))
    let rating = app.buttons["Your rating"].firstMatch
    tap(rating)
    tap(app.buttons["3 stars"].firstMatch)
    let rated = NSPredicate(format: "value == '3 of 5 stars'")
    wait(for: [expectation(for: rated, evaluatedWith: rating)], timeout: 6)
    let shelves = app.buttons["Collections"].firstMatch
    for _ in 0..<4 where !shelves.isHittable { app.swipeUp() }
    tap(shelves)
    let create = app.buttons["Create and add"].firstMatch
    for _ in 0..<4 where !create.isHittable { app.swipeUp() }
    tap(create)
    app.textFields["Collection name"].typeText("Towers")
    tap(app.buttons["Save"].firstMatch)
    XCTAssertTrue(app.buttons["Remove"].firstMatch.waitForExistence(timeout: 6))
    capture("Second file")
    back()
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 5))
    XCTAssertEqual(rating.value as? String, "Not rated")
    for _ in 0..<4 where !shelves.isHittable { app.swipeUp() }
    tap(shelves)
    // Only the second file is in it, and the book counts as in.
    let remove = app.buttons["Remove"].firstMatch
    for _ in 0..<4 where !remove.isHittable { app.swipeUp() }
    capture("Collection of the other file")
    back()
    XCTAssertTrue(app.buttons["Filter library"].waitForExistence(timeout: 5))
    Thread.sleep(forTimeInterval: 1)
    tap(app.buttons["Collections"].firstMatch)
    tap(app.buttons["Towers"].firstMatch)
    tap(app.buttons["Add books"])
    let picker = app.searchFields.firstMatch
    tap(picker)
    picker.typeText("Tower")
    let choice = app.collectionViews.staticTexts.matching(identifier: "The Tall Tower")
    XCTAssertTrue(choice.firstMatch.waitForExistence(timeout: 5))
    Thread.sleep(forTimeInterval: 1)
    XCTAssertEqual(choice.count, 1)
    XCTAssertTrue(app.collectionViews.buttons["Remove"].exists)
    capture("Collection picker")
    let cancel = app.buttons["close"].firstMatch.exists ? app.buttons["close"].firstMatch : app.buttons["Cancel"].firstMatch
    if cancel.exists { cancel.tap() }
    tap(app.buttons["Done"].firstMatch)
    back()
    try find()
    tap(books.firstMatch)
    for _ in 0..<4 where !shelves.isHittable { app.swipeUp() }
    tap(shelves)
    for _ in 0..<4 where !remove.isHittable { app.swipeUp() }
    tap(remove)
    let choices = app.buttons.matching(identifier: "Remove")
    Thread.sleep(forTimeInterval: 1)
    tap(choices.element(boundBy: choices.count - 1))
    XCTAssertTrue(remove.waitForNonExistence(timeout: 6))
    back()

    // A filter hides the audiobook. Its row still opens it.
    tap(app.buttons["Filter library"])
    let library = app.buttons["filter-library"].firstMatch
    if !library.waitForExistence(timeout: 2) {
      tap(app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Scope'")).firstMatch)
      tap(app.buttons["Shared"].firstMatch)
    }
    tap(library)
    tap(app.buttons["Shelf"].firstMatch)
    tap(app.buttons["Done"])
    XCTAssertTrue(books.firstMatch.waitForExistence(timeout: 5))
    XCTAssertEqual(books.count, 1)
    tap(books.firstMatch)
    XCTAssertTrue(file("Audiobook", "Annex").waitForExistence(timeout: 5))
    XCTAssertFalse(app.buttons["Listen"].exists)
    capture("Filtered page")
    tap(file("Audiobook", "Annex"))
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 5))

    guard relay else { return }
    Thread.sleep(forTimeInterval: 3)
    app.terminate()
    try connection("refuse")
    app.launch()
    XCTAssertTrue(offlineLine(app).waitForExistence(timeout: 10))
    try find()
    tap(books.firstMatch)
    XCTAssertTrue(app.staticTexts["Editions"].waitForExistence(timeout: 5))
    capture("Editions offline")
    try connection("up")
  }

  @MainActor func testForegroundUse() {
    let app = submitLogin()
    tap(app.buttons["Library"])
    tap(app.buttons["Home"])
    XCUIDevice.shared.press(.home)
    XCTAssertTrue(app.wait(for: .runningBackground, timeout: 8) || app.state == .runningBackgroundSuspended)
    app.activate()
    XCTAssertTrue(app.buttons["Account"].waitForExistence(timeout: 10))
    XCTAssertFalse(app.secureTextFields["Password"].exists)
    tap(app.buttons["Account"])
    tap(app.buttons["Sign out"])
    confirmRemoval(app)
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 8))
  }

  @MainActor func testStaySignedIn() {
    let app = signIn()
    for _ in 0..<2 {
      app.terminate()
      app.launch()
      XCTAssertFalse(app.links["Privacy policy"].exists)
      XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 12))
      XCTAssertFalse(app.secureTextFields["Password"].exists)
    }
    tap(app.buttons["Account"])
    tap(app.buttons["Sign out"])
    confirmRemoval(app)
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 8))
    app.terminate()
    app.launch()
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 8))
    XCTAssertTrue(app.links["Privacy policy"].exists)
    XCTAssertFalse(app.buttons["Account"].exists)
  }

  @MainActor func testCatalogRecovery() {
    let app = submitLogin()
    let retry = app.buttons["Retry library"]
    if retry.waitForExistence(timeout: 10) {
      XCTAssertFalse(app.links["Privacy policy"].exists)
      XCTAssertFalse(app.secureTextFields["Password"].exists)
      XCTAssertFalse(app.buttons["Account"].exists)
      XCTAssertTrue(app.buttons["Sign out"].exists)
      capture("Library updating")
      retry.tap()
    }
    tap(app.buttons["Account"])
    tap(app.buttons["Sign out"])
    confirmRemoval(app)
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 5))
  }

  @MainActor func testSignInFieldsAndSeries() {
    let app = freshLaunch()
    let server = app.textFields["Server"]
    XCTAssertTrue(server.waitForExistence(timeout: 10))
    capture("Sign in")
    tap(app.textFields["Username"])
    app.textFields["Username"].typeText("reader")
    tap(app.secureTextFields["Password"])
    app.secureTextFields["Password"].typeText("synthetic-fixture")
    tap(app.buttons["Sign in"])
    let required = app.staticTexts["Enter your Pagehound server address."]
    XCTAssertTrue(required.waitForExistence(timeout: 4))
    capture("Missing server")
    server.typeText("127.0.0.1:29432")
    XCTAssertFalse(required.exists)
    tap(app.buttons["Sign in"])
    XCTAssertTrue(app.buttons["Library"].waitForExistence(timeout: 30))
    tap(app.buttons["Library"])
    category("Series", in: app)
    XCTAssertTrue(app.buttons["Salt Coast"].waitForExistence(timeout: 10))
    Thread.sleep(forTimeInterval: 1)
    capture("Series grid")
    let search = app.textFields["Search series"]
    tap(search)
    search.typeText("Zzzz")
    XCTAssertTrue(app.staticTexts["No matches."].waitForExistence(timeout: 5))
    XCTAssertFalse(app.staticTexts["0 series"].exists)
    XCTAssertFalse(app.buttons["Clear filters"].exists)
    capture("Empty search")
    tap(app.buttons["Clear search"])
    XCTAssertTrue(app.buttons["Salt Coast"].waitForExistence(timeout: 5))
    libraryOption("Show list", in: app)
    capture("Series rows")
    libraryOption("Show covers", in: app)
    app.swipeUp()
    capture("Scrolled series")
    app.swipeDown()
    tap(app.buttons["Account"])
    tap(app.buttons["Sign out"])
    confirmRemoval(app)
    XCTAssertTrue(server.waitForExistence(timeout: 5))
  }

  @MainActor func tap(_ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
    guard element.waitForExistence(timeout: 8) else {
      capture("Missing control")
      XCTFail("Control unavailable \(element)", file: file, line: line)
      return
    }
    element.tap()
  }
  @MainActor func category(_ name: String, in app: XCUIApplication) {
    let menu = app.buttons["Choose category"]
    if menu.exists { menu.tap() }
    tap(app.buttons[name].firstMatch)
  }

  @MainActor func libraryOption(_ title: String, in app: XCUIApplication) {
    tap(app.buttons["View options"])
    tap(app.buttons[title].firstMatch)
  }

  @MainActor func testBookFormats() {
    let app = signIn()
    func check(_ title: String, _ formats: String) {
      let card = app.buttons[title].firstMatch
      XCTAssertTrue(card.waitForExistence(timeout: 6))
      let value = card.value as? String ?? ""
      XCTAssertEqual(value.components(separatedBy: ", ").first, formats, title)
    }
    tap(app.buttons["Library"])
    check("Birch Road", "Ebook")
    check("Bracken", "Ebook and audiobook")
    capture("Book formats")
    libraryOption("Show list", in: app)
    check("Bracken", "Ebook and audiobook")
    capture("List formats")
    let search = app.textFields["Search books"]
    tap(search)
    search.typeText("Signals")
    check("Signals", "Audiobook")
    capture("Audiobook search")
    tap(app.buttons["Clear search"])
    tap(app.buttons["Birch Road"].firstMatch)
    check("Bracken", "Ebook and audiobook")
    app.swipeUp()
    capture("Related formats")
  }

  @MainActor func testCoverScroll() {
    let app = signIn()
    func library() {
      tap(app.buttons["Library"])
      XCTAssertTrue(app.buttons["View options"].waitForExistence(timeout: 8))
    }
    library()
    Thread.sleep(forTimeInterval: 2)
    capture("First rows")
    let start = app.coordinate(withNormalizedOffset: CGVector(dx: 0.52, dy: 0.76))
    let end = app.coordinate(withNormalizedOffset: CGVector(dx: 0.52, dy: 0.39))
    start.press(forDuration: 0.12, thenDragTo: end, withVelocity: .slow, thenHoldForDuration: 0.15)
    capture("Next rows")
    app.swipeUp(velocity: .fast)
    app.swipeDown(velocity: .fast)
    app.swipeDown(velocity: .fast)
    capture("Return to first rows")
    libraryOption("Refresh library", in: app)
    XCTAssertTrue(app.buttons["Library"].waitForExistence(timeout: 10))
    capture("Refreshed covers")
    app.terminate()
    app.launch()
    library()
    capture("Relaunched covers")
    libraryOption("Show list", in: app)
    app.swipeUp()
    capture("Scrolled list")
    app.swipeDown()
    category("Authors", in: app)
    capture("Author art")
    category("Series", in: app)
    capture("Stacked art")
    tap(app.buttons["Account"])
    tap(app.buttons["Sign out"])
    confirmRemoval(app)
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 8))
  }

  @MainActor func testBrowse() throws {
    let app = signIn()
    func hit(_ name: String) { tap(app.buttons[name].firstMatch) }
    func back() { tap(app.navigationBars.buttons.firstMatch) }
    func shot(_ name: String) {
      Thread.sleep(forTimeInterval: 0.85)
      capture(name)
    }
    shot("Home")
    hit("Library")
    shot("Books")
    libraryOption("Show list", in: app)
    shot("List")
    libraryOption("Show covers", in: app)
    category("Authors", in: app)
    shot("Authors")
    hit("June Lane")
    shot("Profile")
    back()
    category("Series", in: app)
    shot("Series")
    if !app.buttons["Salt Coast"].isHittable { app.swipeUp() }
    hit("Salt Coast")
    shot("Series order")
    back()
    category("Genres", in: app)
    shot("Genres")
    hit("Collections")
    shot("Collections")
    hit("Summer reading")
    shot("Collection")
    hit("Add books")
    shot("Membership")
    hit("Done")
    back()
    hit("Activity")
    shot("Activity")
    tap(
      app.buttons.matching(NSPredicate(format: "label CONTAINS 'Read Along analysis'")).firstMatch)
    XCTAssertTrue(app.buttons["Read Along"].firstMatch.waitForExistence(timeout: 8))
    back()
    XCTAssertTrue(app.staticTexts["Activity"].waitForExistence(timeout: 5))
    back()
    XCTAssertTrue(app.buttons["Collections"].isSelected)
    hit("Account")
    shot("Settings")
    back()
    hit("Home")
    hit("Bracken")
    shot("Details")
    XCTAssertFalse(app.staticTexts["On this device"].exists)
    hit("Sea Glass")
    XCTAssertTrue(app.staticTexts["Sea Glass"].firstMatch.waitForExistence(timeout: 6))
    XCTAssertFalse(app.buttons["Read Along"].exists)
    back()
    let manage = app.buttons["Manage editions"].firstMatch
    tap(manage)
    shot("Edition")
    tap(app.buttons["Edit metadata"].firstMatch)
    shot("Metadata")
    hit("Cancel")
    back()
    hit("Read")
    XCTAssertTrue(app.staticTexts["High tide"].firstMatch.waitForExistence(timeout: 8))
    revealReader(app)
    tap(app.buttons["Reading options"])
    XCTAssertFalse(app.buttons["Find"].exists)
    shot("Type")
    hit("Done")
    revealReader(app)
    hit("Contents")
    shot("Contents")
    hit("Find")
    shot("Find")
    hit("Done")
  }
  @MainActor func chooseFixture(_ app: XCUIApplication, _ name: String) {
    // Files may reopen the fixture folder. The heading also has an actions
    // button called "Probe", so match folder and file cells specifically.
    func cell(_ title: String) -> XCUIElement {
      app.cells.matching(NSPredicate(format: "label BEGINSWITH[c] %@", title)).firstMatch
    }
    let file = cell(name)
    if !file.waitForExistence(timeout: 6) {
      let folder = cell("Probe")
      if !folder.exists {
        if app.buttons["Browse"].firstMatch.exists { app.buttons["Browse"].firstMatch.tap() }
        let local = app.descendants(matching: .any).matching(
          NSPredicate(format: "label BEGINSWITH 'On My i'")
        ).firstMatch
        if !folder.exists && local.waitForExistence(timeout: 2) { local.tap() }
      }
      if folder.waitForExistence(timeout: 2) { folder.tap() }
    }
    guard file.waitForExistence(timeout: 8) else {
      capture("Fixture picker")
      XCTFail("Missing fixture cell " + name)
      return
    }
    file.tap()
    Thread.sleep(forTimeInterval: 1)
    if app.buttons["Open"].firstMatch.exists { app.buttons["Open"].firstMatch.tap() }
    Thread.sleep(forTimeInterval: 1)
  }

  @MainActor func testNativeSettings() {
    let app = signIn()
    tap(app.buttons["Account"])
    XCTAssertFalse(app.buttons["Install a theme"].exists)
    XCTAssertFalse(app.buttons["Upload to Pagehound"].exists)
    XCTAssertFalse(app.buttons["Server settings and readers"].exists)
    let manage = app.buttons["Account preferences and sessions"].firstMatch
    if !manage.isHittable { app.swipeUp() }
    tap(manage)
    let preferences = app.buttons["Save preferences"].firstMatch
    tap(preferences)
    XCTAssertFalse(app.webViews.firstMatch.exists)
    XCTAssertTrue(
      app.switches["Mark the narrated paragraph"].firstMatch.waitForExistence(timeout: 8))
    capture("Native account")
    let save = app.buttons.matching(identifier: "Save preferences")
    XCTAssertGreaterThan(save.count, 1)
    save.element(boundBy: 1).tap()
    XCTAssertTrue(app.staticTexts["Preferences saved."].firstMatch.waitForExistence(timeout: 10))
    tap(app.buttons["Done"].firstMatch)
    XCTAssertTrue(
      app.buttons["Account preferences and sessions"].firstMatch.waitForExistence(timeout: 8))
  }

  @MainActor func testServerTools() throws {
    let app = signIn()
    tap(app.buttons["Bracken"].firstMatch)
    tap(app.buttons["Manage editions"])
    tap(app.buttons["Change cover"].firstMatch)
    XCTAssertFalse(app.webViews.firstMatch.exists)
    let choose = app.buttons["Choose image"].firstMatch
    guard choose.waitForExistence(timeout: 8) else {
      capture("Artwork error")
      XCTFail("Missing native artwork choice")
      return
    }
    Thread.sleep(forTimeInterval: 2)
    capture("Artwork")
    tap(choose)
    tap(app.buttons["Choose files"].firstMatch)
    chooseFixture(app, "Sunlight")
    tap(app.buttons["Upload for review"].firstMatch)
    XCTAssertTrue(app.buttons["Use image"].waitForExistence(timeout: 10))
    capture("Artwork preview")
    tap(app.buttons["Cancel"].firstMatch)
    XCTAssertTrue(app.buttons["Manage editions"].firstMatch.waitForExistence(timeout: 8))
    XCTAssertFalse(app.buttons["Discard and refresh"].exists)
  }

  // Seed the dedicated simulator with Paperboat.epub in a test file provider.
  @MainActor func testTools() throws {
    let app = signIn()
    tap(app.buttons["Upload book"])
    capture("Upload screen")
    tap(app.buttons["Choose files"])
    chooseFixture(app, "Paperboat")
    capture("Selected file")
    tap(app.buttons["Upload for review"])
    guard app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Add to '")).firstMatch.waitForExistence(timeout: 12) else {
      capture("Upload failure")
      XCTFail("Server preview unavailable")
      return
    }
    capture("Validation")
    XCTAssertTrue(app.textFields["Title"].firstMatch.exists)
    tap(app.buttons["Cancel upload"].firstMatch)
    Thread.sleep(forTimeInterval: 1)
    capture("Returned")
    XCTAssertFalse(app.buttons["Discard and refresh"].exists)
  }

  @MainActor func testAppearance() throws {
    // Seed the isolated web account with Light / Autumn / Same as main first.
    let app = signIn()
    let synced = XCTNSPredicateExpectation(
      predicate: NSPredicate(format: "value == %@", "Autumn"), object: app.buttons["Account"])
    wait(for: [synced], timeout: 8)
    capture("Website style")
    app.buttons["Account"].tap()
    checkAccountActions(app)
    capture("Light account")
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
    app.navigationBars.buttons.firstMatch.tap()
    capture("Saved library")
    app.buttons["Account"].tap()
    checkAccountActions(app)
    capture("Dark account")
    app.buttons["Sign out"].tap()
    confirmRemoval(app)
    XCTAssertTrue(app.textFields["Server"].waitForExistence(timeout: 5))
  }

  @MainActor func testNavigationAndBookOptions() {
    let app = signIn()
    for name in ["Home", "Library", "Collections", "Activity", "Read", "Listen", "Read Along"] {
      let button = app.buttons[name].firstMatch
      XCTAssertTrue(button.waitForExistence(timeout: 6), name)
      XCTAssertEqual(app.buttons.matching(identifier: name).count, 1, name)
      XCTAssertGreaterThanOrEqual(button.frame.height, 43, name)
    }
    capture("Home actions")
    tap(app.buttons["Library"])
    XCTAssertTrue(app.buttons["Library"].wait(for: \.isSelected, toEqual: true, timeout: 5))
    for name in ["Books", "Authors", "Series", "Genres"] {
      let menu = app.buttons["Choose category"]
      let compact = menu.exists
      if compact { menu.tap() }
      let tab = app.buttons[name]
      XCTAssertTrue(tab.waitForExistence(timeout: 5))
      XCTAssertEqual(app.buttons.matching(identifier: name).count, 1, name)
      if !compact { XCTAssertGreaterThanOrEqual(tab.frame.height, 47, name) }
      if compact && name == "Series" { capture("Choose category") }
      tab.tap()
      if !compact {
        XCTAssertTrue(tab.wait(for: \.isSelected, toEqual: true, timeout: 5))
      }
      XCTAssertTrue(app.textFields["Search " + name.lowercased()].waitForExistence(timeout: 5))
      if compact { XCTAssertEqual(menu.value as? String, name) }
      if name == "Series" { capture("Library categories") }
    }
    tap(app.buttons["Activity"])
    XCTAssertTrue(app.staticTexts["Activity"].waitForExistence(timeout: 5))
    tap(app.navigationBars.buttons.firstMatch)
    XCTAssertTrue(app.textFields["Search genres"].waitForExistence(timeout: 5))
    tap(app.buttons["View options"])
    XCTAssertTrue(app.buttons["Refresh library"].waitForExistence(timeout: 5))
    capture("View options")
    tap(app.buttons["Show list"])
    tap(app.buttons["View options"])
    XCTAssertTrue(app.buttons["Show covers"].waitForExistence(timeout: 5))
    capture("List options")
    tap(app.buttons["Administration"])
    for name in ["Upload book", "Convert to EPUB", "Server settings and readers", "Install a theme"] {
      XCTAssertTrue(app.buttons[name].waitForExistence(timeout: 5))
      XCTAssertEqual(app.buttons.matching(identifier: name).count, 1)
    }
    capture("Administration")
    tap(app.navigationBars.buttons.firstMatch)
    tap(app.buttons["Home"])
    tap(app.buttons["Account"])
    XCTAssertTrue(app.buttons["Downloads"].waitForExistence(timeout: 5))
    let downloads = app.buttons["Downloads"]
    XCTAssertTrue(downloads.waitForExistence(timeout: 5))
    capture("Account downloads")
    tap(downloads)
    XCTAssertTrue(app.switches["Read Along timing"].firstMatch.waitForExistence(timeout: 8))
    tap(app.navigationBars.buttons.firstMatch)
    tap(app.navigationBars.buttons.firstMatch)
    tap(app.buttons["Bracken"].firstMatch)
    XCTAssertTrue(app.buttons["Read Along"].waitForExistence(timeout: 5))
    capture("Book actions")
    tap(app.buttons["Book options"])
    XCTAssertTrue(app.buttons["Read Along settings"].waitForExistence(timeout: 5))
    XCTAssertTrue(app.buttons["Downloads"].exists)
    capture("Book options")
  }

  @MainActor func testLibraryRefinements() {
    let app = signIn()
    tap(app.buttons["Library"])
    XCTAssertTrue(app.buttons["Upload book"].waitForExistence(timeout: 5))
    let search = app.textFields["Search books"]
    tap(search)
    search.typeText("Bracken")
    tap(app.buttons["Filter library"])
    XCTAssertTrue(app.buttons["filter-format"].firstMatch.waitForExistence(timeout: 5))
    capture("Filters")
    tap(app.buttons["filter-format"].firstMatch)
    tap(app.buttons["Both formats"].firstMatch)
    tap(app.buttons["filter-sort"].firstMatch)
    tap(app.buttons["Last opened"].firstMatch)
    func selected(_ id: String, _ value: String) -> Bool {
      // Depending on the OS, a picker exposes its choice as part of the
      // spoken label or in its separate accessibility value.
      app.buttons.matching(identifier: id)
        .matching(NSPredicate(format: "value == %@ OR label ENDSWITH %@", value, ", " + value))
        .firstMatch.waitForExistence(timeout: 4)
    }
    XCTAssertTrue(selected("filter-format", "Both formats"))
    XCTAssertTrue(selected("filter-sort", "Last opened"))
    tap(app.buttons["Clear filters"])
    let cleared = selected("filter-format", "All formats")
    capture("Cleared filters")
    XCTAssertTrue(cleared)
    XCTAssertTrue(selected("filter-sort", "Last opened"))
    tap(app.buttons["Done"])
    XCTAssertEqual(search.value as? String, "Bracken")
    tap(app.buttons["Clear search"])
    tap(app.buttons["Home"])
    XCTAssertTrue(app.staticTexts["Recently added"].waitForExistence(timeout: 5))
  }

  @MainActor func testResetConfirmation() {
    let app = signIn()
    tap(app.buttons["Bracken"].firstMatch)
    tap(app.buttons["Manage editions"].firstMatch)
    tap(app.buttons["Reset both editions"].firstMatch)
    let question = app.staticTexts.matching(
      NSPredicate(format: "label CONTAINS 'ebook and audiobook' AND label CONTAINS 'bookmarks'")
    ).firstMatch
    XCTAssertTrue(question.waitForExistence(timeout: 5))
    capture("Confirm reset")
    tap(app.buttons["Cancel"].firstMatch)
    XCTAssertFalse(question.exists)
  }

  @MainActor func testContinueRefinements() {
    let app = signIn()
    XCTAssertTrue(app.staticTexts["Continue"].waitForExistence(timeout: 5))
    tap(app.buttons["See all"].firstMatch)
    tap(app.buttons["Filter library"])
    tap(app.buttons["filter-format"].firstMatch)
    tap(app.buttons["Both formats"].firstMatch)
    tap(app.buttons["Clear filters"])
    XCTAssertFalse(app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Progress,'")).firstMatch.exists)
    tap(app.buttons["Done"])
    XCTAssertTrue(app.staticTexts["Continue"].waitForExistence(timeout: 5))
    XCTAssertTrue(app.buttons["Bracken"].firstMatch.waitForExistence(timeout: 8))
    // The expanded fixture seeds a place in Birch Road, but none in Hearth.
    XCTAssertTrue(app.buttons["Birch Road"].firstMatch.exists)
    XCTAssertFalse(app.buttons["Hearth"].exists)
    capture("Continue shelf")
  }

  @MainActor func selectFollow(_ option: String, in app: XCUIApplication) {
    tap(app.buttons["Book options"])
    tap(app.buttons["Read Along settings"])
    tap(app.buttons["book-follow"].firstMatch)
    tap(app.buttons[option].firstMatch)
    tap(app.buttons["Done"])
  }

  @MainActor func testCollectionOptions() {
    let app = signIn()
    tap(app.buttons["Collections"])
    tap(app.buttons["Book club"].firstMatch)
    let add = app.buttons["Add books"]
    XCTAssertTrue(add.waitForExistence(timeout: 5))
    XCTAssertGreaterThanOrEqual(add.frame.height, 44)
    XCTAssertFalse(app.buttons["Rename"].exists)
    XCTAssertFalse(app.buttons["Delete"].exists)
    capture("Collection actions")
    tap(app.buttons["Collection options"])
    XCTAssertTrue(app.buttons["Delete"].waitForExistence(timeout: 5))
    capture("Collection options")
    tap(app.buttons["Rename"])
    tap(app.buttons["Cancel"])
    tap(app.buttons["Collection options"])
    tap(app.buttons["Delete"])
    XCTAssertTrue(app.buttons["Delete collection"].waitForExistence(timeout: 5))
    capture("Delete collection")
    tap(app.buttons["Cancel"])
    XCTAssertTrue(add.waitForExistence(timeout: 5))
    tap(app.navigationBars.buttons.firstMatch)
    tap(app.buttons["Staff picks"].firstMatch)
    XCTAssertTrue(app.staticTexts["Shared collection"].waitForExistence(timeout: 5))
    XCTAssertFalse(add.exists)
    XCTAssertFalse(app.buttons["Collection options"].exists)
    XCTAssertTrue(app.buttons["View options"].exists)
  }

  @MainActor func testLibraryShortcut() {
    let app = signIn()
    tap(app.buttons["Bracken"].firstMatch)
    selectFollow("Keep together", in: app)
    tap(app.buttons["Listen"].firstMatch)
    let pause = app.buttons["Pause"].firstMatch
    XCTAssertTrue(pause.waitForExistence(timeout: 8))
    tap(app.buttons["Back 15 seconds"].firstMatch)
    tap(app.buttons["Back 15 seconds"].firstMatch)
    tap(app.buttons["Read Along"].firstMatch)
    let paragraph = app.staticTexts.matching(
      NSPredicate(format: "label BEGINSWITH 'At marker' OR label BEGINSWITH 'The sand'")
    ).firstMatch
    XCTAssertTrue(paragraph.waitForExistence(timeout: 8))
    Thread.sleep(forTimeInterval: 0.5)
    capture("Reading before return")
    revealReader(app)
    XCTAssertTrue(pause.waitForExistence(timeout: 5))
    capture("Narration controls")
    tap(app.buttons["Library"].firstMatch)
    let tab = app.buttons["Library"].firstMatch
    XCTAssertTrue(tab.wait(for: \.isSelected, toEqual: true, timeout: 5))
    let mini = app.buttons.matching(NSPredicate(format: "label CONTAINS ' of 1:10'")).firstMatch
    XCTAssertTrue(mini.waitForExistence(timeout: 6))
    XCTAssertTrue(pause.exists)
    let running = mini.label
    let advancing = XCTNSPredicateExpectation(
      predicate: NSPredicate(format: "label != %@", running), object: mini)
    wait(for: [advancing], timeout: 5)
    XCTAssertTrue(mini.exists)
    capture("Playing in Library")
    tap(mini)
    tap(pause)
    capture("Player paused")
    tap(app.buttons["Library"].firstMatch)
    XCTAssertTrue(tab.wait(for: \.isSelected, toEqual: true, timeout: 5))
    XCTAssertTrue(app.buttons["Play"].firstMatch.waitForExistence(timeout: 5))
    let paused = mini.label
    Thread.sleep(forTimeInterval: 1.5)
    XCTAssertEqual(mini.label, paused)
    tap(mini)
    tap(app.buttons["Play"].firstMatch)
    tap(app.buttons["Library"].firstMatch)
    XCTAssertTrue(tab.wait(for: \.isSelected, toEqual: true, timeout: 5))
    XCTAssertTrue(pause.waitForExistence(timeout: 5))
    tap(pause)
    let home = app.buttons["Home"].firstMatch
    XCTAssertLessThanOrEqual(mini.frame.maxY, home.frame.minY)
    tap(home)
    XCTAssertTrue(home.wait(for: \.isSelected, toEqual: true, timeout: 5))
  }

  // The seek control keeps its spoken name, time and steps over the waveform.
  @MainActor func testWaveformSeeking() {
    let app = signIn()
    tap(app.buttons["Bracken"].firstMatch)
    selectFollow("Keep separate", in: app)
    tap(app.buttons["Listen"].firstMatch)
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 10))
    tap(app.buttons["Pause"].firstMatch)
    let position = app.descendants(matching: .any)["Playback position"].firstMatch
    XCTAssertTrue(position.waitForExistence(timeout: 5))
    position.coordinate(withNormalizedOffset: CGVector(dx: 0.75, dy: 0.6)).tap()
    XCTAssertTrue(app.staticTexts["Low tide"].firstMatch.waitForExistence(timeout: 3))
    let time = NSPredicate(format: "value BEGINSWITH '0:5'")
    expectation(for: time, evaluatedWith: position)
    waitForExpectations(timeout: 5)
    capture("Player waveform")
    position.coordinate(withNormalizedOffset: CGVector(dx: 0.1, dy: 0.6)).tap()
    expectation(for: NSPredicate(format: "value BEGINSWITH '0:0'"), evaluatedWith: position)
    waitForExpectations(timeout: 5)
    for _ in 0..<2 { tap(app.navigationBars.buttons.firstMatch) }
    XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label ENDSWITH ' left'")).firstMatch.waitForExistence(timeout: 5))
    capture("Home waveform")
  }

  // A book with several jobs has one title. Older servers have no summary.
  @MainActor func testActivityGroupsWork() {
    let app = signIn()
    tap(app.buttons["Activity"])
    XCTAssertTrue(app.staticTexts["Read Along analysis"].firstMatch.waitForExistence(timeout: 8)
      || app.buttons.matching(NSPredicate(format: "label CONTAINS 'Read Along analysis'")).firstMatch.exists)
    capture("Activity by book")
    let summary = app.descendants(matching: .any)
      .matching(NSPredicate(format: "label BEGINSWITH 'Audiobook waveforms'")).firstMatch
    if summary.exists {
      XCTAssertEqual(app.buttons.matching(NSPredicate(format: "label == 'Bracken'")).count, 1)
    }
    tap(app.buttons["Bracken"].firstMatch)
    XCTAssertTrue(app.buttons["Listen"].waitForExistence(timeout: 5))
  }

  @MainActor func testPlayerReadingModes() {
    let app = signIn()
    tap(app.buttons["Bracken"].firstMatch)
    selectFollow("Keep together", in: app)
    tap(app.buttons["Listen"].firstMatch)
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 10))
    let modes = ["Read", "Listen", "Read Along"].map { app.buttons[$0].firstMatch }
    for mode in modes { XCTAssertTrue(mode.waitForExistence(timeout: 5)) }
    XCTAssertTrue(modes[1].isSelected)
    capture("Player")
    tap(app.buttons["Bookmarks"])
    XCTAssertTrue(app.buttons["Add bookmark here"].waitForExistence(timeout: 5))
    capture("Audio bookmarks")
    tap(app.buttons["Done"])
    tap(modes[0])
    let chapter = app.staticTexts.matching(NSPredicate(format: "label IN %@", ["High tide", "Low tide"])).firstMatch
    XCTAssertTrue(chapter.waitForExistence(timeout: 8))
    revealReader(app)
    XCTAssertTrue(modes[0].isSelected)
    XCTAssertFalse(app.buttons["Pause"].exists)
    capture("Reading")
    tap(app.buttons["Bookmarks"].firstMatch)
    XCTAssertTrue(app.buttons["Add bookmark here"].waitForExistence(timeout: 5))
    capture("Reading bookmarks")
    tap(app.buttons["Done"])
    revealReader(app)
    tap(app.buttons["Contents"].firstMatch)
    tap(app.buttons["Find"].firstMatch)
    XCTAssertTrue(app.textFields["Find in section"].waitForExistence(timeout: 5))
    tap(app.buttons["Done"])
    revealReader(app)
    tap(modes[2])
    revealReader(app)
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 5))
    XCTAssertTrue(modes[2].isSelected)
    capture("Read Along")
    tap(modes[1])
    let options = app.buttons["Player options"].firstMatch
    if options.waitForExistence(timeout: 2) { options.tap() }
    tap(app.buttons["Stop listening"].firstMatch)
  }

  @MainActor func testLibrary() throws {
    let app = signIn()
    let server = app.textFields["Server"]
    capture("Shelf")
    app.buttons["Bracken"].firstMatch.tap()
    selectFollow("Keep together", in: app)
    app.navigationBars.buttons.firstMatch.tap()
    app.buttons["Listen"].tap()
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 15))
    capture("Player")
    app.buttons["Back 15 seconds"].tap()
    tap(app.buttons["Bookmarks"].firstMatch)
    tap(app.buttons["Add bookmark here"].firstMatch)
    tap(app.buttons["Read Along"])
    let choice = app.buttons["Start at listening position"].firstMatch
    if choice.waitForExistence(timeout: 1) {
      capture("Starting position")
      choice.tap()
    }
    XCTAssertTrue(app.staticTexts["High tide"].waitForExistence(timeout: 8))
    capture("Read Along")
    revealReader(app)
    if app.buttons["Show marker"].exists { app.buttons["Show marker"].tap() }
    app.buttons["Hide marker"].tap()
    app.buttons["Pause"].tap()
    tap(app.buttons["Contents"])
    tap(app.buttons["Move audio to this passage"])
    revealReader(app)
    app.buttons["Next section"].tap()
    XCTAssertTrue(app.staticTexts["Low tide"].firstMatch.waitForExistence(timeout: 8))
    tap(app.buttons["Bookmarks"].firstMatch)
    tap(app.buttons["Add bookmark here"].firstMatch)
    app.buttons["Play"].tap()
    XCTAssertTrue(app.buttons["Pause"].waitForExistence(timeout: 8))
    app.swipeUp()
    Thread.sleep(forTimeInterval: 0.9)
    revealReader(app)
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
    Thread.sleep(forTimeInterval: 17)
    revealReader(app)
    XCTAssertTrue(advanced.waitForExistence(timeout: 4))
    app.buttons["Pause"].tap()
    capture("After autosave and pause")
    tap(app.buttons["Back"].firstMatch)
    app.buttons["Account"].tap()
    app.buttons["Sign out"].tap()
    confirmRemoval(app)
    XCTAssertTrue(server.waitForExistence(timeout: 5))
  }

  @MainActor func capture(_ name: String) {
    let file = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
    file.name = name
    file.lifetime = .keepAlways
    add(file)
  }
}
