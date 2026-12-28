import Mobile
import SwiftUI

struct Track: Decodable {
  let Bytes: Int64
  let MIME: String
  let Offset, Seconds: Double
}
struct Chapter: Decodable {
  let Start: Double
  let Title: String
}
struct Mark: Decodable {
  let ID, Label: String
  let Spine: Int?
  let Paragraph: Int
  let Seconds: Double
  var label: String {
    if !Label.isEmpty { return Label }
    return Spine.map { "Section \($0+1), paragraph \(Paragraph+1)" } ?? "Available on the web"
  }
}
struct Place: Decodable {
  let Updated: Int64
  let Spine: Int?
  let Paragraph: Int
  let Seconds: Double
  let Finished: Bool
}
struct Job: Decodable {
  let State, Note, Cause: String
  let Progress: Int
}
struct Book: Decodable, Identifiable {
  let ID, Pair, Generation, Title, Author, Kind, Description, Series, Follow, MapID: String
  let Tracks: [Track]
  let Chapters: [Chapter]?
  let Bookmarks: [Mark]?
  let Place: Place
  let Rating: Int
  let Added, Timeline: Int64
  let Tied: Bool
  let Analysis: Job?
  var id: String { self.ID }
  var audio: Bool { Kind == "audio" }
  var duration: Double { (Tracks.last?.Offset ?? 0) + (Tracks.last?.Seconds ?? 0) }
  func chapter(_ at: Double) -> String? { Chapters?.last(where: { $0.Start <= at })?.Title }
}
struct Shelf: Decodable {
  let Items: [Book]
  let Manage, Analyze, Download: Bool
  var works: [Book] { Items.filter { !$0.audio || $0.Pair.isEmpty } }
  var recordings: [Book] { Items.filter(\.audio).sorted { $0.Place.Updated > $1.Place.Updated } }
  func book(_ id: String) -> Book? { Items.first { $0.id == id } }
  func audio(_ b: Book) -> Book? { b.audio ? b : book(b.Pair) }
  func ebook(_ b: Book) -> Book? { b.audio ? book(b.Pair) : b }
  func recent(_ b: Book) -> Int64 {
    [b, book(b.Pair)].compactMap { $0 }.filter { !$0.Place.Finished }.map { $0.Place.Updated }.max()
      ?? 0
  }
}

enum Route: Hashable {
  case detail(String)
  case reader(String, Int, Int, Bool)
  case appearance
  case player
}
struct Page: Decodable {
  let Rows: [String]
  let Count: Int
  let Ready: Bool
}

final class Library: ObservableObject {
  static let shared = Library()
  @Published private(set) var client: MobileClient?
  @Published var shelf: Shelf?
  @Published var error = ""
  @Published var busy = false
  @Published var blocked = false
  @Published var path: [Route] = []
  @Published var marker = true
  @Published var appearance = Appearance()
  private var activeScenes = Set<String>()
  private var appearanceTimer: Timer?
  let audio = Audio()

  // UIKit owns the window scenes, including a separate CarPlay scene. Poll
  // only while at least one reader window is active, once per process.
  func setActive(_ id: String, _ active: Bool) {
    if active { activeScenes.insert(id) } else { activeScenes.remove(id) }
    syncAppearance()
  }

  private func syncAppearance() {
    appearanceTimer?.invalidate()
    appearanceTimer = nil
    guard !activeScenes.isEmpty, client != nil else { return }
    appearance.refresh()
    appearanceTimer = Timer.scheduledTimer(withTimeInterval: 30, repeats: true) { [weak self] _ in
      self?.appearance.refresh()
    }
  }
  private let serial = DispatchQueue(label: "codes.noli.pagehound.changes")
  private var epoch = UUID()

  private static func listing(_ c: MobileClient) throws -> Shelf {
    try JSONDecoder().decode(Shelf.self, from: Data(c.view().utf8))
  }

  func signIn(_ server: String, _ username: String, _ password: String) {
    guard !busy else { return }
    busy = true
    error = ""
    let login = UUID()
    epoch = login
    serial.async {
      var incoming: MobileClient?
      do {
        var issue: NSError?
        guard let c = MobileConnect(server, username, password, nil, &issue) else {
          throw issue ?? URLError(.cannotConnectToHost) as NSError
        }
        incoming = c
        try c.reload()
        let listing = try Self.listing(c)
        DispatchQueue.main.async {
          guard self.epoch == login else {
            DispatchQueue.global().async { c.close() }
            return
          }
          self.client = c
          self.shelf = listing
          self.syncAppearance()
          self.busy = false
        }
      } catch {
        incoming?.close()
        DispatchQueue.main.async {
          if self.epoch == login {
            self.busy = false
            self.error = error.localizedDescription
          }
        }
      }
    }
  }

  func logout(_ message: String = "") {
    let old = client
    epoch = UUID()
    client = nil
    syncAppearance()
    appearance = Appearance()
    audio.clear()
    path = []
    shelf = nil
    marker = true
    busy = false
    blocked = false
    error = message
    DispatchQueue.global().async { old?.close() }
  }

  func fail(_ c: MobileClient, _ err: Error) {
    guard client === c else { return }
    if c.closed() {
      logout("Your session ended. Sign in again.")
    } else {
      error = err.localizedDescription
    }
  }

  func reload() {
    audio.pause()
    audio.clear()
    path = []
    run(reload: true) { try $0.reload() }
  }

  func poll(_ id: String) { run { try $0.poll(id) } }
  func edit(
    _ b: Book, _ kind: String, _ value: String = "", time: Double = 0,
    spine: Int = 0, paragraph: Int = 0
  ) {
    let pairing = kind == "join" || kind == "separate"
    if pairing {
      guard !busy, !blocked else { return }
      // Order the final player save ahead of catalog replacement. Playback
      // must never resume automatically against the replacement's revisions.
      audio.pause()
      audio.clear()
      path = []
    }
    run(reload: pairing, write: true, source: kind == "place" ? b.id : nil) {
      if b.audio && kind == "place" {
        // Use the timeline of the observed item, never a newer shelf revision.
        try $0.playback(b.id, timeline: b.Timeline, seconds: time, value: value)
      } else {
        try $0.change(
          b.id, kind: kind, value: value, seconds: time, spine: spine, paragraph: paragraph)
      }
    }
  }
  private func run(
    reload: Bool = false, write: Bool = false, source: String? = nil,
    _ action: @escaping (MobileClient) throws -> Void
  ) {
    guard let c = client, !busy, !blocked || reload else { return }
    if reload { busy = true }
    serial.async {
      do {
        try action(c)
        let next = try Self.listing(c)
        DispatchQueue.main.async {
          guard self.client === c else { return }
          let previous = self.shelf?.book(self.audio.current)
          self.shelf = next
          if let previous, let b = next.book(self.audio.current), source == b.Pair,
            previous.Timeline != b.Timeline
          {
            self.audio.adopt(b, client: c)
          }
          if reload {
            self.busy = false
            self.error = ""
            self.blocked = false
          }
        }
      } catch {
        DispatchQueue.main.async {
          guard self.client === c else { return }
          if reload { self.busy = false }
          if write && c.needsReload() {
            self.blocked = true
            self.audio.pause()
          }
          self.fail(c, error)
        }
      }
    }
  }

  func listen(_ b: Book, at: Double? = nil, show: Bool = true) {
    guard !blocked, !busy, let c = client else { return }
    audio.start(b, client: c, at: at)
    if show { path.append(.player) }
  }
  func read(_ b: Book, at mark: Mark? = nil, along: Bool = false) {
    if !along { audio.pause() }
    let s = mark?.Spine ?? b.Place.Spine ?? 0
    let p = mark?.Paragraph ?? b.Place.Paragraph
    path.append(.reader(b.id, s, p, mark != nil))
  }
}

func clock(_ seconds: Double) -> String {
  let n = Int(max(0, seconds.isFinite ? seconds : 0))
  return n >= 3600
    ? String(format: "%d:%02d:%02d", n / 3600, n / 60 % 60, n % 60)
    : String(format: "%d:%02d", n / 60, n % 60)
}
