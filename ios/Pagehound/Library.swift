import Combine
import Mobile
import SwiftUI

struct Named: Decodable, Identifiable {
  let ID, Name: String
  let Visibility: String?
  var id: String { self.ID.isEmpty ? Name : self.ID }
}
struct SeriesEntry: Decodable { let ID, Name, Number: String }
struct CollectionEntry: Decodable, Identifiable {
  let ID, Name: String
  let Items: [String]?
  let Shared: Bool
  let Revision: Int64
  var id: String { self.ID }
  // A book is in a collection if any of its files here is. Compare with work.
  func works(in shelf: Shelf) -> Set<String> {
    Set((Items ?? []).compactMap { shelf.book($0)?.work })
  }
  func includes(_ b: Book, in shelf: Shelf) -> Bool {
    (Items ?? []).contains { shelf.book($0)?.work == b.work }
  }
}
struct HeldPlace: Decodable {
  let ID: String
  let Seconds: Double
  let Revision: Int64
}
struct OldPlace: Decodable { let Place: Place }
struct Removal: Decodable {
  let Mark: Mark
  let Until, Revision: Int64
}
struct ReadingSettings: Decodable {
  let Revision, Follow: String
  let Highlight: Bool
}
struct ToolGrant: Decodable, Identifiable {
  let target: String
  let file: String?
  var id: String { file ?? target }
}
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
    return Spine.map { "Section \($0+1), paragraph \(Paragraph+1)" } ?? "No matching passage"
  }
}
struct Place: Decodable {
  let Revision: Int64
  let Updated: Int64
  let Spine: Int?
  let Paragraph: Int
  let Seconds: Double
  let Finished: Bool
  let Manual: Bool?
  var started: Bool { (Spine ?? 0) > 0 || Paragraph > 0 || Seconds > 0 }
}
struct Job: Decodable {
  let ID, State, Note, Cause: String
  let Revision: Int64
  let CanCancel: Bool?
  let Progress: Int
  var status: String { analysisStatus(State, cause: Cause) }
  var cancellation: String { State == "requested" ? "Cancel request" : "Cancel analysis" }
}
struct Book: Decodable, Identifiable {
  let Library, Number, Subtitle, Publisher, PublishedYear, Language, ISBN, ASIN: String
  let Visibility: String?
  let AudienceRevision: Int64?
  let SharingActions: [String]?
  let ProgressActionsV1: Bool?
  var personal: Bool { Visibility == "private" }
  var format: String { audio ? "Audiobook" : "Ebook" }
  let Contributors: [Named]?
  let SeriesList: [SeriesEntry]?
  let Genres, Tags, Narrators: [String]?
  let MetadataRevision, BookmarksRevision: Int64
  let Previous: OldPlace?
  let Held: [HeldPlace]?
  let Removed: Removal?
  let ListeningHeld, MigrationHeld: Bool
  var byline: String {
    let labels = (Contributors ?? []).map { $0.Name }
    return labels.isEmpty ? Author : labels.joined(separator: ", ")
  }

  let ID, Pair, Generation, Title, Author, Kind, Description, Series, Follow, MapID: String
  let Tracks: [Track]
  let Chapters: [Chapter]?
  let Bookmarks: [Mark]?
  let Place: Place
  let Rating: Int
  let Added, Timeline, PairRevision: Int64
  var companionGeneration: String?
  var binding: EditionBinding {
    EditionBinding(item: self.ID, generation: Generation, companion: Pair,
                   companionGeneration: companionGeneration ?? "", revision: PairRevision)
  }
  var handoffPlace: HandoffPlace {
    HandoffPlace(edition: binding, revision: Place.Revision, follow: Follow, map: MapID)
  }
  let Tied: Bool
  let Analysis: Job?
  var id: String { self.ID }
  let Stored: Bool?
  // Every file of one book has the same value. Go works it out.
  let Work: String?
  var work: String { Work ?? self.ID }
  // Without a connection only what is on this device can be opened.
  var ready: Bool { !Pagehound.Library.shared.offline || Stored == true }
  var audio: Bool { Kind == "audio" }
  var duration: Double { (Tracks.last?.Offset ?? 0) + (Tracks.last?.Seconds ?? 0) }
  var resumeTime: Double {
    playbackStart(seconds: Place.Seconds, duration: duration)
  }
  var held: Bool { MigrationHeld || ListeningHeld || !(Held ?? []).isEmpty }
  func compatibleProgress(with mate: Book?) -> Bool {
    guard !Pair.isEmpty else { return mate == nil }
    guard let mate, mate.ID == Pair, mate.Pair == self.ID, mate.audio != audio else { return false }
    return (mate.ProgressActionsV1 == true) == (ProgressActionsV1 == true)
  }
  func supportsProgress(with mate: Book?) -> Bool {
    ProgressActionsV1 == true && compatibleProgress(with: mate)
  }
  func chapterAt(_ at: Double) -> Chapter? { Chapters?.last { $0.Start <= at } }
  func chapter(_ at: Double) -> String? { chapterAt(at)?.Title }
  var location: String {
    if audio { return clock(duration - resumeTime) + " left" }
    if let spine = Place.Spine { return "Section \(spine + 1)" }
    return "In progress"
  }
}

struct ProgressRequest {
  let edition: Book
  let companion: Book?
  let action: ProgressAction
  let both: Bool

  var label: String { action.label(both: both) }
  var modern: Bool { edition.supportsProgress(with: companion) }
  var question: String {
    let subject: String
    if both, let companion {
      subject = edition.Title == companion.Title ? "the ebook and audiobook of “\(edition.Title)”" :
        "the ebook “\(edition.Title)” and audiobook “\(companion.Title)”"
    } else { subject = "the \(edition.format.lowercased()) “\(edition.Title)”" }
    switch action {
    case .reset: return "Reset progress for \(subject) on every device? Your bookmarks will stay."
    case .finish: return "Mark \(subject) finished?"
    case .unfinished: return "Mark \(subject) unfinished?"
    }
  }
  var consequence: String? {
    guard !modern && action == .finish else { return nil }
    if both { return "This server moves the audiobook to the end." }
    if edition.audio {
      return companion == nil ? "This server moves playback to the end." :
        "This server moves playback to the end and may also finish the ebook."
    }
    return companion == nil ? nil : "This server may also move the audiobook to the end."
  }
}

struct ModeChoice {
  let ebook, audiobook: Book
  let mode: BookMode
  let choices: Int
  var text: Handoff? { mode == .read ? .saved : (choices & 1 != 0 ? .fromText : nil) }
  var audio: Handoff? { mode == .listen ? .saved : (choices & 2 != 0 ? .fromAudio : nil) }
  func matches(_ shelf: Shelf?) -> Bool {
    HandoffReview(text: ebook.handoffPlace, audio: audiobook.handoffPlace)
      .matches(text: shelf?.book(ebook.ID)?.handoffPlace, audio: shelf?.book(audiobook.ID)?.handoffPlace)
  }
}
// Index once during background decoding. Looking ahead must not scan the
// whole catalog for every visible cover or each book in a series stack.
struct BookIndex: Decodable, RandomAccessCollection {
  private let books: [Book]
  private let positions: [String: Int]
  let privateLibrary: String?
  init(from decoder: Decoder) throws {
    var decoded = try [Book](from: decoder)
    var result = [String: Int](minimumCapacity: decoded.count)
    for (i, book) in decoded.enumerated() { result[book.id] = i }
    for i in decoded.indices {
      if let j = result[decoded[i].Pair] { decoded[i].companionGeneration = decoded[j].Generation }
    }
    books = decoded
    positions = result
    privateLibrary = books.first(where: \.personal)?.Library
  }
  var startIndex: Int { books.startIndex }
  var endIndex: Int { books.endIndex }
  subscript(_ i: Int) -> Book { books[i] }
  func book(_ id: String) -> Book? { positions[id].map { books[$0] } }
}

struct Shelf: Decodable {
  let Username: String
  let PrivateLibrariesV1: Bool?
  let UploadOptions: UploadChoices?
  private var projection: Filters?
  var filters: Filters { projection ?? Filters() }
  var hasScopes: Bool { UploadOptions?.Enabled == true || Items.privateLibrary != nil }
  func canUpload(from filters: Filters) -> Bool {
    guard Upload else { return false }
    if PrivateLibrariesV1 == true { return UploadOptions?.canUpload(from: filters) == true }
    guard filters.scope != "private" else { return false }
    return branches.contains { filters.branch.isEmpty || filters.branch == $0.ID }
  }
  var branches: [Named] {
    (Libraries ?? []).filter {
      $0.Visibility != "private" && $0.ID != Items.privateLibrary && $0.ID != UploadOptions?.personal?.id
    }
  }
  func scoped(_ filters: Filters) -> Shelf {
    var copy = self
    copy.projection = filters.audience
    return copy
  }
  func includes(_ b: Book) -> Bool { filters.includes(b.Visibility, library: b.Library) }
  func name(of b: Book) -> String {
    b.personal ? "Private" : Libraries?.first { $0.ID == b.Library }?.Name ?? "Shared"
  }
  let Metadata, Admin, Invite, Upload, Convert, Install, NativeManage, BookmarkNotes, MarkRead: Bool
  let FinishRevision: Int64
  let Libraries: [Named]?
  let Collections: [CollectionEntry]?

  let Items: BookIndex
  let RecordingIDs: Set<String>?
  let Manage, Analyze, Download: Bool
  let CopiesRevision: Int64?
  var recordings: [Book] {
    Items.filter(isRecording).sorted { $0.Place.Updated > $1.Place.Updated }
  }
  func isRecording(_ b: Book) -> Bool {
    // All books uses Go's chosen reference. A scoped list can still play
    // the other copy at its own position.
    b.audio && b.ready && includes(b) && (filters.scoped || RecordingIDs?.contains(b.ID) != false)
  }
  func book(_ id: String) -> Book? {
    guard let b = Items.book(id), includes(b) else { return nil }
    return b
  }
  func audio(_ b: Book) -> Book? { b.audio ? b : book(b.Pair) }
  func ebook(_ b: Book) -> Book? { b.audio ? book(b.Pair) : b }
  func recent(_ b: Book) -> Int64 {
    [b, book(b.Pair)].compactMap { $0 }.filter { !$0.Place.Finished }.map { $0.Place.Updated }.max()
      ?? 0
  }
}

enum Route: Hashable {
  case activity(UUID)
  case detail(String, Filters = Filters())
  case sharing(SharingRequest)
  case reader(String, Int, Int, Bool, Bool)
  case downloads
  case account
  case administration
  case group(String, String, String, Filters)
  case appearance
  case player
}
struct Page: Decodable {
  let Titles: [String]
  let Publisher: String
  let Rows: [String]
  let Count: Int
  let Ready: Bool
}

final class Library: ObservableObject {
  static let shared = Library()
  private init() {
    // A terminated export never survives the next process launch.
    let fm = FileManager.default
    for file
      in (try? fm.contentsOfDirectory(at: .temporaryDirectory, includingPropertiesForKeys: nil))
      ?? [] where file.lastPathComponent.hasPrefix("pagehound-export-")
    {
      try? fm.removeItem(at: file)
    }
  }
  private let sessions = MobileNewSessions(SignInStore(), DeviceStorage.root.path)!
  private var started = false
  @Published private(set) var restoring = false
  @Published private(set) var recovery = ""
  @Published private(set) var remembered = false
  var reconnectLabel: String { remembered ? "Reconnect" : "Sign in to sync" }

  func start() {
    guard !started else { return }
    started = true
    restore()
  }

  private func restore() {
    guard client == nil, pending == nil, !busy else { return }
    busy = true
    restoring = true
    recovery = ""
    error = ""
    let login = epoch
    serial.async {
      var issue: NSError?
      let incoming = MobileRestore(self.sessions, nil, &issue)
      let failure = issue?.localizedDescription
      let saved = MobileCanOpenSaved(DeviceStorage.root.path)
      DispatchQueue.main.async {
        guard self.epoch == login else {
          DispatchQueue.global().async { incoming?.disconnect() }
          return
        }
        self.busy = false
        if let failure {
          // A temporarily unavailable Keychain may still hold our login.
          self.remembered = true
          self.recovery = failure
        } else if let incoming {
          self.remembered = true
          self.pending = incoming
          if saved { self.watchStart(incoming) }
          self.openLibrary(incoming)
        } else {
          self.remembered = false
          self.restoring = false
        }
      }
    }
  }

  func checkSignIn() {
    if sessions.saveFailed() {
      error = "Couldn’t save your sign-in. You may need to sign in again next time."
    }
  }

  @MainActor private(set) lazy var artwork = ArtworkLoader()
  // Whatever loads through the client starts again when this changes. Views
  // belong to a visit, which survives a reconnection.
  private(set) var clientEpoch = 0
  var visit: UUID { epoch }
  @Published private(set) var client: MobileClient? {
    didSet {
      clientEpoch += 1
      MainActor.assumeIsolated {
        guard let client else {
          artwork.attach(fetch: nil)
          return
        }
        artwork.attach(fetch: { art, preview in
          art.load(client, preview: preview)
        }, checkSession: { [weak self] in
          if self?.client === client && client.closed() {
            self?.logout("Your session ended. Sign in again.")
          } else {
            self?.recheckAccess(client)
          }
        })
      }
    }
  }
  @Published private var pending: MobileClient?
  private var retryUntil: ContinuousClock.Instant?
  private var nextAccessCheck: ContinuousClock.Instant?
  private var checkingClient: MobileClient?
  // Not published, so a poll never redraws the whole app.
  let waveChecks = PassthroughSubject<Void, Never>()
  var openingLibrary: Bool { pending != nil }
  @Published var revision = 0
  @Published private(set) var catalogGeneration = 0
  @Published var artRevision = 0 {
    didSet { MainActor.assumeIsolated { artwork.invalidate() } }
  }
  @Published var shelf: Shelf? { didSet { revision += 1 } }
  @Published private(set) var retryFailed = false
  @Published private(set) var pendingDecision = "" {
    didSet { if pendingDecision.isEmpty && retryFailed { retryFailed = false } }
  }
  var notices: LibraryNotices {
    let focused: Bool
    switch path.last {
    case .reader, .player: focused = true
    default: focused = false
    }
    return LibraryNotices(error: error, place: unconfirmed, blocked: blocked,
                          pending: !pendingDecision.isEmpty, readingOrPlaying: focused)
  }
  private var retryNotice = ""
  @Published private(set) var checkingAccess = false
  private(set) var uploadOrigin = Filters()
  @Published var libraryFilters = Filters()
  @Published var error = ""
  private var independentPlayback: String?
  @Published var busy = false {
    didSet { if !busy { independentPlayback = nil } }
  }
  @Published var blocked = false
  @Published var confirmSwitch = false
  @Published var path: [Route] = []
  @Published var marker = true
  @Published var preferences: ReadingSettings?
  var upload: MobileUpload? {
    didSet { if upload == nil { uploadOperation = nil } }
  }
  @Published var uploadOperation: UploadOperation? {
    didSet { updateUploadIdleTimer() }
  }
  var savingUpload: Bool { uploadOperation?.saving == true }
  @Published var grant: ToolGrant?
  private(set) var toolOwner: String? {
    didSet { updateUploadIdleTimer() }
  }
  // Auto-lock is shared by all windows. A match can outlive the review
  // screen, and a pending receipt can outlive the window that submitted it.
  private var idleTimerBeforeUpload: Bool?
  private func updateUploadIdleTimer() {
    MainActor.assumeIsolated {
      if uploadOperation != nil && toolOwner != nil {
        guard idleTimerBeforeUpload == nil else { return }
        idleTimerBeforeUpload = UIApplication.shared.isIdleTimerDisabled
        UIApplication.shared.isIdleTimerDisabled = true
      } else if let previous = idleTimerBeforeUpload {
        UIApplication.shared.isIdleTimerDisabled = previous
        idleTimerBeforeUpload = nil
      }
    }
  }
  @Published var type = TextOptions()
  @Published private var unsaved: [String: String] = [:]
  var unconfirmed: String { unsaved.values.sorted().joined(separator: "\n") }
  @Published var appearance = Appearance()
  // Resigning active for a system overlay is not a trip to the background.
  private var foregroundScenes = Set<String>()
  private var activeScenes = Set<String>() {
    didSet { if inFront == activeScenes.isEmpty { inFront.toggle() } }
  }
  // UIKit owns the windows, so SwiftUI's scenePhase stays inactive here.
  @Published private(set) var inFront = false
  private var appearanceTimer: Timer?
  let audio = Audio()
  private let worker = DownloadWorker()
  var offline: Bool { client?.offline() == true }
  @Published var confirmExit = false
  @Published var pendingCount = 0
  @Published var hasHeldPlaces = false
  func requestExit() {
    guard !busy else { return }
    let login = epoch
    Task { @MainActor in
      let (empty, count, held) = await Task.detached { [sessions] in
        let count = MobileUnsyncedCount(DeviceStorage.root.path)
        return (MobileMaySkipRemovalPrompt(DeviceStorage.root.path), count,
                count == 0 && sessions.hasHeldPlaces())
      }.value
      guard self.epoch == login, !busy else { return }
      if empty && count == 0 && !held && client?.storagePaused() != true {
        logout(erase: true)
        return
      }
      pendingCount = count
      hasHeldPlaces = held
      confirmExit = true
    }
  }
  func confirmRemoval() {
    // Let SwiftUI dismiss the confirmation before publishing the busy state.
    let login = epoch
    DispatchQueue.main.async {
      guard self.epoch == login else { return }
      self.logout(erase: true)
    }
  }
  func resolve(_ id: String, choice: String, review: String) {
    run(reload: true, write: true) { try $0.resolveDownload(id, choice: choice, review: review) }
  }
  func download(_ key: String, save: Bool) {
    if !save && audio.current == key {
      audio.pause()
      audio.clear()
      path.removeAll { $0 == .player }
    }
    run { try $0.download(key, save: save) }
  }
  func leaveDownloads(expired: Bool = false, discard: Bool = false) {
    guard let c = client, !busy else { return }
    if c.sessionEnded() {
      logout("Your session ended. Sign in again.")
      return
    }
    if !expired && !discard { audio.pause() }
    guard !busy else { return }
    busy = true
    serial.async {
      let ready = expired || discard || c.canLeaveLibrary()
      DispatchQueue.main.async {
        guard self.client === c else { return }
        if ready || c.accessEnded() {
          // The server is answering, so go on with it at once.
          let answered = expired && self.pending != nil
          self.logout(
            expired && !self.remembered ? "Sign in to renew offline access." : "", detach: true)
          // Expiration is a passive event, even if the reader is visible.
          if expired && self.remembered && !answered {
            self.restoring = true
            self.recovery = "Reconnect to renew offline access."
          } else if self.remembered {
            self.restore()
          }
        } else {
          self.busy = false
          self.confirmSwitch = true
        }
      }
    }
  }
  func useDownloads(discard: Bool = false) {
    guard !busy, grant == nil else { return }
    let current = client
    if !blocked && !discard { audio.pause() }
    guard !busy else { return }
    busy = true
    let login = epoch
    let wasBlocked = blocked
    serial.async {
      if let current, !discard && (wasBlocked || !current.canLeaveLibrary()) {
        DispatchQueue.main.async {
          guard self.epoch == login else { return }
          self.busy = false
          self.confirmSwitch = true
        }
        return
      }
      current?.saveLibrary()
      var issue: NSError?
      let c = MobileOpenSaved(DeviceStorage.root.path, &issue)
      let listing = c.flatMap { try? Self.listing($0) }
      let failure = issue?.localizedDescription
      DispatchQueue.main.async {
        guard login == self.epoch else {
          c?.close()
          return
        }
        self.busy = false
        guard let c, let listing else {
          self.error = failure ?? "Couldn’t open your saved library."
          return
        }
        self.logout(detach: true)
        self.chosen = current != nil
        self.publish(c, listing)
      }
    }
  }

  // UIKit owns the window scenes, including a separate CarPlay scene. Poll
  // only while at least one reader window is active, once per process.
  func noteUse(entry: Bool = false, flush: Bool = false) {
    guard let c = client else { return }
    guard flush ? c.flushUse() : c.noteUse(entry) else { return }
    Task { @MainActor in
      let lifetime = ActivityLifetime()
      await Task.detached(priority: .utility) { c.drainUse() }.value
      lifetime.finish()
      if self.client === c && c.closed() {
        self.logout("Your session ended. Sign in again.")
      }
    }
  }

  func leaveForeground(_ id: String) {
    if foregroundScenes.remove(id) != nil && foregroundScenes.isEmpty {
      noteUse(flush: true)
      guard let c = client, !c.offline() else { return }
      Task { @MainActor in
        let lifetime = ActivityLifetime()
        await Task.detached(priority: .utility) { c.saveLibrary() }.value
        lifetime.finish()
      }
    }
  }

  func setActive(_ id: String, _ active: Bool) {
    if active {
      if foregroundScenes.isEmpty { noteUse(entry: true) }
      if activeScenes.isEmpty { nudge() }
      foregroundScenes.insert(id)
      expireRetry()
      checkSignIn()
      if activeScenes.isEmpty && restoring && pending != nil && !busy && !confirmExit {
        retryLibrary()
      }
    }
    if active { activeScenes.insert(id) } else { activeScenes.remove(id) }
    syncAppearance()
  }

  private func syncAppearance() {
    appearanceTimer?.invalidate()
    appearanceTimer = nil
    Task { @MainActor in self.worker.update(self, active: !self.activeScenes.isEmpty) }
    guard !activeScenes.isEmpty, client != nil, !offline else { return }
    appearance.refresh()
    appearanceTimer = Timer.scheduledTimer(withTimeInterval: 30, repeats: true) { [weak self] _ in
      self?.checkSignIn()
      self?.appearance.refresh()
    }
  }
  private let serial = DispatchQueue(label: "codes.noli.pagehound.changes")
  // Loading a library can take long. Nothing else waits for it.
  private let loading = DispatchQueue(label: "codes.noli.pagehound.loading", qos: .userInitiated)
  private var epoch = UUID()

  private static func listing(_ c: MobileClient) throws -> Shelf {
    try JSONDecoder().decode(Shelf.self, from: Data(c.view().utf8))
  }

  func signIn(_ server: String, _ username: String, _ password: String) {
    guard !busy, client == nil, pending == nil else { return }
    busy = true
    error = ""
    let login = UUID()
    epoch = login
    serial.async {
      var issue: NSError?
      let incoming = MobileConnect(server, username, password, nil, &issue)
      let message = issue?.localizedDescription
      DispatchQueue.main.async {
        guard self.epoch == login else {
          DispatchQueue.global().async { incoming?.close() }
          return
        }
        guard let incoming else {
          self.busy = false
          self.error = message ?? "Couldn’t sign in."
          return
        }
        self.pending = incoming
        self.openLibrary(incoming)
      }
    }
  }

  private func expireRetry() {
    if let retryUntil, ContinuousClock.now >= retryUntil {
      logout("Sign in again to load your library.")
    }
  }

  func pauseRestore() {
    guard restoring, busy, let c = pending else { return }
    pending = nil
    let login = UUID()
    epoch = login
    DispatchQueue.global().async {
      c.disconnect()
      DispatchQueue.main.async {
        guard self.epoch == login else { return }
        self.busy = false
        self.recovery = "Library loading paused."
      }
    }
  }

  func retryLibrary() {
    expireRetry()
    guard !busy else { return }
    error = ""
    recovery = ""
    if let pending { openLibrary(pending) } else if restoring { restore() }
  }

  private func openLibrary(_ c: MobileClient) {
    retryUntil = nil
    busy = true
    let login = epoch
    load(c) { result in
      guard self.epoch == login, self.pending === c else { return }
      if self.client != nil { self.swap(c, result) } else { self.openFirst(c, result) }
    }
  }

  private func load(_ c: MobileClient, _ done: @escaping (Result<Shelf?, Error>) -> Void) {
    loading.async {
      let result = Result<Shelf?, Error> {
        var issue: NSError?
        let json = c.openLibrary(&issue)
        if let issue { throw issue }
        if json.isEmpty { return nil }
        return try JSONDecoder().decode(Shelf.self, from: Data(json.utf8))
      }
      DispatchQueue.main.async {
        // The saved library is opening. Decide after it is on screen.
        if self.openingSaved { self.waiting = { done(result) } } else { done(result) }
      }
    }
  }

  private func openFirst(_ c: MobileClient, _ result: Result<Shelf?, Error>) {
    let login = epoch
    guard case .success(let listing?) = result else {
      var failure: Error?
      if case .failure(let error) = result { failure = error }
      if restoring && !c.closed() {
        showSaved { opened in
          guard self.epoch == login, self.pending === c else { return }
          if opened {
            if c.answers() > 0 { self.tryDelay = 60 }
            self.drop(c)
          } else {
            self.busy = false
            self.recovery = failure?.localizedDescription
              ?? "Your library is still updating. Try again in a moment."
          }
        }
        return
      }
      busy = false
      if let failure {
        logout(failure.localizedDescription)
        return
      }
      retryUntil = ContinuousClock.now + .seconds(300)
      DispatchQueue.main.asyncAfter(deadline: .now() + 300) { [weak self] in self?.expireRetry() }
      return
    }
    // Only a still-current, completely decoded login can take ownership
    // of this device. The cancel action is gone during this commit.
    let resumed = restoring
    pending = nil
    serial.async {
      do {
        try Self.attach(c)
        if !resumed { self.sessions.remember(c) }
        // Continue where this device left off.
        let shown = c.continuesOffline() ? try Self.listing(c) : listing
        DispatchQueue.main.async {
          guard self.epoch == login else {
            DispatchQueue.global().async { c.disconnect() }
            return
          }
          self.busy = false
          self.opened(c, shown)
        }
      } catch {
        if resumed { c.disconnect() } else { c.close() }
        DispatchQueue.main.async {
          guard self.epoch == login else { return }
          if resumed {
            self.busy = false
            self.recovery = error.localizedDescription
          } else {
            self.logout(error.localizedDescription)
          }
        }
      }
    }
  }

  private static func attach(_ c: MobileClient) throws {
    if let root = try? DeviceStorage.prepare() {
      try c.enableDownloads(root)
    } else {
      try c.storageUnavailable(DeviceStorage.root.path)
    }
  }

  // An online library is on screen.
  private func opened(_ c: MobileClient, _ listing: Shelf) {
    restoring = false
    remembered = true
    checkSignIn()
    publish(c, listing)
    pendingDecision = c.pendingDecision()
    if !foregroundScenes.isEmpty { noteUse(entry: true) }
    readPreferences()
    if c.storagePaused() {
      error = "Downloads are paused. You can still stream. Check Downloads in Account."
    }
  }

  private func publish(_ c: MobileClient, _ listing: Shelf) {
    client = c
    savedAt = c.offline() ? c.savedAt() : 0
    shelf = listing
    if c.offline() { watchSaved(c) }
    syncAppearance()
  }

  // MARK: The saved library

  // When the server sent the saved list, or 0 for downloads only.
  @Published private(set) var savedAt: Int64 = 0
  // The reader asked for a connection while the offline library is open.
  @Published private(set) var connecting = false
  private var chosen = false  // opened offline on purpose
  private var openingSaved = false
  private var waiting: (() -> Void)?
  var stoppedAt = ContinuousClock.now
  private var trying = false
  private var nextTry = ContinuousClock.now
  private var tryDelay = 30.0

  private func drop(_ c: MobileClient) {
    if pending === c { pending = nil }
    DispatchQueue.global().async { c.disconnect() }
  }

  // A server that doesn't answer must not hold back what is on the device.
  // Once it answers, a large library may take its time.
  private func watchStart(_ c: MobileClient) {
    let login = epoch
    Task { @MainActor in
      var answers: Int64 = 0
      var since = ContinuousClock.now
      while epoch == login, pending === c, client == nil {
        try? await Task.sleep(for: .milliseconds(200))
        if c.answers() != answers {
          answers = c.answers()
          since = .now
        }
        if since.duration(to: .now) >= .seconds(answers == 0 ? 3 : 10) {
          if epoch == login, pending === c { showSaved { _ in } }
          return
        }
      }
    }
  }

  private func showSaved(_ done: @escaping (Bool) -> Void) {
    guard client == nil, !openingSaved else {
      done(client != nil)
      return
    }
    openingSaved = true
    let login = epoch
    serial.async {
      let local = MobileOpenSaved(DeviceStorage.root.path, nil)
      let listing = local.flatMap { try? Self.listing($0) }
      DispatchQueue.main.async {
        self.openingSaved = false
        guard self.epoch == login else {
          DispatchQueue.global().async { local?.disconnect() }
          return
        }
        let usable = local != nil && listing != nil
        if let local, let listing {
          self.busy = false
          self.restoring = false
          self.recovery = ""
          self.publish(local, listing)
        }
        done(usable)
        let next = self.waiting
        self.waiting = nil
        next?()
      }
    }
  }

  // Sheets and alerts are UIKit presentations, whichever view opened them.
  private var presenting: Bool {
    MainActor.assumeIsolated {
      UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows)
        .contains { $0.rootViewController?.presentedViewController != nil }
    }
  }

  // Never load a catalog that couldn't be shown right away.
  private var eligible: Bool {
    guard offline, inFront, !busy, !blocked, !audio.wantsPlay, unsaved.isEmpty, grant == nil, upload == nil,
      !confirmExit, !confirmSwitch, !presenting,
      !path.contains(where: { route in
        switch route {
        case .reader, .player, .sharing: return true
        default: return false
        }
      }) else { return false }
    if connecting { return true }
    return !chosen && (audio.current.isEmpty || stoppedAt.duration(to: .now) > .seconds(60))
  }

  func nudge() { nextTry = min(nextTry, .now) }

  private func watchSaved(_ local: MobileClient) {
    tryDelay = 30
    nextTry = .now + .seconds(tryDelay)
    Task { @MainActor in
      while client === local {
        try? await Task.sleep(for: .seconds(1))
        guard client === local else { return }
        if local.sessionEnded() {
          logout("Your session ended. Sign in again.")
        } else if remembered, eligible, .now >= nextTry {
          connect()
        }
      }
    }
  }

  // The offline library stays open until the new one is complete.
  private func connect() {
    // An attempt that is already running answers for this one too.
    guard !trying, pending == nil else { return }
    trying = true
    let login = epoch
    let local = client
    nextTry = .now + .seconds(tryDelay)
    serial.async {
      var issue: NSError?
      let incoming = MobileRestore(self.sessions, nil, &issue)
      let failure = issue?.localizedDescription
      DispatchQueue.main.async {
        self.trying = false
        guard self.epoch == login, self.client === local, self.pending == nil else {
          DispatchQueue.global().async { incoming?.disconnect() }
          return
        }
        guard let incoming else {
          if failure == nil { self.remembered = false } else if self.connecting { self.error = failure! }
          self.connecting = false
          return
        }
        self.pending = incoming
        self.load(incoming) { result in
          guard self.epoch == login, self.pending === incoming else { return }
          self.swap(incoming, result)
        }
      }
    }
  }

  private func swap(_ c: MobileClient, _ result: Result<Shelf?, Error>) {
    let login = epoch
    let asked = connecting
    guard let local = client, case .success(.some) = result else {
      // A server that answers but can't deliver gets more time.
      nextTry = .now + .seconds(tryDelay)
      if c.answers() > 0 { tryDelay = min(tryDelay * 2, 600) }
      connecting = false
      if asked {
        if case .failure(let issue) = result { error = issue.localizedDescription }
        else { error = "Your library is still updating. Try again in a moment." }
      }
      drop(c)
      return
    }
    guard eligible else {
      nextTry = .now
      connecting = false
      drop(c)
      return
    }
    // Queue the last place first. From then on nothing new may start.
    audio.pause()
    busy = true
    connecting = false
    serial.async {
      let ready = local.canLeaveLibrary()
      DispatchQueue.main.async {
        guard self.epoch == login, self.client === local else { return }
        guard ready else {
          self.busy = false
          self.confirmSwitch = asked
          self.drop(c)
          return
        }
        self.audio.clear()
        self.pending = nil
        self.serial.async {
          let opened = Result<Shelf, Error> {
            try Self.attach(c)
            // Places reached offline are laid over the new list.
            return try Self.listing(c)
          }
          DispatchQueue.main.async {
            guard self.epoch == login else {
              DispatchQueue.global().async { c.disconnect() }
              return
            }
            self.busy = false
            switch opened {
            case .success(let listing):
              self.keepPlace(in: listing)
              self.opened(c, listing)
              DispatchQueue.global().async { local.disconnect() }
            case .failure(let issue):
              self.drop(c)
              guard local.accessEnded() else {
                self.error = issue.localizedDescription
                return
              }
              // This device may no longer show the old list.
              self.logout(detach: true)
              self.restoring = true
              self.recovery = issue.localizedDescription
            }
          }
        }
      }
    }
  }

  // Leave only the pages of books that are gone.
  private func keepPlace(in next: Shelf) {
    path.removeAll { route in
      if case .detail(let id, let filters) = route { return next.scoped(filters).book(id) == nil }
      return false
    }
    if !libraryFilters.branch.isEmpty, next.Libraries?.contains(where: { $0.ID == libraryFilters.branch }) != true {
      libraryFilters.branch = ""
    }
  }

  func reconnect() {
    guard let local = client, local.offline(), !busy, !connecting else { return }
    guard remembered else {
      leaveDownloads()
      return
    }
    guard !blocked, unsaved.isEmpty else {
      confirmSwitch = true
      return
    }
    audio.pause()
    error = ""
    chosen = false
    connecting = true
    nudge()
    connect()
  }

  func logout(_ message: String = "", erase: Bool = false, detach: Bool = false) {
    if erase {
      guard !busy else { return }
      busy = true
      let login = epoch
      serial.async {
        do {
          try self.sessions.forget()
          DispatchQueue.main.async {
            if self.epoch == login { self.reset(message, erase: true, detach: false) }
          }
        } catch {
          DispatchQueue.main.async {
            guard self.epoch == login else { return }
            self.busy = false
            self.error = error.localizedDescription
          }
        }
      }
      return
    }
    reset(message, erase: false, detach: detach)
  }

  private func reset(_ message: String, erase: Bool, detach: Bool) {
    if !detach { remembered = false }
    restoring = false
    recovery = ""
    let transfer = upload
    upload = nil
    transfer?.stop()
    let old = [client, pending].compactMap { $0 }
    waiting = nil
    connecting = false
    chosen = false
    savedAt = 0
    epoch = UUID()
    retryUntil = nil
    pending = nil
    client = nil
    grant = nil
    toolOwner = nil
    preferences = nil
    pendingDecision = ""
    retryNotice = ""
    checkingAccess = false
    checkingClient = nil
    nextAccessCheck = nil
    libraryFilters = Filters()
    uploadOrigin = Filters()
    type = TextOptions()
    unsaved.removeAll()
    syncAppearance()
    appearance = Appearance()
    audio.clear()
    path = []
    shelf = nil
    marker = true
    busy = false
    blocked = false
    error = message
    confirmExit = false
    pendingCount = 0
    hasHeldPlaces = false
    confirmSwitch = false
    if erase { busy = true }
    serial.async {
      if erase {
        do {
          try self.sessions.removeDownloads()
          DispatchQueue.main.async { self.busy = false }
        } catch {
          DispatchQueue.main.async {
            self.busy = false
            self.error = error.localizedDescription
          }
        }
      }
      transfer?.close()
      for c in old { if detach { c.disconnect() } else { c.close() } }
    }
  }

  var readingItem: String {
    path.reversed().compactMap { route -> String? in
      if case .reader(let id, _, _, _, _) = route { return id }
      return nil
    }.first ?? ""
  }

  // The playback clock also drives this check when the phone is locked.
  func pollAccess(_ c: MobileClient) {
    guard client === c, !busy, grant == nil, checkingClient == nil,
      !c.offline(),
      nextAccessCheck.map({ $0 <= .now }) ?? true else { return }
    checkingClient = c
    nextAccessCheck = .now + .seconds(30)
    let playing = audio.current
    let reading = readingItem
    DispatchQueue.global(qos: .utility).async {
      c.checkLibraryAccess(for: reading, playing: playing)
      DispatchQueue.main.async {
        guard self.client === c else { return }
        self.checkingClient = nil
        if c.closed() { self.logout("Your session ended. Sign in again.") }
        else if !self.recheckAccess(c) {
          self.waveChecks.send()
          // Files became one book. If something else is running now, the next
          // check tries again.
          if let shown = self.shelf?.CopiesRevision, shown != c.copiesRevision() { self.run { _ in } }
        }
      }
    }
  }

  // Never leave a previous page, car row or an in-flight image on screen
  // while a lost grant is being reconciled. The Go store owns pending places.
  @discardableResult func recheckAccess(_ c: MobileClient, force: Bool = false) -> Bool {
    guard client === c, !c.offline() else { return false }
    if checkingAccess { return true }
    guard force || c.accessChanged() else { return false }
    checkingAccess = true
    let transfer = upload
    transfer?.stop()
    upload = nil
    grant = nil
    toolOwner = nil
    audio.clear()
    path = []
    shelf = nil
    artRevision += 1
    pendingDecision = ""
    serial.async { transfer?.close() }
    refreshAccess()
    return true
  }

  func refreshAccess() {
    guard let c = client, checkingAccess else { return }
    busy = true
    error = ""
    serial.async {
      do {
        try c.closeTools()
        try c.reload()
        let next = try Self.listing(c)
        let outstanding = c.pendingDecision()
        DispatchQueue.main.async {
          guard self.client === c else { return }
          self.busy = false
          guard !c.accessChanged() else {
            self.error = self.retryNotice.isEmpty
              ? "Library access changed again. Refresh to continue." : self.retryNotice
            return
          }
          self.checkingAccess = false
          self.error = self.retryNotice
          self.retryNotice = ""
          self.blocked = false
          self.pendingDecision = outstanding
          self.install(next)
          self.syncAppearance()
        }
      } catch {
        DispatchQueue.main.async {
          guard self.client === c else { return }
          self.busy = false
          self.fail(c, error)
          if !self.retryNotice.isEmpty { self.error = self.retryNotice + " " + self.error }
        }
      }
    }
  }

  private func install(_ next: Shelf, reloaded: Bool = true) {
    if reloaded, let old = shelf,
       old.Download != next.Download || old.PrivateLibrariesV1 != next.PrivateLibrariesV1
       || old.Items.contains(where: { b in
         guard let item = next.book(b.ID) else { return true }
         return b.AudienceRevision != item.AudienceRevision || b.Visibility != item.Visibility
           || b.Library != item.Library
       }) {
      catalogGeneration += 1
      artRevision += 1
      // A directory title or a sheet may itself contain revoked metadata.
      if let start = path.firstIndex(where: { route in
        switch route {
        case .group, .reader, .sharing, .activity: return true
        case .detail(let id, let filters): return next.scoped(filters).book(id) == nil
        default: return false
        }
      }) { path.removeSubrange(start...) }
    }
    shelf = next
  }

  func fail(_ c: MobileClient, _ err: Error) {
    guard client === c else { return }
    if c.closed() {
      logout("Your session ended. Sign in again.")
    } else if checkingAccess || !recheckAccess(c) {
      error = err.localizedDescription
    }
  }

  func readPreferences() {
    guard let c = client else { return }
    serial.async {
      var error: NSError?
      let value = c.reading(&error)
      let pref = try? JSONDecoder().decode(ReadingSettings.self, from: Data(value.utf8))
      DispatchQueue.main.async {
        guard self.client === c else { return }
        if let pref {
          self.preferences = pref
          self.marker = pref.Highlight
        }
        if c.closed() { self.logout("Your session ended. Sign in again.") }
      }
    }
  }
  func changePreferences(_ follow: String, _ highlight: Bool) {
    guard let revision = preferences?.Revision else { return }
    run(
      reload: true, write: true, done: { self.readPreferences() },
      failed: { self.readPreferences() }
    ) { try $0.saveReading(revision, follow: follow, highlight: highlight) }
  }
  func reload() {
    run(
      reload: true, discard: blocked,
      done: {
        self.artRevision += 1
        self.waveChecks.send()
        self.appearance.refresh()
        self.readPreferences()
      }
    ) {
      try $0.closeTools()
      try $0.reload()
      $0.refreshPictures()
    }
  }
  // Keep the confirmation's original identity. Only our own drained observation
  // can advance the base between accepting the dialog and enqueuing the change.
  func progress(_ request: ProgressRequest) {
    let book = request.edition
    let mate = request.companion
    guard !busy, !blocked, grant == nil, samePair(book),
          let current = shelf?.book(book.id) else { return }
    let changed = NSError(domain: "Pagehound", code: 2, userInfo: [
      NSLocalizedDescriptionKey: "Progress changed. Review the saved places and try again."])
    guard current.Place.Revision == book.Place.Revision,
          shelf?.book(book.Pair)?.Place.Revision == mate?.Place.Revision,
          !request.both || (mate?.Pair == book.ID && mate?.audio != book.audio)
    else { error = changed.localizedDescription; return }
    let draining = !audio.current.isEmpty && (audio.current == book.id || audio.current == book.Pair)
    if draining {
      audio.pause()
      audio.clear()
      path.removeAll { $0 == .player }
    }
    // Legacy management replaces every playback timeline on reload. Preserve
    // the other recording's final receipt and resume it only if it still matches.
    let interrupted = !request.modern && audio.wantsPlay ? shelf?.book(audio.current)?.binding : nil
    run(reload: !request.modern, write: true, exclusive: request.modern, done: {
      if let interrupted, let current = self.shelf?.book(interrupted.item),
         current.binding == interrupted, !current.Place.Finished {
        self.listen(current, show: false)
      }
    }) { client in
      try Self.requireSavedProgress(client)
      let drained = try Self.listing(client)
      guard let target = drained.book(book.id), target.binding == book.binding,
            drained.book(book.Pair)?.binding == mate?.binding else { throw changed }
      let other = drained.book(book.Pair)
      guard target.compatibleProgress(with: other), target.supportsProgress(with: other) == request.modern,
            draining || (target.Place.Revision == book.Place.Revision &&
              other?.Place.Revision == mate?.Place.Revision) else { throw changed }
      if request.modern {
        try client.progress(book.id, action: request.action.rawValue, both: request.both,
          generation: book.Generation, pairRevision: book.PairRevision, base: target.Place.Revision,
          otherBase: other?.Place.Revision ?? 0, otherGeneration: mate?.Generation ?? "")
      } else {
        guard let legacy = request.action.legacy(paired: !book.Pair.isEmpty, both: request.both),
              !client.offline() else { throw changed }
        try client.manageScoped(legacy, id_: book.ID, value: "", extra: "", base: 0,
                                branch: "", scope: "")
      }
    }
  }
  func manage(
    _ action: String, _ id: String = "", _ value: String = "", _ extra: String = "",
    _ base: Int64 = 0, observed: Book? = nil, filters: Filters = Filters(),
    done: @escaping () -> Void = {}
  ) {
    let moving = ["return", "keep", "accept"].contains(action)
    if moving {
      guard let observed, observed.id == id, samePair(observed) else { return }
    }
    run(reload: moving, write: true, done: done) {
      try $0.manageScoped(action, id_: id, value: value, extra: extra, base: base,
                          branch: filters.branch, scope: filters.scope)
    }
  }
  func disconnect(_ scene: String) {
    guard scene == toolOwner else { return }
    toolOwner = nil
    // The owning task still receives the result after this window closes.
    if !savingUpload { finishTools() }
  }
  private func present(_ destination: ToolGrant?) {
    grant = destination
    if toolOwner == nil { finishTools() }
  }
  func tools(_ target: String, owner: String, filters: Filters? = nil) {
    guard !busy, !blocked, grant == nil, client != nil else { return }
    if target == "/upload" && !pendingDecision.isEmpty { return }
    toolOwner = owner
    if target == "/upload" {
      uploadOrigin = filters?.audience ?? libraryFilters
      files(target)
      return
    }
    var destination: ToolGrant?
    run(
      reload: true, write: true, done: { self.present(destination) },
      failed: { self.toolOwner = nil }
    ) {
      var e: NSError?
      let text = $0.openTools(target, error: &e)
      if let e { throw e }
      destination = try JSONDecoder().decode(ToolGrant.self, from: Data(text.utf8))
    }
  }
  func files(_ target: String) {
    guard !busy, !blocked, upload == nil else { return }
    let switching = grant != nil
    grant = nil
    run(
      reload: true, discard: switching,
      done: {
        self.present(ToolGrant(target: target, file: target))
      },
      failed: {
        self.toolOwner = nil
        if switching { self.blocked = true }
      }
    ) {
      if switching {
        try $0.closeTools()
        try $0.reload()
      }
      guard $0.fileTarget($0.server() + target) == target else {
        throw URLError(.noPermissionsToReadFile)
      }
    }
  }
  func finishTools(_ message: String = "", open item: String = "") {
    guard let target = grant?.target else { return }
    toolOwner = nil
    let transfer = upload
    upload = nil
    transfer?.stop()
    grant = nil
    run(
      reload: true, discard: true,
      done: {
        self.artRevision += 1
        self.appearance.refresh()
        self.readPreferences()
        self.error = self.pendingDecision.isEmpty ? message : ""
        if !item.isEmpty && self.shelf?.book(item) != nil { self.path.append(.detail(item)) }
      }, failed: { self.blocked = true }
    ) {
      transfer?.close()
      try $0.closeTools()
      try $0.reload()
      if target.hasPrefix("/covers/") || target.hasPrefix("/portraits/") {
        $0.refreshPictures()
      }
    }
  }
  func confirm(_ preview: SharingPreview, request: SharingRequest, failed: @escaping (String) -> Void) {
    guard let c = client, preview.mayConfirm, !offline, pendingDecision.isEmpty,
      path.last == .sharing(request) else { return }
    var confirmed = false
    run(
      reload: true, write: true,
      done: {
        if self.path.last == .sharing(request) { self.path.removeLast() }
        self.artRevision += 1
      }, reportFailure: { issue in
        // A successful deletion followed by a failed catalog read must never
        // leave the former edition or its preview available for reuse.
        if confirmed {
          self.recheckAccess(c, force: true)
        } else if !self.pendingDecision.isEmpty {
          self.error = ""
          if self.path.last == .sharing(request) { self.path.removeLast() }
        } else if self.path.last == .sharing(request), !self.blocked {
          self.error = ""
          failed(issue.localizedDescription)
        } else {
          self.fail(c, issue)
        }
      }
    ) {
      try Self.requireSavedProgress($0)
      try $0.confirmSharing(preview.DecisionID)
      confirmed = true
      try $0.reload()
    }
  }

  // Check on the serial queue, after pausing has submitted its last place.
  private static func requireSavedProgress(_ client: MobileClient) throws {
    guard client.canLeaveLibrary() else {
      throw NSError(domain: "Pagehound", code: 1, userInfo: [
        NSLocalizedDescriptionKey: "Progress could not be saved. Review before refreshing."])
    }
  }

  private struct UnconfirmedRetry: Error {
    let notice: String
  }

  func reconcileDecision(discard: Bool = false) {
    guard let owner = client, !offline, notices.showRetry, !busy, grant == nil else { return }
    retryFailed = false
    var item = ""
    var confirmed = false
    run(
      reload: true,
      done: {
        self.artRevision += 1
        if !item.isEmpty && self.shelf?.book(item) != nil { self.path.append(.detail(item)) }
      },
      failed: { if confirmed { self.recheckAccess(owner, force: true) } },
      reportFailure: { issue in
        if self.blocked || self.pendingDecision.isEmpty || discard || !owner.canLeaveLibrary() {
          self.fail(owner, issue)
        } else {
          self.retryFailed = true
        }
      }
    ) { c in
      try Self.requireSavedProgress(c)
      if discard {
        try c.discardDecision()
      } else {
        var issue: NSError?
        item = c.retryDecision(&issue)
        if let issue {
          // A server denial retires the retry and marks the catalog stale.
          // A local refusal keeps the original request for the next attempt.
          if !c.closed(), c.needsReload(), c.pendingDecision().isEmpty {
            throw UnconfirmedRetry(notice: issue.localizedDescription)
          }
          throw issue
        }
        confirmed = item.isEmpty
      }
      try c.reload()
    }
  }

  func poll(_ id: String, done: @escaping () -> Void = {}) { run(done: done) { try $0.poll(id) } }
  // Delayed scroll observations and confirmation dialogs can outlive the
  // shelf they came from. Reloads fence the serial queue with busy, but a
  // callback arriving *after* a reload must still match its original pair.
  func samePair(_ observed: Book) -> Bool {
    guard let current = shelf?.book(observed.id) else { return false }
    guard current.binding == observed.binding else {
      error = "The matching edition changed. Reopen the book and review your place."
      return false
    }
    return true
  }

  func edit(
    _ b: Book, _ kind: String, _ value: String = "", time: Double = 0,
    spine: Int = 0, paragraph: Int = 0, companion: Book? = nil, done: @escaping () -> Void = {}
  ) {
    let pairing = kind == "join" || kind == "separate"
    if pairing || ["analysis", "follow", "rating", "place", "bookmark"].contains(kind) {
      guard samePair(b) else { return }
    }
    if kind == "join" {
      guard let companion, companion.id == value, samePair(companion) else { return }
    }
    if kind == "analysis" {
      guard let shelf, let current = shelf.book(b.id), let mate = shelf.book(current.Pair),
        b.Analysis?.ID == current.Analysis?.ID, b.Analysis?.Revision == current.Analysis?.Revision,
        analysisActions(state: current.Analysis?.State, cause: current.Analysis?.Cause,
                        canAnalyze: shelf.Analyze, privatePair: current.personal || mate.personal,
                        canCancel: current.Analysis?.CanCancel)
          .contains(value) else { return }
    }
    run(
      reload: pairing, write: true, source: kind == "place" ? b.id : nil,
      reconcileOnFailure: kind == "analysis",
      done: {
        if kind == "place", self.unsaved[b.id] != nil, self.client?.failedPlace(b.id) == false {
          self.unsaved[b.id] = nil
        }
        done()
      },
      failed: {
        if kind == "place" && value != "consent" {
          self.unsaved[b.id] =
            b.audio
            ? "Unsaved time " + clock(time) : "Unsaved section \(spine+1), paragraph \(paragraph+1)"
        }
        done()
      }
    ) {
      if kind == "analysis" {
        try $0.analysisAction(b.id, action: value, jobID: b.Analysis?.ID ?? "",
                              revision: b.Analysis?.Revision ?? 0)
      } else if b.audio && kind == "place" {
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
    discard: Bool = false, exclusive: Bool = false, reconcileOnFailure: Bool = false,
    done: @escaping () -> Void = {}, failed: @escaping () -> Void = {},
    reportFailure: ((Error) -> Void)? = nil,
    _ action: @escaping (MobileClient) throws -> Void
  ) {
    // An exclusive operation already stopped the affected recording. A
    // different book can still reach a pause or natural end while we wait.
    let independent = source != nil && source == independentPlayback && !reload && !exclusive
    guard let c = client, !busy || independent, grant == nil, !blocked || discard else { return }
    if exclusive {
      independentPlayback = audio.wantsPlay ? audio.current : nil
    } else if reload {
      if !discard { audio.pause() }
      audio.clear()
      path.removeAll { $0 == .player }
    }
    if reload || exclusive { busy = true }
    serial.async {
      do {
        if reload && !discard && c.needsReload() {
          throw NSError(
            domain: "Pagehound", code: 1,
            userInfo: [
              NSLocalizedDescriptionKey: "Progress could not be saved. Review before refreshing."
            ])
        }
        try action(c)
        let next = try Self.listing(c)
        let outstanding = reload ? c.pendingDecision() : nil
        DispatchQueue.main.async {
          guard self.client === c else { return }
          if self.recheckAccess(c) { return }
          if let outstanding { self.pendingDecision = outstanding }
          let previous = self.shelf?.book(self.audio.current)
          self.install(next, reloaded: reload)
          if let previous, let b = next.book(self.audio.current), source == b.Pair,
            previous.Timeline != b.Timeline
          {
            self.audio.adopt(b, client: c)
          }
          if reload || exclusive {
            self.busy = false
            self.error = ""
          }
          if reload {
            self.blocked = false
            self.unsaved.removeAll()
          }
          done()
        }
      } catch let retry as UnconfirmedRetry {
        DispatchQueue.main.async {
          guard self.client === c else { return }
          self.retryNotice = retry.notice
          self.recheckAccess(c, force: true)
        }
      } catch {
        // A rejected cancellation can still have refreshed the job in Go.
        let reconcile = reload || exclusive || reconcileOnFailure
        let reconciled = reconcile && !c.needsReload() && !c.closed() ? try? Self.listing(c) : nil
        let outstanding = reload ? c.pendingDecision() : nil
        DispatchQueue.main.async {
          guard self.client === c else { return }
          if let outstanding { self.pendingDecision = outstanding }
          if self.recheckAccess(c) { return }
          if let reconciled { self.install(reconciled) }
          if reload || exclusive { self.busy = false }
          if c.needsReload() {
            self.blocked = true
            self.audio.pause()
          }
          failed()
          if let reportFailure, !c.closed() { reportFailure(error) }
          else { self.fail(c, error) }
        }
      }
    }
  }

  // A mode switch waits behind scroll and playhead receipts on the same
  // serial queue. Probe only this pair, never the last loaded recording.
  func switchMode(_ mode: BookMode, from active: BookMode?, ebook: Book, audiobook: Book,
                  choose: @escaping (ModeChoice) -> Void) {
    guard !busy, !blocked, grant == nil, samePair(ebook), samePair(audiobook),
          ebook.Pair == audiobook.ID, audiobook.Pair == ebook.ID else { return }
    let loaded = audio.current == audiobook.id
    let playingThis = loaded && audio.wantsPlay
    let listening = active == .listen || playingThis
    // In paused Read Along the reader may have scrolled to a new passage.
    // Drain that observation and apply the follow preference before resuming.
    if mode == .listen && playingThis {
      listen(audiobook)
      return
    }
    if loaded { audio.pause() }
    let origin = path
    var choices = 0
    run(exclusive: true, done: {
      guard self.path == origin, active != .listen || self.audio.current == audiobook.id,
            self.samePair(ebook), self.samePair(audiobook),
            let e = self.shelf?.book(ebook.id), let a = self.shelf?.book(audiobook.id) else { return }
      let preferText = !listening && (active == .read || active == .along ||
                                     e.Place.Updated >= a.Place.Updated)
      let request = ModeChoice(ebook: e, audiobook: a, mode: mode, choices: choices)
      let decision = Handoff.resolve(to: mode, follow: e.Follow, choices: choices,
                                     hasText: e.Place.started, hasAudio: a.resumeTime > 0,
                                     preferText: preferText, opening: active == nil && !listening)
      if decision == .choose { choose(request) }
      else { self.openMode(request, using: decision, prompted: false) }
    }) { client in
      try Self.requireSavedProgress(client)
      if mode == .along && !client.canFollow(ebook.id) {
        throw NSError(domain: "Pagehound", code: 3, userInfo: [
          NSLocalizedDescriptionKey: "Check Read Along settings for this book."])
      }
      choices = client.alongChoices(ebook.id)
    }
  }

  func openMode(_ request: ModeChoice, using decision: Handoff, prompted: Bool = true) {
    let e = request.ebook, a = request.audiobook
    let changed = "The saved places changed. Choose a mode again."
    guard !busy, !blocked, grant == nil, request.matches(shelf),
          audio.current != a.ID || !audio.wantsPlay
    else { error = changed; return }
    if request.mode == .along {
      guard client?.canFollow(e.ID) == true else {
        error = "Check Read Along settings for this book."
        return
      }
      guard decision.canStartAlong(choices: request.choices, hasText: e.Place.started,
                                   hasAudio: a.resumeTime > 0, tied: e.Tied && a.Tied, offline: offline)
      else {
        error = "There’s no matching passage here. Try another position."
        return
      }
    }
    let origin = path
    let open = {
      guard self.path == origin, self.samePair(e), self.samePair(a),
            let book = self.shelf?.book(e.ID), let recording = self.shelf?.book(a.ID) else { return }
      switch request.mode {
      case .read: self.read(book)
      case .listen: self.listen(recording)
      case .along:
        guard self.client?.canFollow(book.ID) == true else { return }
        self.listen(recording, show: false)
        self.read(book, along: true)
      }
    }
    if decision == .saved && !prompted {
      open()
    } else if decision != .choose {
      let move = decision != .saved
      let source = decision == .fromText ? e.ID : a.ID
      run(write: move, source: move ? source : nil, exclusive: true, done: open) { client in
        // A remote seek can be awaiting its receipt when the prompt is tapped.
        // Compare on the same serial queue that applies those receipts.
        try Self.requireSavedProgress(client)
        guard request.matches(try Self.listing(client)) else {
          throw NSError(domain: "Pagehound", code: 3, userInfo: [NSLocalizedDescriptionKey: changed])
        }
        if move { try client.start(along: e.ID, fromText: decision == .fromText) }
      }
    }
  }
  private func display(_ route: Route) {
    switch path.last {
    case .player, .reader: path[path.count - 1] = route
    default: path.append(route)
    }
  }
  func listen(_ b: Book, at: Double? = nil, show: Bool = true) {
    guard !blocked, !busy, grant == nil, b.ready, let c = client, !recheckAccess(c),
      let current = shelf?.book(b.ID), current.Generation == b.Generation else { return }
    noteUse()
    audio.start(current, client: c, at: at)
    if show { display(.player) }
  }
  func read(_ b: Book, at mark: Mark? = nil, along: Bool = false) {
    guard !busy, !blocked, grant == nil, b.ready else { return }
    noteUse()
    if !along && audio.current == b.Pair { audio.pause() }
    let restart = b.Place.Finished && b.Place.Manual != true
    let s = mark?.Spine ?? (restart ? 0 : b.Place.Spine ?? 0)
    let p = mark?.Paragraph ?? (restart ? 0 : b.Place.Paragraph)
    display(.reader(b.id, s, p, mark != nil, along))
  }
}

func clock(_ seconds: Double) -> String {
  let n = Int(max(0, seconds.isFinite ? seconds : 0))
  return n >= 3600
    ? String(format: "%d:%02d:%02d", n / 3600, n / 60 % 60, n % 60)
    : String(format: "%d:%02d", n / 60, n % 60)
}

// Give the last pending interaction time to finish when the phone locks.
@MainActor final class ActivityLifetime {
  private var token = UIBackgroundTaskIdentifier.invalid
  init() {
    token = UIApplication.shared.beginBackgroundTask(withName: "Pagehound activity") { [weak self] in
      self?.finish()
    }
  }
  func finish() {
    guard token != .invalid else { return }
    UIApplication.shared.endBackgroundTask(token)
    token = .invalid
  }
}
