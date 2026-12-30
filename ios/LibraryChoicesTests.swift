import Foundation
import XCTest

// Exercises the exact Go bridge payloads with synthetic libraries. No server,
// credentials, files or persistent settings are required.
final class LibraryChoicesTests: XCTestCase {
  private let home = Destination(ID: "one", Name: "Household", Visibility: "shared")
  private let club = Destination(ID: "two", Name: "Book club", Visibility: "shared")
  private let mine = Destination(ID: "mine", Name: "Private", Visibility: "private")

  private func options(_ destinations: [Destination], preferPrivate: Bool = false) -> UploadChoices {
    UploadChoices(Enabled: true, DefaultPrivate: preferPrivate, UsedBytes: 32,
                  QuotaBytes: nil, Destinations: destinations)
  }

  func testHomeShelvesDoNotReplaceFilters() {
    XCTAssertTrue(Filters().showsHomeShelves)
    for filters in [Filters(query: "River"), Filters(format: "missing_audio"),
                    Filters(status: "finished"), Filters(order: "title"),
                    Filters(branch: home.id), Filters(scope: "private")] {
      XCTAssertFalse(filters.showsHomeShelves)
    }
  }

  func testClearingFiltersPreservesDirectorySearchAudienceAndSort() {
    var filters = Filters(query: "Bracken", format: "audio", status: "finished",
                          order: "added", branch: home.id, scope: "shared")
    XCTAssertTrue(filters.refined)
    filters.clearRefinements()
    XCTAssertFalse(filters.refined)
    XCTAssertEqual(filters, Filters(query: "Bracken", order: "added", branch: home.id, scope: "shared"))
    XCTAssertFalse(filters.showsHomeShelves)
    XCTAssertTrue(options([home, mine]).canUpload(from: filters))
    XCTAssertFalse(options([club, mine]).canUpload(from: filters))
    XCTAssertFalse(options([mine]).canUpload(from: Filters(scope: "shared")))
    XCTAssertFalse(options([home]).canUpload(from: Filters(scope: "private")))
  }

  func testPlaybackResumesManualPlaceAndReplaysNaturalEnd() {
    XCTAssertEqual(playbackStart(seconds: 120, duration: 120), 0)
    XCTAssertEqual(playbackStart(seconds: 109.999, duration: 120), 109.999)
    XCTAssertEqual(playbackStart(seconds: 110, duration: 120), 0)
    XCTAssertEqual(playbackStart(seconds: 119.75, duration: 120), 0)
    XCTAssertEqual(playbackStart(seconds: 14, duration: 15), 14)
    XCTAssertEqual(playbackStart(seconds: 15, duration: 15), 0)
  }

  func testLegacyCommandsNeverBroadenAReset() {
    XCTAssertEqual(ProgressAction.reset.legacy(paired: false, both: false), "reset")
    XCTAssertNil(ProgressAction.reset.legacy(paired: true, both: false))
    XCTAssertNil(ProgressAction.reset.legacy(paired: false, both: true))
    XCTAssertEqual(ProgressAction.reset.legacy(paired: true, both: true), "resetBoth")
    XCTAssertEqual(ProgressAction.finish.legacy(paired: true, both: true), "finishBoth")
    XCTAssertNil(ProgressAction.unfinished.legacy(paired: true, both: true))
  }

  func testSeekReceiptBeforePromptConfirmationInvalidatesTheMove() {
    let book = EditionBinding(item: "e", generation: "1", companion: "a", companionGeneration: "2", revision: 3)
    let recording = EditionBinding(item: "a", generation: "2", companion: "e", companionGeneration: "1", revision: 3)
    let text = HandoffPlace(edition: book, revision: 4, follow: "ask", map: "one")
    let audio = HandoffPlace(edition: recording, revision: 5, follow: "ask", map: "one")
    let prompt = HandoffReview(text: text, audio: audio)
    let receipts = DispatchQueue(label: "test.receipts")
    let receipt = DispatchSemaphore(value: 0)
    final class State: @unchecked Sendable { var audio: HandoffPlace? }
    let state = State()
    state.audio = audio
    receipts.async {
      receipt.wait()
      state.audio = HandoffPlace(edition: recording, revision: 6, follow: "ask", map: "one")
    }
    XCTAssertTrue(prompt.matches(text: text, audio: audio))
    let checked = expectation(description: "The choice waits for the seek")
    receipts.async {
      XCTAssertFalse(prompt.matches(text: text, audio: state.audio))
      checked.fulfill()
    }
    receipt.signal()
    wait(for: [checked], timeout: 2)
    XCTAssertFalse(prompt.matches(text: HandoffPlace(edition: book, revision: 4, follow: "apart", map: "one"), audio: audio))
    XCTAssertFalse(prompt.matches(text: text, audio: HandoffPlace(edition: recording, revision: 5, follow: "ask", map: "two")))
    XCTAssertFalse(prompt.matches(text: nil, audio: audio))
  }

  func testHandoffsAskOnlyBetweenDistinctVerifiedPlaces() {
    func resolve(_ target: BookMode, _ follow: String, _ mask: Int, text: Bool = true,
                 audio: Bool = true, preferText: Bool = false) -> Handoff {
      Handoff.resolve(to: target, follow: follow, choices: mask, hasText: text, hasAudio: audio,
                      preferText: preferText)
    }
    for mode: BookMode in [.read, .listen, .along] {
      XCTAssertEqual(resolve(mode, "apart", 3), .saved)
      XCTAssertEqual(resolve(mode, "ask", 0), .saved)
      XCTAssertEqual(resolve(mode, "ask", 4), .saved)
      XCTAssertEqual(resolve(mode, "together", 0), .saved)
      XCTAssertEqual(resolve(mode, "ask", 3), .choose)
    }
    XCTAssertEqual(resolve(.read, "ask", 1), .saved)
    XCTAssertEqual(resolve(.listen, "ask", 2), .saved)
    XCTAssertEqual(resolve(.read, "ask", 2, text: false), .fromAudio)
    XCTAssertEqual(resolve(.listen, "ask", 1, audio: false), .fromText)
    XCTAssertEqual(resolve(.along, "ask", 2, text: false), .fromAudio)
    XCTAssertEqual(resolve(.along, "ask", 1, audio: false), .fromText)
    XCTAssertEqual(resolve(.read, "together", 3), .fromAudio)
    XCTAssertEqual(resolve(.listen, "together", 3), .fromText)
    XCTAssertEqual(resolve(.along, "together", 3, preferText: true), .fromText)
    XCTAssertEqual(resolve(.along, "together", 3), .fromAudio)
    XCTAssertEqual(resolve(.along, "together", 1), .saved)
    XCTAssertEqual(Handoff.resolve(to: .read, follow: "together", choices: 3, hasText: true,
                                   hasAudio: true, preferText: true, opening: true), .saved)
    XCTAssertEqual(Handoff.resolve(to: .listen, follow: "together", choices: 3, hasText: true,
                                   hasAudio: true, preferText: false, opening: true), .saved)
  }

  func testReadAlongNeedsAVerifiedPassageForSavedPlaces() {
    func canStart(_ move: Handoff = .saved, choices: Int = 0, text: Bool = true,
                  audio: Bool = true, tied: Bool = false, offline: Bool = false) -> Bool {
      move.canStartAlong(choices: choices, hasText: text, hasAudio: audio, tied: tied, offline: offline)
    }
    XCTAssertFalse(canStart())
    XCTAssertFalse(canStart(text: false))
    XCTAssertFalse(canStart(audio: false))
    XCTAssertFalse(canStart(choices: 1))
    XCTAssertFalse(canStart(choices: 2))
    XCTAssertTrue(canStart(text: false, audio: false))
    XCTAssertTrue(canStart(tied: true))
    XCTAssertTrue(canStart(offline: true))
    XCTAssertTrue(canStart(choices: 4))
    XCTAssertTrue(canStart(.choose, choices: 3))
    XCTAssertTrue(canStart(.fromAudio, choices: 2))
    XCTAssertTrue(canStart(.fromText, choices: 1))
  }

  func testReadAlongCannotSubstituteAnOlderPassageForAnUnmatchedCurrentOne() {
    for follow in ["ask", "together"] {
      for reading in [true, false] {
        let choices = reading ? 2 : 1
        let move = Handoff.resolve(to: .along, follow: follow, choices: choices,
                                   hasText: true, hasAudio: true, preferText: reading)
        XCTAssertEqual(move, .saved)
        XCTAssertFalse(move.canStartAlong(choices: choices, hasText: true, hasAudio: true,
                                          tied: false, offline: false))
      }
    }
    XCTAssertEqual(Handoff.resolve(to: .along, follow: "together", choices: 1,
                                   hasText: true, hasAudio: true, preferText: false, opening: true),
                   .saved)
  }

  func testAskMeOffersTwoRealChoicesOrUsesTheOnlyVerifiedSource() {
    for reading in [true, false] {
      let direction = reading ? 1 : 2
      let move = Handoff.resolve(to: .along, follow: "ask", choices: direction,
                                 hasText: true, hasAudio: true, preferText: reading)
      XCTAssertEqual(move, reading ? .fromText : .fromAudio)
      let opening = Handoff.resolve(to: .along, follow: "ask", choices: direction,
                                    hasText: true, hasAudio: true, preferText: reading, opening: true)
      XCTAssertEqual(opening, move)
      let older = Handoff.resolve(to: .along, follow: "ask", choices: direction,
                                  hasText: true, hasAudio: true, preferText: !reading, opening: true)
      XCTAssertEqual(older, .saved)
    }
    XCTAssertEqual(Handoff.resolve(to: .read, follow: "ask", choices: 2,
                                   hasText: true, hasAudio: true, preferText: false), .choose)
    let moves: [(String, Handoff)] = [("ask", .choose), ("together", .fromText), ("apart", .saved)]
    for (follow, expected) in moves {
      XCTAssertEqual(Handoff.resolve(to: .listen, follow: follow, choices: 1,
                                     hasText: true, hasAudio: true, preferText: true), expected)
    }
  }

  func testScopeInResultCounts() {
    let personal = Filters(scope: "private")
    let shared = Filters(scope: "shared")
    let household = Filters(branch: home.id, scope: "shared")
    XCTAssertEqual(personal.resultCount(1, kind: "Books", libraryName: nil), "1 private book")
    XCTAssertEqual(shared.resultCount(2, kind: "Books", libraryName: nil), "2 shared books")
    XCTAssertEqual(household.resultCount(12, kind: "Books", libraryName: home.Name),
                   "12 books in Household")
    XCTAssertEqual(personal.resultCount(1, kind: "Series", libraryName: nil), "1 series in Private")
    XCTAssertEqual(shared.resultCount(1, kind: "Authors", libraryName: nil), "1 author in Shared")
    XCTAssertEqual(Filters().resultCount(1, kind: "Books", libraryName: nil), "1 book")
  }

  func testUnlimitedStorageOmitsUsage() throws {
    XCTAssertNil(options([home, mine]).usage)
    let capped = UploadChoices(Enabled: true, DefaultPrivate: false, UsedBytes: 512,
                               QuotaBytes: 1024, Destinations: [mine])
    let usage = try XCTUnwrap(capped.usage)
    XCTAssertTrue(usage.hasSuffix("used in Private"))
    XCTAssertTrue(usage.contains(" of "))
  }

  func testDuplicateActionsAndDraftFormats() {
    XCTAssertEqual(mine.openEditionLabel, "Open private edition")
    XCTAssertEqual(home.openEditionLabel, "Open shared edition")
    func format(_ name: String) -> String? {
      FileReview(Title: "River", Author: "A", Files: [name], Colors: nil, Restoring: false,
                 DecisionID: nil, Library: nil, Match: nil, Existing: nil).format
    }
    XCTAssertEqual(format("River.EPUB"), "ebook")
    for ext in ["MP3", "m4b", "m4a"] { XCTAssertEqual(format("1." + ext), "audiobook") }
    XCTAssertNil(format("River"))
  }

  func testCancelOnlyDuringTransferOrDestinationChange() {
    XCTAssertFalse(UploadOperation.transfer.saving)
    XCTAssertFalse(UploadOperation.change.saving)
    XCTAssertTrue(UploadOperation.confirm.saving)
    for action in ["share", "keep_private", "open_shared"] {
      XCTAssertTrue(UploadOperation.choice(action).saving)
    }
  }

  func testUploadAudienceAndMatchPrompts() {
    XCTAssertNil(mine.audienceHint)
    XCTAssertEqual(home.audienceHint, "Everyone in Household can open this book.")
    for (kind, existing) in [("audio", "audiobook"), ("epub", "ebook")] {
      func match(_ identical: Bool) -> UploadMatch {
        UploadMatch(Library: home.id, Name: home.Name, Kind: kind, Title: "River", Author: "A",
                    Item: "available", Duplicate: identical)
      }
      XCTAssertEqual(match(false).heading, "Household has the \(existing)")
      XCTAssertEqual(match(false).alternativeLabel, "Share with Household")
      XCTAssertEqual(match(true).heading, "Household already has this \(existing)")
      XCTAssertEqual(match(true).alternativeLabel, "Open shared edition")
    }
  }

  func testScopeSwitchResetsBranchButPreservesSearch() {
    var filters = Filters(query: "River", format: "missing_epub", branch: home.id)
    filters.selectScope("private")
    XCTAssertTrue(filters.applied)
    XCTAssertEqual(filters.branch, "")
    XCTAssertEqual(filters.query, "River")
    XCTAssertEqual(filters.format, "missing_epub")
    XCTAssertEqual(filters.audience, Filters(scope: "private"))
    XCTAssertTrue(filters.includes("private", library: mine.id))
    XCTAssertFalse(filters.includes("shared", library: home.id))
    XCTAssertFalse(filters.includes(nil, library: home.id))
    filters.selectScope("shared")
    XCTAssertTrue(filters.includes(nil, library: home.id))
    XCTAssertFalse(filters.includes("private", library: mine.id))
    filters.branch = club.id
    XCTAssertFalse(filters.includes("shared", library: home.id))
  }

  func testDestinationSelectionIsPerDraft() {
    XCTAssertEqual(options([club, home, mine]).initial(Filters()), "")
    XCTAssertEqual(options([home, club, mine]).initial(Filters()), "")
    XCTAssertEqual(options([home, club, mine]).initial(Filters(branch: club.id)), club.id)
    XCTAssertEqual(options([home, mine]).initial(Filters()), home.id)
    XCTAssertEqual(options([mine]).initial(Filters()), mine.id)
    XCTAssertEqual(options([home, mine], preferPrivate: true).initial(Filters()), mine.id)
    XCTAssertEqual(options([home, mine]).initial(Filters(scope: "private")), mine.id)
    XCTAssertEqual(options([home]).initial(Filters(scope: "private")), "")
    XCTAssertEqual(options([home], preferPrivate: true).initial(Filters()), "")
    XCTAssertTrue(options([mine]).shared.isEmpty)
    XCTAssertTrue(options([]).available.isEmpty)
  }

  func testRevokedBranchCannotChooseAnotherLibrary() {
    let removed = Filters(branch: club.id)
    XCTAssertEqual(options([home]).initial(removed), "")
    XCTAssertEqual(options([mine]).initial(removed), "")
    XCTAssertEqual(options([home, mine], preferPrivate: true).initial(removed), "")
    let initial = review()
    let switched = review(home.id)
    XCTAssertEqual(switched.step(for: home, previous: initial), .review)
    XCTAssertEqual(initial.step(for: mine, previous: switched), .review)
  }

  func testOptionsAndLegacyReviewDecoding() throws {
    let payload = """
      {"Enabled":true,"DefaultPrivate":true,"UsedBytes":849,"QuotaBytes":12345678900,
       "Destinations":[{"ID":"mine","Name":"Private","Visibility":"private"}]}
      """
    let allowed = try JSONDecoder().decode(UploadChoices.self, from: Data(payload.utf8))
    XCTAssertEqual(allowed.personal, mine)
    XCTAssertEqual(allowed.QuotaBytes, 12_345_678_900)
    let old = #"{"Title":"River","Author":"A","Restoring":false,"Files":["1.mp3","2.mp3"]}"#
    let review = try JSONDecoder().decode(FileReview.self, from: Data(old.utf8))
    XCTAssertEqual(review.Files, ["1.mp3", "2.mp3"])
    XCTAssertNil(review.Library)
    XCTAssertNil(review.DecisionID)
    XCTAssertEqual(review.step(for: home, previous: review), .review)
  }

  private func review(_ id: String = "mine", restoring: Bool = false,
                      match: UploadMatch? = nil, existing: UploadMatch? = nil) -> FileReview {
    FileReview(Title: "River", Author: "A", Files: ["book.epub"], Colors: nil,
               Restoring: restoring, DecisionID: "decision", Library: id,
               Match: match, Existing: existing)
  }

  func testRejectedDestinationChangeKeepsThePickerAvailable() {
    let exact = UploadMatch(Library: home.id, Name: home.Name, Kind: "epub", Title: "River",
                            Author: "A", Item: "existing", Duplicate: true)
    let draft = review(home.id, existing: exact)
    XCTAssertEqual(draft.duplicate(at: home)?.Item, exact.Item)
    XCTAssertNil(draft.duplicate(at: nil))
    XCTAssertNil(draft.duplicate(at: mine))
    XCTAssertNil(review(mine.id, existing: exact).duplicate(at: home))
    XCTAssertEqual(options([home], preferPrivate: true).initial(Filters()), "")
  }

  func testConfirmationBindsDestinationAndRestoration() {
    let initial = review()
    XCTAssertEqual(initial.step(for: mine, previous: initial), .publish("keep_private"))
    XCTAssertEqual(initial.step(for: home, previous: initial), .review)
    let direct = review(home.id)
    XCTAssertEqual(direct.step(for: home, previous: direct), .publish("publish"))
    let restored = review(restoring: true)
    XCTAssertEqual(restored.step(for: mine, previous: initial), .review)
    XCTAssertEqual(initial.step(for: mine, previous: restored), .review)
    XCTAssertEqual(restored.step(for: mine, previous: restored), .publish("keep_private"))
  }

  func testMatchesAndDuplicatesRequireSeparateAction() throws {
    for kind in ["epub", "audio"] {
      for duplicate in [true, false] {
        let payload = """
          {"Library":"one","Name":"Household","Kind":"\(kind)","Title":"River",
           "Author":"A","Item":"existing","Duplicate":\(duplicate)}
          """
        let candidate = try JSONDecoder().decode(UploadMatch.self, from: Data(payload.utf8))
        let choice = review(match: candidate)
        XCTAssertEqual(choice.step(for: mine, previous: review(), shared: [home]), .match)
        XCTAssertEqual(choice.step(for: home, previous: review()), .review)
        XCTAssertEqual(review(existing: candidate).step(for: mine, previous: review()), .review)
      }
    }
  }

  func testPrivateOnlyReaderCanOpenSharedDuplicateButCannotContribute() {
    let shared = options([mine]).shared
    let exact = UploadMatch(Library: home.id, Name: home.Name, Kind: "epub", Title: "River",
                            Author: "A", Item: "readable", Duplicate: true)
    let other = UploadMatch(Library: home.id, Name: home.Name, Kind: "audio", Title: "River",
                            Author: "A", Item: "recording", Duplicate: false)
    XCTAssertEqual(review(match: exact).step(for: mine, previous: review(), shared: shared), .match)
    XCTAssertEqual(exact.alternative(in: shared), "open_shared")
    XCTAssertEqual(exact.alternative(in: [home]), "open_shared")
    XCTAssertNil(other.alternative(in: shared))
    XCTAssertNil(other.alternative(in: [club]))
    XCTAssertEqual(other.alternative(in: [home]), "share")
    XCTAssertEqual(review(match: other).step(for: mine, previous: review(), shared: shared),
                   .publish("keep_private"))
  }

  func testPrivatePairsNeverOfferAnalysisRequests() {
    for state: String? in [nil, "canceled", "running", "requested", "failed", "complete"] {
      XCTAssertTrue(analysisActions(state: state, cause: nil, canAnalyze: false,
                                    privatePair: true).isEmpty)
    }
    XCTAssertEqual(analysisActions(state: nil, cause: nil, canAnalyze: false, privatePair: false),
                   ["start"])
    XCTAssertEqual(analysisActions(state: "failed", cause: nil, canAnalyze: true, privatePair: true),
                   ["retry", "again"])
  }

  func testAnalysisCancellationRequiresAnEligibleJobAndReader() {
    for state in ["requested", "queued", "running", "paused"] {
      for manager in [true, false] {
        for limited in [true, false] {
          func permits(_ flag: Bool?) -> Bool {
            analysisActions(state: state, cause: nil, canAnalyze: manager, privatePair: limited,
                            canCancel: flag).contains("cancel")
          }
          XCTAssertEqual(permits(nil), manager)
          XCTAssertEqual(permits(true), manager || !limited)
          XCTAssertFalse(permits(false))
        }
      }
    }
    for state in ["failed", "canceled", "complete", "stopping", "unknown"] {
      XCTAssertFalse(analysisActions(state: state, cause: nil, canAnalyze: true,
                                     privatePair: false, canCancel: true).contains("cancel"))
    }
    XCTAssertEqual(analysisStatus("failed", cause: "mismatch"), "Edition mismatch")
    XCTAssertEqual(analysisStatus("failed", cause: nil), "Needs attention")
    XCTAssertEqual(analysisStatus("running", cause: nil), "Matching narration")
    XCTAssertFalse(analysisActions(state: "failed", cause: "mismatch", canAnalyze: true,
                                   privatePair: false).contains("retry"))
  }

  func testUnsupportedOfflineResetIsHeldForReview() throws {
    let payload = """
      {"ID":"story","Title":"River","Device":"0","Server":"15","Review":"opaque",
       "Changed":true,"Uncertain":true,"Later":false,"PairChanged":false,
       "AudienceChanged":false,"Held":true,"ProgressAction":"reset","Both":false}
      """
    let pending = try JSONDecoder().decode(DownloadComparison.self, from: Data(payload.utf8))
    XCTAssertNil(pending.localAction)
    XCTAssertEqual(pending.progressLabel, "Reset progress")
  }

  func testPendingSaveIsHeldForAReplacementCompanion() throws {
    for changed in [true, false] {
      for uncertain in [true, false] {
        let payload = """
          {"ID":"story","Title":"River","Device":"A","Server":"B","Review":"opaque",
           "Changed":true,"Uncertain":\(uncertain),"Later":false,
           "PairChanged":\(changed),"AudienceChanged":\(!changed && !uncertain)}
          """
        let pending = try JSONDecoder().decode(DownloadComparison.self, from: Data(payload.utf8))
        XCTAssertEqual(pending.localAction, changed ? nil : (uncertain ? "retry" : "device"))
      }
    }
  }

  func testUnavailableEditionNeverOffersDeviceSaveOrRetry() throws {
    for uncertain in [true, false] {
      let payload = """
        {"ID":"opaque","Title":"Unavailable book","Device":"1:01:05","Server":"","Review":"review",
         "Changed":true,"Uncertain":\(uncertain),"Later":false,"Unavailable":true,
         "PairChanged":false,"AudienceChanged":false}
        """
      let row = try JSONDecoder().decode(DownloadComparison.self, from: Data(payload.utf8))
      XCTAssertEqual(row.Unavailable, true)
      XCTAssertNil(row.localAction)
    }
  }

  func testDelayedEditsAreBoundToOnePair() {
    func pair(_ companion: String = "audio", _ generation: String = "same", _ revision: Int64 = 1)
      -> EditionBinding {
      EditionBinding(item: "ebook", generation: "text", companion: companion,
                     companionGeneration: generation, revision: revision)
    }
    XCTAssertEqual(pair(), pair())
    XCTAssertNotEqual(pair(), pair("replacement"))
    XCTAssertNotEqual(pair(), pair("audio", "replaced"))
    XCTAssertNotEqual(pair(), pair("audio", "same", 2))
    XCTAssertNotEqual(pair(), pair("", ""))
  }

  func testSharingSelectionIsBoundToPreview() throws {
    let payload = """
      {"DecisionID":"one","Action":"share","Library":"two","Name":"Book club",
       "Message":"People can download the original.","CanConfirm":true,"Editions":[
        {"Item":"a","Title":"River","Kind":"epub","Author":"A","Bytes":124,
         "AudienceRevision":1,"Status":"ready","Existing":""},
        {"Item":"b","Title":"Sea","Kind":"audio","Author":"A","Bytes":258,
         "AudienceRevision":2,"Status":"duplicate","Existing":"existing"},
        {"Item":"c","Title":"Bay","Kind":"audio","Author":"A","Bytes":354,
         "AudienceRevision":1,"Status":"missing","Existing":null}]}
      """
    let preview = try JSONDecoder().decode(SharingPreview.self, from: Data(payload.utf8))
    let series = SharingRequest(action: .share, series: "trilogy", seriesName: "The Rivers")
    XCTAssertEqual(series.seriesName, "The Rivers")
    XCTAssertTrue(preview.matches(series, destination: club.id))
    XCTAssertFalse(preview.matches(series, destination: home.id))
    XCTAssertFalse(preview.matches(SharingRequest(action: .share, item: "a"), destination: club.id))
    XCTAssertTrue(preview.mayConfirm)
    XCTAssertEqual(preview.confirmation, "Share with Book club")
    let withdrawal = payload.replacingOccurrences(of: #""Action":"share""#,
                                                 with: #""Action":"withdraw""#)
    let withdrawn = try JSONDecoder().decode(SharingPreview.self, from: Data(withdrawal.utf8))
    XCTAssertEqual(withdrawn.confirmation, "Withdraw from Book club")
    for change in [("ready", "duplicate"), ("true", "false"), ("missing", "unexpected")] {
      let changed = payload.replacingOccurrences(of: change.0, with: change.1)
      let result = try JSONDecoder().decode(SharingPreview.self, from: Data(changed.utf8))
      XCTAssertFalse(result.mayConfirm)
    }
  }
}

extension LibraryChoicesTests {
  func testPendingPublicationCannotMaskPlaceRecovery() {
    for focused in [true, false] {
      let blocked = LibraryNotices(error: "Not saved", place: "Unsaved time 1:05",
                                   blocked: true, pending: true, readingOrPlaying: focused)
      XCTAssertEqual(blocked.message, "Not saved Unsaved time 1:05")
      XCTAssertFalse(blocked.showRetry)
      let stopped = LibraryNotices(error: "Playback stopped", place: "", blocked: false,
                                   pending: true, readingOrPlaying: focused)
      XCTAssertEqual(stopped.message, "Playback stopped")
      XCTAssertEqual(stopped.showRetry, !focused)
      let pending = LibraryNotices(error: "", place: "", blocked: false,
                                   pending: true, readingOrPlaying: focused)
      XCTAssertTrue(pending.message.isEmpty)
      XCTAssertEqual(pending.showRetry, !focused)
    }
  }
}
