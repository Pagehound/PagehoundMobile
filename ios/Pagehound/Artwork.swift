import ImageIO
import UIKit

enum Artwork: Hashable, Sendable {
  case cover(id: String, generation: String, pair: String, mateGeneration: String)
  case scopedCover(id: String, generation: String, branch: String, scope: String)
  case portrait(String)

  func thumbnail(_ data: Data) -> UIImage? {
    let pixels: Int
    switch self {
    case .cover, .scopedCover: pixels = 1024
    case .portrait: pixels = 480
    }
    let options: [CFString: Any] = [
      kCGImageSourceCreateThumbnailFromImageAlways: true,
      kCGImageSourceCreateThumbnailWithTransform: true,
      kCGImageSourceShouldCacheImmediately: true,
      kCGImageSourceThumbnailMaxPixelSize: pixels,
    ]
    guard let source = CGImageSourceCreateWithData(data as CFData, nil),
      let small = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary)
    else { return nil }
    return UIImage(cgImage: small)
  }
}

// Only the waiting views update when an image arrives. The blocking Go
// bridge and ImageIO run on a separate queue, never on the UI thread.
@MainActor final class ArtworkLoader {
  struct Key: Hashable, Sendable {
    let session: UUID
    let revision: Int
    let art: Artwork
  }
  enum Outcome: Sendable {
    case resolved(UIImage?)
    case temporary(UIImage?)
  }
  typealias Preview = @Sendable (UIImage) -> Void
  typealias Fetch = @Sendable (Artwork, @escaping Preview) -> Outcome
  private var session = UUID()
  private var revision = 0
  private var fetch: Fetch?
  private var checkSession: (() -> Void)?
  private let workers = OperationQueue()
  private var cache: [Artwork: UIImage] = [:]
  private var recency: [Artwork] = []
  private(set) var bytes = 0
  private let budget: Int
  private var failed: Set<Artwork> = []
  private struct Request {
    let result: CheckedContinuation<UIImage?, Never>
    let retained: UIImage?
    let preview: (UIImage) -> Void
  }
  private var waiting: [Key: [UUID: Request]] = [:]
  private var visible: [Key] = []
  private var windows: [(owner: UUID, keys: [Key])] = []
  private var running: [Key: Bool] = [:]
  // At most one per running job. A prefetched stale image can arrive
  // before a view joins the request, while the server is still responding.
  private var previews: [Key: UIImage] = [:]

  init(budget: Int = 64 * 1024 * 1024) {
    self.budget = budget
    workers.name = "Pagehound artwork"
    workers.maxConcurrentOperationCount = 4
  }

  func attach(fetch: Fetch?, checkSession: (() -> Void)? = nil) {
    self.fetch = fetch
    self.checkSession = checkSession
    session = UUID()
    invalidate()
  }

  func invalidate() {
    revision += 1
    purge()
    failed.removeAll()
    visible.removeAll()
    for requests in waiting.values {
      for continuation in requests.values { continuation.result.resume(returning: nil) }
    }
    waiting.removeAll()
    // In-flight requests cannot be cancelled. Count them against the
    // concurrency limit until they finish, but never publish stale pixels.
  }

  func purge() {
    cache.removeAll()
    previews.removeAll()
    recency.removeAll()
    windows.removeAll()
    bytes = 0
  }

  func key(_ art: Artwork) -> Key { Key(session: session, revision: revision, art: art) }

  func cached(_ k: Key) -> UIImage? {
    k == key(k.art) ? cache[k.art] ?? previews[k] : nil
  }

  private func cost(_ image: UIImage) -> Int {
    guard let cg = image.cgImage else { return budget + 1 }
    return cg.bytesPerRow * cg.height
  }

  private func touch(_ art: Artwork) {
    recency.removeAll { $0 == art }
    recency.append(art)
  }

  private func store(_ image: UIImage, for art: Artwork) {
    let size = cost(image)
    guard size <= budget else { return }
    while bytes + size > budget || recency.count >= 72 {
      if let removed = cache.removeValue(forKey: recency.removeFirst()) { bytes -= cost(removed) }
    }
    cache[art] = image
    bytes += size
    touch(art)
  }

  func image(_ k: Key, retaining image: UIImage? = nil, preview: @escaping (UIImage) -> Void = { _ in }) async -> UIImage? {
    guard !Task.isCancelled, k == key(k.art), fetch != nil else { return nil }
    if let hit = cache[k.art] {
      touch(k.art)
      return hit
    }
    let id = UUID()
    return await withTaskCancellationHandler {
      await withCheckedContinuation { continuation in
        if waiting[k] == nil && running[k] == nil { visible.append(k) }
        waiting[k, default: [:]][id] = Request(result: continuation, retained: image, preview: preview)
        if let saved = previews[k] { preview(saved) }
        pump()
      }
    } onCancel: {
      Task { @MainActor in
        self.waiting[k]?.removeValue(forKey: id)?.result.resume(returning: nil)
        if self.waiting[k]?.isEmpty == true {
          self.waiting[k] = nil
          self.visible.removeAll { $0 == k }
        }
      }
    }
  }

  // Each shelf replaces its own small window. Never queue the entire shelf.
  func prefetch(_ assets: [Artwork], owner: UUID) {
    windows.removeAll { $0.owner == owner }
    if !assets.isEmpty {
      windows.insert((owner, assets.prefix(18).map(key)), at: 0)
      if windows.count > 4 { windows.removeLast() }
    }
    pump()
  }

  private func next() -> Key? {
    if !visible.isEmpty { return visible.removeFirst() }
    // Reserve at least two workers for newly visible items.
    guard running.values.filter({ $0 }).count < 2 else { return nil }
    for i in windows.indices {
      while !windows[i].keys.isEmpty {
        let k = windows[i].keys.removeFirst()
        if cache[k.art] == nil && running[k] == nil && !failed.contains(k.art) { return k }
      }
    }
    return nil
  }

  private func pump() {
    guard let fetch else { return }
    while running.count < 4, let k = next() {
      let speculative = waiting[k] == nil
      running[k] = speculative
      let operation = BlockOperation { [weak self] in
        let outcome = autoreleasepool {
          fetch(k.art) { [weak self] saved in
            DispatchQueue.main.async { [weak self] in
              guard let self, k == self.key(k.art), self.running[k] != nil else { return }
              self.previews[k] = saved
              self.waiting[k]?.values.forEach { $0.preview(saved) }
            }
          }
        }
        DispatchQueue.main.async { [weak self] in self?.finish(k, outcome) }
      }
      operation.qualityOfService = speculative ? .utility : .userInitiated
      workers.addOperation(operation)
    }
  }

  private func finish(_ k: Key, _ outcome: Outcome) {
    running[k] = nil
    let saved = previews.removeValue(forKey: k)
    defer { pump() }
    guard k == key(k.art) else { return }
    checkSession?()
    guard k == key(k.art) else { return }
    if case .resolved(let image?) = outcome {
      failed.remove(k.art)
      store(image, for: k.art)
    } else {
      // A real appearance always retries. Avoid repeatedly probing missing
      // jackets as nearby cells scroll in and out of view.
      if failed.count >= 128 { failed.removeAll() }
      failed.insert(k.art)
    }
    if let requests = waiting.removeValue(forKey: k) {
      for request in requests.values {
        switch outcome {
        case .resolved(let image): request.result.resume(returning: image)
        case .temporary(let fallback): request.result.resume(returning: saved ?? request.retained ?? fallback)
        }
      }
    }
  }
}
