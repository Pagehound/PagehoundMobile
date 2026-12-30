import Foundation

// Scope is a projection of the signed-in catalog. Keep it when following a
// directory, without carrying that directory's sort order into a book.
struct Filters: Hashable, Decodable {
  var query = "", format = "", status = "", order = "", branch = "", scope = ""
  var scoped: Bool { !branch.isEmpty || !scope.isEmpty }
  var refined: Bool { !format.isEmpty || !status.isEmpty }
  var applied: Bool { scoped || refined || !order.isEmpty }
  var showsHomeShelves: Bool { query.isEmpty && !applied }
  var audience: Filters { Filters(branch: branch, scope: scope) }
  mutating func clearRefinements() {
    format = ""
    status = ""
  }

  func resultCount(_ count: Int, kind: String, libraryName: String?) -> String {
    let noun = count == 1 && kind != "Series" ? String(kind.lowercased().dropLast()) : kind.lowercased()
    if !branch.isEmpty, let libraryName, !libraryName.isEmpty {
      return "\(count) \(noun) in \(libraryName)"
    }
    switch scope {
    case "private": return kind == "Books" ? "\(count) private \(noun)" : "\(count) \(noun) in Private"
    case "shared": return kind == "Books" ? "\(count) shared \(noun)" : "\(count) \(noun) in Shared"
    default: return "\(count) \(noun)"
    }
  }

  mutating func selectScope(_ value: String) {
    if scope != value { branch = "" }
    scope = value
  }

  func includes(_ visibility: String?, library: String) -> Bool {
    (scope.isEmpty || scope == visibility || (scope == "shared" && (visibility ?? "").isEmpty))
      && (branch.isEmpty || branch == library)
  }
}

// A delayed reader callback must still describe the same two editions.
// A move between libraries alone does not change the reader's pairing.
struct EditionBinding: Hashable {
  let item, generation, companion, companionGeneration: String
  let revision: Int64
}

// Everything a decision to move a saved place depends on.
struct HandoffPlace: Equatable {
  let edition: EditionBinding
  let revision: Int64
  let follow, map: String
}

struct HandoffReview {
  let text, audio: HandoffPlace

  func matches(text currentText: HandoffPlace?, audio currentAudio: HandoffPlace?) -> Bool {
    text == currentText && audio == currentAudio
  }
}

func playbackStart(seconds: Double, duration: Double) -> Double {
  if seconds >= duration || (duration > 15 && duration - seconds <= 10) { return 0 }
  return seconds
}

enum BookMode: String {
  case read = "Read", listen = "Listen", along = "Read Along"
}

enum ProgressAction: String {
  case finish, unfinished, reset
  func label(both: Bool) -> String {
    switch self {
    case .finish: return both ? "Mark both editions finished" : "Mark finished"
    case .unfinished: return both ? "Mark both editions unfinished" : "Mark unfinished"
    case .reset: return both ? "Reset both editions" : "Reset progress"
    }
  }

  func legacy(paired: Bool, both: Bool) -> String? {
    if both { return paired && self != .unfinished ? rawValue + "Both" : nil }
    return paired && self == .reset ? nil : rawValue
  }
}

// AlongChoices verifies both directions against the actual edition files.
// Never move a place just because a pair has a map.
enum Handoff: Equatable {
  case saved, fromText, fromAudio, choose

  // A timing map alone says nothing about the current passage. A saved
  // pair needs no move if already tied, both at the start, or verified at
  // the same paragraph (4). Offline playback uses the downloaded timing.
  func canStartAlong(choices: Int, hasText: Bool, hasAudio: Bool, tied: Bool, offline: Bool) -> Bool {
    offline || tied || (!hasText && !hasAudio) || choices == 4 || self != .saved
  }

  static func resolve(to mode: BookMode, follow: String, choices: Int,
                      hasText: Bool, hasAudio: Bool, preferText: Bool,
                      opening: Bool = false) -> Handoff {
    guard follow == "ask" || follow == "together" else { return .saved }
    let text = hasText && choices & 1 != 0 && mode != .read
    let audio = hasAudio && choices & 2 != 0 && mode != .listen
    guard text || audio else { return .saved }
    // Require a cue at the active place, or the newest place when opening
    // from the shelf. Never replace it with the older edition's passage.
    if mode == .along && (preferText ? hasText && !text : hasAudio && !audio) {
      return .saved
    }
    // Read or Listen can always keep its own place. Read Along can only
    // offer two starting points if both directions have verified cues.
    if hasText && hasAudio && follow == "ask" && (mode != .along || text && audio) {
      return .choose
    }
    if opening && hasText && hasAudio &&
      (mode == .read && preferText || mode == .listen && !preferText) { return .saved }
    if mode == .along {
      return text && (preferText || !audio) ? .fromText : .fromAudio
    }
    return text ? .fromText : .fromAudio
  }
}

struct DownloadComparison: Decodable, Identifiable {
  let ID, Title, Device, Server, Review: String
  let Changed, Uncertain, Later, PairChanged, AudienceChanged: Bool
  let Unavailable, Held, Both: Bool?
  let ProgressAction: String?
  var id: String { self.ID }
  var progressLabel: String? {
    guard let action = ProgressAction else { return nil }
    return progressLabelFor(action, both: Both == true)
  }
  var localAction: String? {
    guard Unavailable != true, Held != true, !PairChanged else { return nil }
    return Uncertain ? "retry" : "device"
  }
}

private func progressLabelFor(_ name: String, both: Bool) -> String? {
  ProgressAction(rawValue: name)?.label(both: both)
}

func analysisActions(state: String?, cause: String?, canAnalyze: Bool, privatePair: Bool,
                     canCancel: Bool? = nil) -> [String] {
  guard canAnalyze || !privatePair else { return [] }
  let actions: [String]
  switch state {
  case nil, "canceled": actions = ["start"]
  case "running", "queued": actions = ["pause", "cancel"]
  case "paused": actions = ["resume", "cancel"]
  case "requested": actions = ["approve", "cancel"]
  case "failed": actions = cause == "mismatch" ? ["again"] : ["retry", "again"]
  case "complete": actions = ["again"]
  default: actions = []
  }
  return actions.filter {
    if $0 == "cancel" { return canCancel ?? canAnalyze }
    return canAnalyze || (!privatePair && ($0 == "start" || $0 == "again"))
  }
}

func analysisStatus(_ state: String, cause: String?) -> String {
  switch state {
  case "requested": return "Awaiting approval"
  case "queued": return "Waiting to start"
  case "running": return "Matching narration"
  case "paused": return "Paused"
  case "complete": return "Ready"
  case "failed": return cause == "mismatch" ? "Edition mismatch" : "Needs attention"
  case "canceled": return "Canceled"
  case "stopping": return "Canceling"
  default: return "Needs attention"
  }
}

struct Destination: Decodable, Identifiable, Equatable {
  let ID, Name, Visibility: String
  var id: String { self.ID }
  var personal: Bool { Visibility == "private" }
  var openEditionLabel: String { personal ? "Open private edition" : "Open shared edition" }
  var audienceHint: String? {
    personal ? nil : "Everyone in \(Name) can open this book."
  }
}

// A confirmation can publish immediately after review. Lock Cancel before
// starting the worker so it cannot race the transition to CommitDecision.
enum UploadOperation {
  case transfer, change, confirm, choice(String)

  var saving: Bool {
    switch self {
    case .transfer, .change: return false
    case .confirm, .choice: return true
    }
  }
}

struct UploadChoices: Decodable {
  let Enabled, DefaultPrivate: Bool
  let UsedBytes: Int64
  let QuotaBytes: Int64?
  let Destinations: [Destination]?

  var available: [Destination] {
    (Destinations ?? []).filter { !$0.ID.isEmpty && ($0.Visibility == "shared" || $0.personal) }
  }
  var shared: [Destination] { available.filter { !$0.personal } }
  var personal: Destination? { available.first(where: \.personal) }

  func canUpload(from filters: Filters) -> Bool {
    if filters.scope == "private" { return personal != nil }
    if !filters.branch.isEmpty { return shared.contains { $0.id == filters.branch } }
    return filters.scope == "shared" ? !shared.isEmpty : !available.isEmpty
  }

  // Only for the start of a new draft. Never run this after losing access.
  func initial(_ filters: Filters) -> String {
    if filters.scope == "private" { return personal?.id ?? "" }
    if !filters.branch.isEmpty {
      return shared.first { $0.id == filters.branch }?.id ?? ""
    }
    if DefaultPrivate { return personal?.id ?? "" }
    if shared.count == 1 { return shared[0].id }
    return shared.isEmpty ? personal?.id ?? "" : ""
  }

  var usage: String? {
    guard let QuotaBytes else { return nil }
    func bytes(_ value: Int64) -> String {
      ByteCountFormatter.string(fromByteCount: value, countStyle: .file)
    }
    return "\(bytes(UsedBytes)) of \(bytes(QuotaBytes)) used in Private"
  }
}

struct UploadMatch: Decodable {
  let Library, Name, Kind, Title, Author, Item: String
  let Duplicate: Bool
  var format: String { Kind == "audio" ? "audiobook" : "ebook" }
  var heading: String {
    Duplicate ? "\(Name) already has this \(format)" : "\(Name) has the \(format)"
  }
  var alternativeLabel: String { Duplicate ? "Open shared edition" : "Share with \(Name)" }

  // A readable duplicate can be opened even when the reader cannot
  // contribute to the matched library. Only sharing needs that permission.
  func alternative(in shared: [Destination]) -> String? {
    if Duplicate { return "open_shared" }
    return shared.contains { $0.ID == Library && $0.Visibility == "shared" } ? "share" : nil
  }
}

struct FileReview: Decodable {
  let Title, Author: String
  let Files, Colors: [String]?
  let Restoring: Bool
  let DecisionID, Library: String?
  let Match, Existing: UploadMatch?

  var format: String? {
    guard let first = Files?.first else { return nil }
    switch (first as NSString).pathExtension.lowercased() {
    case "epub": return "ebook"
    case "mp3", "m4b", "m4a": return "audiobook"
    default: return nil
    }
  }

  // A rejected change can leave an older preview and no selection. Only
  // suppress the picker for an exact copy at the current destination.
  func duplicate(at destination: Destination?) -> UploadMatch? {
    guard let destination, Library == destination.id, let Existing, Existing.Duplicate,
          Existing.Library == destination.id, !Existing.Item.isEmpty else { return nil }
    return Existing
  }

  enum Step: Equatable {
    case review, match, publish(String)
  }

  // Derive automatic publication only from a freshly reviewed, explicitly
  // submitted destination. A match can never choose a shared action here.
  func step(for destination: Destination, previous: FileReview, shared: [Destination] = []) -> Step {
    guard Library == destination.id, previous.Library == destination.id,
      !(DecisionID ?? "").isEmpty, Existing == nil,
      Restoring == previous.Restoring,
      !Restoring || (Title == previous.Title && Author == previous.Author)
    else { return .review }
    if let Match {
      guard destination.personal else { return .review }
      if Match.alternative(in: shared) != nil { return .match }
    }
    return .publish(destination.personal ? "keep_private" : "publish")
  }
}

enum SharingAction: String, Hashable, Decodable {
  case share, withdraw, moveBack = "move_back", deletePrivate = "delete_private"

  var label: String {
    switch self {
    case .share: return "Share"
    case .withdraw: return "Withdraw from shared library"
    case .moveBack: return "Move back to Private"
    case .deletePrivate: return "Delete from Private"
    }
  }
  var destructive: Bool { self == .withdraw || self == .deletePrivate }
}

struct SharingRequest: Hashable {
  let action: SharingAction
  var item = ""
  var series = ""
  var canWithdraw = false
  var seriesName = ""
}

struct SharingPreview: Decodable {
  struct Edition: Decodable, Identifiable {
    let Item, Kind, Title, Author, Status: String
    let Existing: String?
    let Details: [String]?
    let Bytes, AudienceRevision: Int64
    var id: String { Item }
  }
  let DecisionID, Library, Name, Message: String
  let Action: SharingAction
  let CanConfirm: Bool
  let Editions: [Edition]

  func matches(_ request: SharingRequest, destination: String) -> Bool {
    guard !DecisionID.isEmpty, Action == request.action, !Library.isEmpty, !Name.isEmpty,
      Action != .share || Library == destination else { return false }
    if !request.series.isEmpty { return Action == .share && request.item.isEmpty }
    return Editions.count == 1 && Editions[0].Item == request.item
  }
  var mayConfirm: Bool {
    CanConfirm && Editions.contains { $0.Status == "ready" }
      && Editions.allSatisfy { ["ready", "missing", "duplicate"].contains($0.Status) }
  }
  var confirmation: String {
    switch Action {
    case .share: return "Share with \(Name)"
    case .withdraw: return "Withdraw from \(Name)"
    case .deletePrivate, .moveBack: return Action.label
    }
  }
}

// A pending publication is independent of a failed place save. Resolve
// the place first, before a retry can replace its catalog.
struct LibraryNotices {
  let message: String
  let showRetry: Bool

  init(error: String, place: String, blocked: Bool, pending: Bool, readingOrPlaying: Bool) {
    message = [error, place].filter { !$0.isEmpty }.joined(separator: " ")
    showRetry = pending && !readingOrPlaying && !blocked && place.isEmpty
  }
}
