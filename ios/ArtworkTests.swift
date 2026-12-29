import XCTest
import UIKit

/// Run in the UI test host against the same loader as the application.
/// No server, device state or credentials are involved.
private final class Probe: @unchecked Sendable {
  private let lock = NSLock()
  private var calls: [Artwork] = []
  let release = DispatchSemaphore(value: 0)
  let image: UIImage
  init() {
    let format = UIGraphicsImageRendererFormat()
    format.scale = 1
    image = UIGraphicsImageRenderer(size: CGSize(width: 32, height: 32), format: format).image {
      UIColor.green.setFill()
      $0.fill(CGRect(x: 0, y: 0, width: 32, height: 32))
    }
  }
  var started: [Artwork] { lock.withLock { calls } }
  func load(_ art: Artwork) -> UIImage? {
    lock.withLock { calls.append(art) }
    guard release.wait(timeout: .now() + 5) == .success else { return nil }
    return image
  }
}

final class ArtworkTests: XCTestCase {
  private let art = (0..<10).map { Artwork.portrait("portrait-\($0)") }

  @MainActor private func until(_ condition: () -> Bool) async throws {
    let deadline = ContinuousClock.now + .seconds(3)
    while !condition() && ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
    XCTAssertTrue(condition())
  }

  @MainActor func testSpeculationLeavesCapacityAndJoinsVisibleWork() async throws {
    let loader = ArtworkLoader(), probe = Probe(), owner = UUID()
    loader.attach { art, _ in .resolved(probe.load(art)) }
    loader.prefetch(Array(art[0..<5]), owner: owner)
    try await until { probe.started.count == 2 }
    let first = loader.key(art[0])
    let a = Task { await loader.image(first) }
    let b = Task { await loader.image(first) }
    let promoted = loader.key(art[4])
    let c = Task { await loader.image(promoted) }
    let other = loader.key(art[5])
    let d = Task { await loader.image(other) }
    try await until { probe.started.count == 4 }
    XCTAssertEqual(Set(probe.started), Set([art[0],art[1],art[4],art[5]]))
    loader.prefetch([], owner: owner)
    for _ in 0..<4 { probe.release.signal() }
    for task in [a,b,c,d] {
      let image = await task.value
      XCTAssertTrue(image === probe.image)
    }
    XCTAssertTrue(loader.cached(first) === probe.image)
    let hit = await loader.image(first)
    XCTAssertTrue(hit === probe.image)
    XCTAssertEqual(probe.started.count, 4)
    loader.purge()
    XCTAssertEqual(loader.bytes, 0)
    XCTAssertNil(loader.cached(first))
  }

  @MainActor func testSwitchAndRefreshFenceLateImages() async throws {
    let loader = ArtworkLoader(), old = Probe(), current = Probe()
    loader.attach { art, _ in .resolved(old.load(art)) }
    let first = loader.key(art[0])
    let abandoned = Task { await loader.image(first) }
    try await until { old.started.count == 1 }
    loader.attach { art, _ in .resolved(current.load(art)) }
    let value = await abandoned.value
    XCTAssertNil(value)
    let second = loader.key(art[0])
    XCTAssertNotEqual(second.session, first.session)
    old.release.signal()
    current.release.signal()
    let image = await loader.image(second)
    XCTAssertTrue(image === current.image)
    XCTAssertNil(loader.cached(first))
    loader.invalidate()
    XCTAssertNotEqual(second, loader.key(art[0]))
    XCTAssertNil(loader.cached(second))
    XCTAssertEqual(loader.bytes, 0)
  }

  @MainActor func testPrefetchReplaysPreviewBeforeDelayedRefreshCompletes() async throws {
    let loader = ArtworkLoader(), network = Probe(), saved = Probe().image
    loader.attach { art, preview in
      preview(saved)
      return .resolved(network.load(art))
    }
    let key = loader.key(art[0])
    loader.prefetch([art[0]], owner: UUID())
    try await until { loader.cached(key) === saved }
    var replayed: UIImage?
    let join = Task { await loader.image(key) { replayed = $0 } }
    try await until { replayed === saved }
    XCTAssertEqual(loader.bytes, 0)
    network.release.signal()
    let final = await join.value
    XCTAssertTrue(final === network.image)
    XCTAssertTrue(loader.cached(key) === network.image)
    XCTAssertEqual(network.started.count, 1)
  }

  @MainActor func testTransientFallbackIsNeverPromoted() async {
    let loader = ArtworkLoader(), preview = Probe().image, pinned = Probe().image
    let first = art[0]
    loader.attach { asset, _ in asset == first ? .temporary(pinned) : .resolved(nil) }
    let key = loader.key(first)
    let shown = await loader.image(key, retaining: preview)
    XCTAssertTrue(shown === preview)
    let fallback = await loader.image(key)
    XCTAssertTrue(fallback === pinned)
    XCTAssertNil(loader.cached(key))
    let missing = await loader.image(loader.key(art[1]), retaining: preview)
    XCTAssertNil(missing)
  }

  @MainActor func testCostEvictionAndVisibleRetry() async {
    let probe = Probe()
    let one = probe.image.cgImage!.height * probe.image.cgImage!.bytesPerRow
    let loader = ArtworkLoader(budget: one * 2)
    loader.attach { art,_ in
      let image = probe.load(art)
      return .resolved(probe.started.count == 1 ? nil : image)
    }
    for _ in 0..<4 { probe.release.signal() }
    let first = await loader.image(loader.key(art[0]))
    XCTAssertNil(first)
    loader.prefetch([art[0]], owner: UUID())
    for i in [0,1,0,2] {
      let image = await loader.image(loader.key(art[i]))
      XCTAssertNotNil(image)
    }
    XCTAssertEqual(probe.started.count, 4)
    XCTAssertNotNil(loader.cached(loader.key(art[0])))
    XCTAssertNil(loader.cached(loader.key(art[1])))
    XCTAssertEqual(loader.bytes, one * 2)
  }
}
