import Mobile
import SwiftUI

struct DestinationPicker: View {
  @Environment(\.dynamicTypeSize) private var size
  @Environment(\.palette) private var palette
  let title: String
  let choices: [Destination]
  let current: String
  let select: (String) -> Void

  private var selected: Destination? { choices.first { $0.id == current } }

  var body: some View {
    VStack(spacing: 0) {
      Divider()
      if choices.isEmpty {
        Text("No destinations available.").frame(maxWidth: .infinity, alignment: .leading)
          .padding(.vertical, 12)
      } else if choices.count == 1, selected != nil {
        row(changeable: false).accessibilityElement(children: .combine)
      } else {
        Menu {
          ForEach(choices) { choice in
            Button {
              if current != choice.id { select(choice.id) }
            } label: {
              if current == choice.id { Label(choice.Name, systemImage: "checkmark") }
              else { Text(choice.Name) }
            }
          }
        } label: {
          row(changeable: true)
        }.buttonStyle(.plain).accessibilityLabel(title)
          .accessibilityValue(selected?.Name ?? "Choose a library")
          .accessibilityIdentifier("destination")
      }
      Divider()
    }
  }

  private func row(changeable: Bool) -> some View {
    let stacked = size.isAccessibilitySize
    let layout = stacked
      ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4))
      : AnyLayout(HStackLayout(spacing: 16))
    return layout {
      Text(title).foregroundStyle(palette.ink).fixedSize(horizontal: !stacked, vertical: true)
      HStack(spacing: 8) {
        Text(selected?.Name ?? "Choose a library").fontWeight(.medium)
          .multilineTextAlignment(stacked ? .leading : .trailing)
          .fixedSize(horizontal: false, vertical: true)
        if changeable {
          Image(systemName: "chevron.down").font(.footnote.weight(.semibold))
            .accessibilityHidden(true)
        }
      }.foregroundStyle(changeable ? palette.spruce : palette.ink)
        .frame(maxWidth: .infinity, alignment: stacked ? .leading : .trailing)
    }.padding(.vertical, 12).frame(minHeight: 52).contentShape(Rectangle())
  }
}


// A pending receipt belongs to the Go client's login, including after a
// process restart. Do not recreate a draft or re-evaluate the original choice.
struct PendingPublication: View {
  @EnvironmentObject private var app: Library
  @Environment(\.palette) private var palette
  @State private var forgetting = false

  var body: some View {
    VStack(alignment: .leading, spacing: 8) {
      if forgetting {
        Text("This won’t undo a change the server already saved.")
        Button(role: .destructive) { app.reconcileDecision(discard: true) } label: {
          Text("Clear request").frame(minHeight: 44).foregroundStyle(.red)
        }
        Button { forgetting = false } label: {
          Text("Cancel").frame(minHeight: 44).foregroundStyle(palette.spruce)
        }
      } else {
        Text(app.retryFailed ? "Still unable to confirm this change." : "Pagehound couldn’t confirm your last change.")
        Button { app.reconcileDecision() } label: {
          Text(app.pendingDecision).frame(minHeight: 32)
        }.buttonStyle(.bordered)
        Button { forgetting = true } label: {
          Text("Don’t retry").frame(minHeight: 44)
        }.foregroundStyle(palette.spruce)
      }
    }.disabled(app.busy).frame(maxWidth: .infinity, alignment: .leading)
      .padding(16).background(palette.paper)
  }
}

private extension SharingAction {
  var icon: String {
    switch self {
    case .share: return "share"
    case .moveBack: return "lock"
    case .withdraw: return "withdraw"
    case .deletePrivate: return "trash"
    }
  }
}

struct SharingCommands: View {
  @EnvironmentObject private var app: Library
  let book: Book
  let actions: [SharingAction]
  var inMenu = false

  var body: some View {
    ForEach(actions, id: \.self) { action in
      let name = action == .withdraw
        ? app.shelf.map { "Withdraw from " + $0.name(of: book) } ?? action.label
        : action.label
      Button {
        app.path.append(.sharing(SharingRequest(action: action, item: book.ID,
                                                canWithdraw: actions.contains(.withdraw))))
      } label: {
        Label(inMenu ? name + " " + book.format.lowercased() : name, image: action.icon)
          .multilineTextAlignment(.leading)
      }.disabled(app.busy || app.blocked || !app.pendingDecision.isEmpty)
    }
  }
}

struct SharingScreen: View {
  @EnvironmentObject private var app: Library
  @Environment(\.palette) private var palette
  @Environment(\.dismiss) private var dismiss
  let shelf: Shelf
  let request: SharingRequest
  @State private var library = ""
  @State private var preview: SharingPreview?
  @State private var failure = ""
  @State private var attempt = 0
  @State private var saving = false

  @Environment(\.dynamicTypeSize) private var size
  private var choices: [Destination] { shelf.UploadOptions?.shared ?? [] }
  private var selected: String {
    guard request.action == .share else { return "" }
    if library.isEmpty, choices.count == 1 { return choices[0].id }
    return choices.first { $0.id == library }?.id ?? ""
  }
  private var reviewed: SharingPreview? {
    guard let preview, preview.matches(request, destination: selected) else { return nil }
    return preview
  }
  private var needsPicker: Bool {
    request.action == .share && (choices.count != 1 || selected.isEmpty)
  }
  private var heading: String {
    if !request.series.isEmpty { return "Share series" }
    if request.action == .share { return "Review sharing" }
    if request.action == .withdraw,
       let name = reviewed?.Name ?? shelf.book(request.item).map({ shelf.name(of: $0) }) {
      return "Withdraw from \(name)?"
    }
    return request.action.label
  }
  private var picker: some View {
    DestinationPicker(title: "Library", choices: choices, current: selected) { choice in
      library = choice
      reset()
    }
  }
  private var candidates: [Book] {
    shelf.Items.compactMap { volume -> (Book, Double)? in
      guard volume.personal, volume.SharingActions?.contains("share") != false,
            let entry = volume.SeriesList?.first(where: { $0.ID == request.series }) else { return nil }
      return (volume, Double(entry.Number) ?? .infinity)
    }.sorted { $0.1 < $1.1 }.map { $0.0 }
  }
  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 20) {
        if !request.series.isEmpty && needsPicker {
          if !request.seriesName.isEmpty {
            Text(request.seriesName).font(.heading(26)).accessibilityAddTraits(.isHeader)
          }
          picker
        }
        if let reviewed {
          ForEach(reviewed.Editions.filter { $0.Status == "ready" }) { edition in
            book(title: edition.Title, author: edition.Author, audio: edition.Kind == "audio",
                 item: edition.Item, decision: reviewed.DecisionID, edition: edition)
          }
        } else if let b = shelf.book(request.item) {
          book(title: b.Title, author: b.byline, audio: b.audio, item: b.ID, decision: "")
        } else if !request.series.isEmpty && selected.isEmpty {
          ForEach(candidates) { b in
            book(title: b.Title, author: b.byline, audio: b.audio, item: b.ID, decision: "")
          }
        }
        if request.series.isEmpty && needsPicker { picker }
        if let reviewed {
          ForEach(reviewed.Editions.filter { $0.Status != "ready" }) { edition in
            if edition.Status == "duplicate", let id = edition.Existing, let existing = shelf.book(id) {
              let label = existing.personal ? "Open private edition" : "Open shared edition"
              Button { app.path.append(.detail(id)) } label: {
                HStack(spacing: 12) {
                  book(title: edition.Title, author: edition.Author, audio: edition.Kind == "audio",
                       item: edition.Item, decision: reviewed.DecisionID, edition: edition,
                       openLabel: label)
                  Image(systemName: "chevron.right").font(.footnote).foregroundStyle(.secondary)
                }.contentShape(Rectangle())
              }.buttonStyle(.plain).multilineTextAlignment(.leading)
                .accessibilityLabel(label).accessibilityValue(edition.Title)
            } else {
              book(title: edition.Title, author: edition.Author, audio: edition.Kind == "audio",
                   item: edition.Item, decision: reviewed.DecisionID, edition: edition)
            }
          }
        }
        if !failure.isEmpty {
          Text(failure)
          if app.pendingDecision.isEmpty && failure != "A copy is already in Private." {
            Button { reset() } label: { Text("Review again").frame(minHeight: 44) }
              .foregroundStyle(palette.spruce)
          }
        } else if let reviewed {
          if request.action != .share || reviewed.Editions.contains(where: { $0.Status == "ready" }) {
            Text(reviewed.Message).fixedSize(horizontal: false, vertical: true)
          }
        } else if request.action != .share || !selected.isEmpty {
          ProgressView("Checking editions…").frame(maxWidth: .infinity)
        }
        if request.action == .moveBack && request.canWithdraw && app.pendingDecision.isEmpty,
          !failure.isEmpty || reviewed?.mayConfirm == false {
          Button {
            guard app.path.last == .sharing(request) else { return }
            app.path[app.path.count - 1] = .sharing(
              SharingRequest(action: .withdraw, item: request.item))
          } label: { Text("Review withdrawal").frame(minHeight: 44) }
            .foregroundStyle(palette.spruce)
        }
        if saving && app.busy {
          ProgressView("Saving…").frame(maxWidth: .infinity, minHeight: 52)
        } else if let reviewed, reviewed.mayConfirm && app.pendingDecision.isEmpty {
          ViewThatFits(in: .horizontal) {
            if !size.isAccessibilitySize {
              HStack(spacing: 20) {
                confirm(reviewed)
                cancel
              }.fixedSize(horizontal: true, vertical: false)
            }
            VStack(spacing: 8) {
              confirm(reviewed, stretch: true)
              cancel.frame(maxWidth: .infinity)
            }
          }
        } else {
          cancel
        }
      }
      // A reviewed volume may have the same ID but a different jacket or status.
      .id(reviewed?.DecisionID ?? "choosing:" + selected)
      .frame(maxWidth: 540, alignment: .leading).padding(20).frame(maxWidth: .infinity)
    }.background(palette.paper)
      .navigationTitle(heading)
      .navigationBarTitleDisplayMode(.inline)
      .disabled(app.busy || app.blocked)
      .navigationBarBackButtonHidden(app.busy)
      .onChange(of: app.busy) { _, busy in if !busy { saving = false } }
      .onChange(of: app.pendingDecision) { _, pending in
        if !pending.isEmpty {
          preview = nil
          failure = ""
        }
      }
      .task(id: attempt) { await review() }
  }

  private var cancel: some View {
    Button { dismiss() } label: {
      Text("Cancel").frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
    }.keyboardShortcut(.cancelAction).foregroundStyle(palette.spruce)
  }

  private func confirm(_ value: SharingPreview, stretch: Bool = false) -> some View {
    Button(role: request.action.destructive ? .destructive : nil) {
      guard !app.busy, reviewed?.DecisionID == value.DecisionID else { return }
      saving = true
      app.confirm(value, request: request) { message in
        preview = nil
        failure = message
      }
    } label: {
      Text(value.confirmation).fontWeight(.semibold).multilineTextAlignment(.center)
        .fixedSize(horizontal: false, vertical: true)
        .frame(maxWidth: stretch ? .infinity : nil, minHeight: 24)
    }.buttonStyle(.borderedProminent)
      .tint(request.action.destructive ? Color(red: 0.70, green: 0.17, blue: 0.14) : palette.spruce)
      .foregroundStyle(request.action.destructive ? Color.white : palette.paper).controlSize(.large)
  }

  private func reset() {
    preview = nil
    failure = ""
    attempt += 1
  }

  private func book(title: String, author: String, audio: Bool, item: String, decision: String,
                    edition: SharingPreview.Edition? = nil, openLabel: String? = nil) -> some View {
    let layout = size.isAccessibilitySize
      ? AnyLayout(VStackLayout(alignment: .leading, spacing: 12))
      : AnyLayout(HStackLayout(spacing: 16))
    return layout {
      if decision.isEmpty, let catalogBook = shelf.book(item) {
        Cover(b: catalogBook).frame(width: 96)
      } else {
        SharingJacket(decision: decision, item: item, audio: audio)
          .id(decision + ":" + item)
      }
      VStack(alignment: .leading, spacing: 4) {
        Text(title).font(.heading(request.series.isEmpty ? 26 : 22))
          .fixedSize(horizontal: false, vertical: true).accessibilityAddTraits(.isHeader)
        if !author.isEmpty { Text(author) }
        Text(audio ? "Audiobook" : "Ebook").font(.subheadline).foregroundStyle(palette.ink.opacity(0.78))
        if let edition, let reviewed {
          ForEach(Array((edition.Details ?? []).enumerated()), id: \.offset) { _, detail in
            Text(detail).font(.subheadline).foregroundStyle(palette.ink.opacity(0.78))
          }
          if edition.Status == "missing" {
            Text("\(reviewed.Name) has this edition, but its file is missing.")
          } else if edition.Status == "duplicate" {
            Text("Already in \(reviewed.Name)")
            if let openLabel {
              Text(openLabel).fontWeight(.medium).foregroundStyle(palette.spruce)
            }
          }
        }
      }.frame(maxWidth: .infinity, alignment: .leading)
    }
  }


  private func review() async {
    let target = selected
    guard let c = app.client, !c.offline(), app.pendingDecision.isEmpty,
      request.action != .share || !target.isEmpty else { return }
    let request = self.request
    do {
      let decision = try await Task.detached {
        var issue: NSError?
        let value = c.previewSharing(request.action.rawValue, item: request.item,
                                     series: request.series, library: target, error: &issue)
        if let issue { throw issue }
        return try JSONDecoder().decode(SharingPreview.self, from: Data(value.utf8))
      }.value
      guard !Task.isCancelled, selected == target, app.client === c, !app.recheckAccess(c) else { return }
      guard decision.matches(request, destination: target) else { throw URLError(.badServerResponse) }
      preview = decision
    } catch {
      guard !Task.isCancelled, selected == target, app.client === c, !app.recheckAccess(c) else { return }
      if c.closed() { app.fail(c, error) }
      else { failure = error.localizedDescription }
    }
  }
}

// The server extracts this image from the file. Never substitute the
// reader's personal cover or store the preview in the normal artwork cache.
private struct SharingJacket: View {
  @EnvironmentObject private var app: Library
  @Environment(\.palette) private var palette
  let decision, item: String
  let audio: Bool
  @State private var jacket: UIImage?
  var body: some View {
    ZStack {
      if let jacket {
        Image(uiImage: jacket).resizable().scaledToFit()
      } else {
        palette.wash
        Image(audio ? "headphones" : "read_book").renderingMode(.template)
          .resizable().scaledToFit().frame(width: 34, height: 34).foregroundStyle(palette.spruce)
      }
    }.frame(width: 96, height: audio ? 96 : 144)
      .clipShape(RoundedRectangle(cornerRadius: 4)).accessibilityHidden(true)
      .task(id: decision) {
        guard !decision.isEmpty, let c = app.client else { return }
        let key = decision
        let id = item
        let image = await Task.detached { () -> UIImage? in
          guard let data = try? c.sharingCover(key, item: id) else { return nil }
          return Artwork.cover(id: id, generation: "", pair: "", mateGeneration: "").thumbnail(data)
        }.value
        guard !Task.isCancelled, app.client === c, !app.recheckAccess(c) else { return }
        jacket = image
      }
  }
}
