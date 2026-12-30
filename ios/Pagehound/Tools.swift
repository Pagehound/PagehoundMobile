import Mobile
import SwiftUI
import UniformTypeIdentifiers

private struct ToolPanel: Decodable {
  let Title, Message: String
  let Changed: Bool
  let Sections: [ToolGroup]
}
private struct ToolGroup: Decodable {
  let Title, Detail, Output, Format: String
  let Actions: [ToolAction]
}
private struct ToolAction: Decodable, Identifiable {
  let ID, Label, Detail, Confirmation, Image: String
  let Destructive: Bool
  let Fields: [ToolInput]?
  let Colors: [String]?
  var id: String { self.ID }
}
private struct ToolInput: Decodable {
  struct Choice: Decodable { let Label, Value: String }
  let Key, Kind, Label, Value: String
  let Required: Bool
  let Choices: [Choice]?
}

struct ToolsScreen: View {
  @EnvironmentObject var app: Library
  let grant: ToolGrant, client: MobileClient
  @Environment(\.palette) private var palette
  @State private var export: ToolGroup?
  @State private var panel: ToolPanel?
  @State private var loading = false
  @State private var notice = ""
  @State private var failure = ""
  var body: some View {
    NavigationStack {
      Group {
        if let file = grant.file, let shelf = app.shelf {
          FileScreen(client: client, s: shelf, target: file)
        } else {
          controls.task { if panel == nil { load() } }
        }
      }.frame(maxWidth: .infinity, maxHeight: .infinity).background(palette.paper)
        .foregroundStyle(palette.ink).tint(palette.spruce)
        .navigationTitle(panel?.Title ?? "Pagehound").navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(palette.paper, for: .navigationBar)
        .toolbarBackground(.visible, for: .navigationBar)
        .toolbar {
          if grant.file == nil {
            ToolbarItem(placement: .topBarLeading) {
              Button("Reload", systemImage: "arrow.clockwise") { load() }.disabled(loading)
            }
            ToolbarItem(placement: .confirmationAction) {
              Button("Done") { app.finishTools() }.disabled(loading)
            }
          }
        }
    }
  }
  private var controls: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 20) {
        if loading { ProgressView().frame(maxWidth: .infinity) }
        if !failure.isEmpty {
          Text(failure).foregroundStyle(.red)
          Button("Reload") { load() }
        }
        if !notice.isEmpty { Text(notice).textSelection(.enabled) }
        if let panel {
          if client.fileTarget(client.server() + grant.target) == grant.target {
            Button {
              app.files(grant.target)
            } label: {
              Label(
                grant.target == "/themes" ? "Choose theme file" : "Choose image",
                systemImage: "folder")
            }.frame(minHeight: 44)
          }
          ForEach(panel.Sections.indices, id: \.self) { index in
            let group = panel.Sections[index]
            VStack(alignment: .leading, spacing: 12) {
              if !group.Title.isEmpty {
                Text(group.Title).font(.heading(22)).accessibilityAddTraits(.isHeader)
              }
              if !group.Detail.isEmpty { Text(group.Detail).textSelection(.enabled) }
              if !group.Output.isEmpty {
                Button(group.Format == "m4b" ? "Export M4B" : "Export ZIP") { export = group }
              }
              ForEach(group.Actions) { action in
                ToolEditor(action: action, client: client, submit: load).id(action.ID)
              }
              Divider()
            }
          }
        }
      }.padding(20).frame(maxWidth: 700, alignment: .leading)
    }.scrollDismissesKeyboard(.interactively).disabled(loading)
      .sheet(isPresented: Binding(get: { export != nil }, set: { if !$0 { export = nil } })) {
        if let export {
          VStack(spacing: 20) {
            Text(export.Title).font(.headline)
            ConversionExport(group: export, client: client)
          }.padding(20).presentationDetents([.medium])
        }
      }
  }
  private func load(_ handle: String = "", _ values: [String: String] = [:]) {
    guard !loading else { return }
    loading = true
    failure = ""
    notice = ""
    panel = nil
    let target = grant.target
    let client = self.client
    Task {
      do {
        let (next, message) = try await Task.detached {
          func query(_ key: String, _ input: [String: String]) throws -> ToolPanel {
            let json = String(decoding: try JSONEncoder().encode(input), as: UTF8.self)
            var error: NSError?
            let raw = client.management(target, handle: key, raw: json, error: &error)
            if let error { throw error }
            return try JSONDecoder().decode(ToolPanel.self, from: Data(raw.utf8))
          }
          let answer = try query(handle, values)
          return (try answer.Changed ? query("", [:]) : answer, answer.Message)
        }.value
        guard app.client === client, app.grant?.target == target else { return }
        panel = next
        notice = message
      } catch {
        failure = error.localizedDescription
        if app.client === client && client.closed() { app.logout("Sign in again to continue.") }
      }
      loading = false
    }
  }
}

private struct ToolEditor: View {
  let action: ToolAction
  let client: MobileClient
  let submit: (String, [String: String]) -> Void
  @State private var values: [String: String] = [:]
  @State private var expanded = false
  @State private var confirming = false
  @State private var photo: UIImage?
  @State private var imageFailed = false
  @Environment(\.palette) private var palette
  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      if !action.Detail.isEmpty {
        Text(action.Detail).foregroundStyle(.secondary).textSelection(.enabled)
      }
      if !action.Image.isEmpty {
        Group {
          if let photo {
            Image(uiImage: photo).resizable().scaledToFit().frame(maxHeight: 248)
              .accessibilityLabel("Artwork preview")
          } else if imageFailed {
            Text("Preview unavailable. Reload to try again.")
          } else {
            ProgressView()
          }
        }.task(id: action.ID) {
          let client = self.client
          let id = action.ID
          let data = await Task.detached { try? client.artwork(id) }.value
          photo = data.flatMap { UIImage(data: $0) }
          imageFailed = photo == nil
        }
      }
      if let swatches = action.Colors, !swatches.isEmpty {
        HStack(spacing: 0) {
          ForEach(swatches.indices, id: \.self) { i in Color(rgb: swatches[i]) }
        }.frame(height: 44).accessibilityLabel("Theme preview")
      }
      if let fields = action.Fields, !fields.isEmpty {
        DisclosureGroup(action.Label, isExpanded: $expanded) {
          VStack(alignment: .leading, spacing: 16) {
            ForEach(fields, id: \.Key) { field in editor(field) }
            send.buttonStyle(.borderedProminent)
          }.padding(.vertical, 12)
        }.frame(minHeight: 44).onChange(of: expanded) { _, open in if !open { clearSecrets() } }
          .onDisappear { clearSecrets() }
      } else {
        send
      }
    }.confirmationDialog(
      action.Confirmation.isEmpty ? action.Label : action.Confirmation, isPresented: $confirming,
      titleVisibility: .visible
    ) {
      Button(action.Label, role: action.Destructive ? .destructive : nil) { commit() }
      Button("Cancel", role: .cancel) { clearSecrets() }
    }
  }
  var send: some View {
    Button(role: action.Destructive ? .destructive : nil) {
      if action.Destructive || !action.Confirmation.isEmpty { confirming = true } else { commit() }
    } label: {
      Text(action.Label).frame(minHeight: 44)
    }
    .disabled(!action.Image.isEmpty && photo == nil)
  }
  func clearSecrets() {
    for field in action.Fields ?? [] where field.Kind == "password" { values[field.Key] = "" }
  }
  func commit() {
    let input = values
    clearSecrets()
    submit(action.ID, input)
  }
  @ViewBuilder func editor(_ f: ToolInput) -> some View {
    let value = Binding<String>(get: { values[f.Key] ?? f.Value }, set: { values[f.Key] = $0 })
    let label = f.Label + (f.Required ? " (required)" : "")
    switch f.Kind {
    case "toggle":
      Toggle(
        label,
        isOn: Binding(
          get: { value.wrappedValue == "1" }, set: { value.wrappedValue = $0 ? "1" : "0" }))
    case "choice":
      Picker(label, selection: value) {
        if f.Required && value.wrappedValue.isEmpty { Text("Choose an option").tag("") }
        ForEach(f.Choices ?? [], id: \.Value) { v in Text(v.Label).tag(v.Value) }
      }
    case "multi":
      Text(label).font(.headline)
      ForEach(f.Choices ?? [], id: \.Value) { v in
        Toggle(
          v.Label,
          isOn: Binding(
            get: { value.wrappedValue.split(separator: ",").contains(Substring(v.Value)) },
            set: { selected in
              var set = Set(value.wrappedValue.split(separator: ",").map(String.init))
              if selected { set.insert(v.Value) } else { set.remove(v.Value) }
              value.wrappedValue = set.sorted().joined(separator: ",")
            }))
      }
    default:
      VStack(alignment: .leading, spacing: 6) {
        Text(label).font(.subheadline)
        if f.Kind == "password" {
          SecureField(label, text: value).textContentType(.newPassword)
        } else if f.Kind == "multiline" {
          TextField(label, text: value, axis: .vertical).lineLimit(4...12)
        } else {
          TextField(label, text: value).keyboardType(
            f.Kind == "number" ? .numbersAndPunctuation : .default
          ).textInputAutocapitalization(.never)
        }
      }.textFieldStyle(.roundedBorder)
    }
  }
}
private struct Pick: Encodable {
  let name: String
  let size: Int64
  init(_ url: URL) throws {
    let values = try url.resourceValues(forKeys: [.fileSizeKey, .isRegularFileKey])
    guard let bytes = values.fileSize, bytes > 0, values.isRegularFile == true else {
      throw CocoaError(.fileReadUnknown)
    }
    name = url.lastPathComponent
    size = Int64(bytes)
  }
}

private func readInPlace(_ url: URL, _ access: (URL) throws -> Void) throws {
  guard url.startAccessingSecurityScopedResource() else { throw CocoaError(.fileReadNoPermission) }
  defer { url.stopAccessingSecurityScopedResource() }
  var coordination: NSError?
  var failure: Error?
  NSFileCoordinator().coordinate(readingItemAt: url, options: [], error: &coordination) { source in
    do { try access(source) } catch { failure = error }
  }
  if let err = coordination ?? failure as NSError? { throw err }
}

private func transferFiles(
  _ urls: [URL], _ upload: MobileUpload, library: String, licensed: Bool,
  progress: @escaping (Double) -> Void
) throws -> FileReview {
  guard (1...512).contains(urls.count) else { throw CocoaError(.fileReadUnknown) }
  var parts: [Pick] = []
  for url in urls {
    try Task.checkCancellation()
    try readInPlace(url) { parts.append(try Pick($0)) }
  }
  let manifest = String(decoding: try JSONEncoder().encode(parts), as: UTF8.self)
  try upload.begin(manifest, library: library, licensed: licensed)
  let total = parts.reduce(Int64(0)) { $0 + $1.size }
  var sent: Int64 = 0
  for (url, part) in zip(urls, parts) {
    try Task.checkCancellation()
    try readInPlace(url) { file in
      guard try Pick(file).size == part.size else { throw CocoaError(.fileReadCorruptFile) }
      let handle = try FileHandle(forReadingFrom: file)
      defer { try? handle.close() }
      var left = part.size
      while left > 0 {
        try Task.checkCancellation()
        try autoreleasepool {
          let count = Int(min(left, 8_388_608))
          var data = Data()
          while data.count < count {
            guard let more = try handle.read(upToCount: count - data.count), !more.isEmpty else {
              throw CocoaError(.fileReadCorruptFile)
            }
            data.append(more)
          }
          left -= Int64(count)
          if left == 0, let extra = try handle.read(upToCount: 1), !extra.isEmpty {
            throw CocoaError(.fileReadCorruptFile)
          }
          try upload.feed(data)
          sent += Int64(count)
          progress(Double(sent) / Double(total))
        }
      }
    }
  }
  var err: NSError?
  let reply = upload.review(&err)
  if let err { throw err }
  return try JSONDecoder().decode(FileReview.self, from: Data(reply.utf8))
}

private struct FileScreen: View {
  @Environment(\.palette) private var palette
  @Environment(\.dynamicTypeSize) private var size
  @EnvironmentObject var app: Library
  @Environment(\.scenePhase) var phase
  let client: MobileClient, s: Shelf, target: String
  @State private var urls: [URL] = []
  @State private var library = ""
  @State private var initialized = false
  @State private var options: UploadChoices?
  @State private var failure = ""
  @State private var matching = false
  @FocusState private var keepFocused: Bool
  @AccessibilityFocusState private var keepAnnounced: Bool
  @FocusState private var reviewFocused: Bool
  @State private var licensed = false
  @State private var picking = false
  @State private var transfer: Task<Void, Never>?
  @State private var progress = 0.0
  @State private var result: FileReview?
  @State private var title = ""
  @State private var author = ""
  @State private var image: UIImage?
  var book: Bool { target == "/upload" }
  var theme: Bool { target == "/themes" }
  var negotiated: Bool { book && s.PrivateLibrariesV1 == true }
  var choices: [Destination] {
    if negotiated { return options?.available ?? [] }
    return (s.Libraries ?? []).map { Destination(ID: $0.ID, Name: $0.Name, Visibility: "shared") }
  }
  var destination: Destination? { choices.first { $0.ID == library } }
  var subject: String {
    if book { return "Upload book" }
    if theme { return "Import theme" }
    let id = String(target.split(separator: "/").last ?? "")
    if let b = s.book(id) { return (b.audio ? "Audiobook" : "Ebook") + " cover · " + b.Title }
    return "Portrait · "
      + (s.Items.flatMap { $0.Contributors ?? [] }.first { $0.ID == id }?.Name ?? "")
  }
  var body: some View {
    ScrollView {
      VStack(alignment: .leading, spacing: 20) {
        if result?.duplicate(at: destination) == nil {
          Text(subject).font(.heading(28)).accessibilityAddTraits(.isHeader)
        }
        if !failure.isEmpty { Text(failure).foregroundStyle(.red) }
        if book && (choices.count != 1 || result?.duplicate(at: destination) == nil) {
          if transfer != nil || (result != nil && !negotiated) {
            if let destination { Text("Add to " + destination.Name) }
          } else {
            VStack(alignment: .leading, spacing: 8) {
              DestinationPicker(title: "Add to", choices: choices, current: library) { id in
                library = id
                if result != nil { submit(.change) }
              }
              if negotiated, let destination, result?.Existing == nil {
                if let hint = destination.audienceHint {
                  Text(hint).font(.subheadline).foregroundStyle(palette.ink.opacity(0.78))
                }
                if let options, options.Enabled, destination.personal, let usage = options.usage {
                  Text(usage).monospacedDigit().font(.subheadline).foregroundStyle(palette.ink.opacity(0.78))
                }
              }
            }
          }
        }
        if transfer != nil {
          if app.savingUpload {
            ProgressView("Saving…")
          } else if result != nil || progress == 1 {
            ProgressView("Checking the files…")
          } else {
            ProgressView("Sending to Pagehound…", value: progress)
          }
        } else if let result {
          review(result)
        } else {
          if urls.isEmpty {
            Text(
              book
                ? "EPUB, M4B, M4A or numbered MP3 tracks"
                : theme ? "VSIX or JSON, up to 8 MiB" : "JPEG, PNG or WebP, up to 8 MiB"
            ).foregroundStyle(palette.ink.opacity(0.78))
          }
          if book && urls.isEmpty {
            Button("Choose files") { picking = true }
              .buttonStyle(.borderedProminent).foregroundStyle(palette.paper).controlSize(.large)
          } else {
            Button("Choose files") { picking = true }.buttonStyle(.bordered).controlSize(.large)
          }
          if let file = urls.first {
            Text(urls.count == 1 ? file.lastPathComponent : "\(urls.count) files selected")
              .lineLimit(2).truncationMode(.middle)
            if theme { Toggle("I have permission to use and share these colors.", isOn: $licensed) }
            Button("Upload for review") { submit(.transfer) }
              .buttonStyle(.borderedProminent).controlSize(.large)
              .foregroundStyle(palette.paper).disabled(
                (book && destination == nil) || (theme && !licensed))
          }
        }
      }.frame(maxWidth: 620, alignment: .leading).padding(20)
    }.toolbar {
      ToolbarItem(placement: .topBarTrailing) { cancelButton }
    }.navigationDestination(isPresented: $matching) {
      ScrollView {
        VStack(alignment: .leading, spacing: 20) {
          if app.savingUpload {
            ProgressView("Saving…")
          } else if !failure.isEmpty {
            Text(failure).foregroundStyle(.red)
            backToReview
          } else if let match = result?.Match {
            matchDecision(match)
          }
        }.frame(maxWidth: 620, alignment: .leading).padding(20)
      }.frame(maxWidth: .infinity).background(palette.paper)
        .navigationBarBackButtonHidden(app.savingUpload)
        .toolbar {
          ToolbarItem(placement: .topBarTrailing) { cancelButton }
        }
    }.onChange(of: matching) { _, shown in
      if !shown { reviewFocused = true }
    }.fileImporter(
      isPresented: $picking, allowedContentTypes: [.data], allowsMultipleSelection: book
    ) { selection in
      urls = (try? selection.get()) ?? []
    }.onAppear {
      guard !initialized else { return }
      initialized = true
      options = s.UploadOptions
      if negotiated { library = s.UploadOptions?.initial(app.uploadOrigin) ?? "" }
      else if choices.count == 1 { library = choices[0].id }
    }
      .onDisappear {
        if !matching && !app.savingUpload { transfer?.cancel() }
      }
      .onChange(of: phase) { _, p in
        if p == .background && transfer != nil && !app.savingUpload {
          transfer?.cancel()
          app.finishTools("Transfer stopped.")
        }
      }
  }
  private var cancelButton: some View {
    Button(book ? "Cancel upload" : "Cancel") {
      guard !app.savingUpload, app.client === client, app.grant?.file == target else { return }
      transfer?.cancel()
      app.finishTools()
    }.disabled(app.savingUpload)
  }
  @ViewBuilder func review(_ value: FileReview) -> some View {
    if book {
      if let destination, let duplicate = value.duplicate(at: destination) {
        Text(duplicate.heading).font(.heading(26)).accessibilityAddTraits(.isHeader)
        edition(duplicate, scope: destination.Visibility)
        Button(destination.openEditionLabel) { app.finishTools(open: duplicate.Item) }
          .buttonStyle(.borderedProminent).foregroundStyle(palette.paper).controlSize(.large)
      } else {
        let restoring = value.Restoring && (!negotiated || value.Library == library)
        VStack(alignment: .leading, spacing: 8) {
          Text("Title")
          TextField("", text: $title, axis: .vertical).accessibilityLabel("Title")
          Text("Author")
          TextField("", text: $author, axis: .vertical).accessibilityLabel("Author")
        }.textFieldStyle(.roundedBorder).disabled(restoring)
        let files = value.Files ?? []
        if files.count > 3 {
          DisclosureGroup("Track order (\(files.count))") {
            ForEach(files.indices, id: \.self) { index in
              Text("\(index + 1). \(files[index])")
                .frame(maxWidth: .infinity, alignment: .leading)
            }
          }
        } else if files.count > 1 {
          ForEach(files, id: \.self) { Text($0) }
        }
        if let destination {
          let verb = value.Restoring ? "Restore in " : "Add to "
          let label = negotiated ? verb + destination.Name :
            (value.Restoring ? "Restore book" : "Add to library")
          Button(label) { submit(.confirm) }
            .buttonStyle(.borderedProminent).foregroundStyle(palette.paper)
            .focused($reviewFocused)
            .disabled(title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
      }
    } else {
      if let image { Image(uiImage: image).resizable().scaledToFit().frame(maxHeight: 300) }
      if let colors = value.Colors {
        Text(title)
        LazyVGrid(columns: Array(repeating: GridItem(.fixed(70)), count: 3)) {
          ForEach(colors.indices, id: \.self) { i in
            let v = Int(colors[i].dropFirst(), radix: 16) ?? 0
            Color(
              red: Double(v >> 16) / 255, green: Double(v >> 8 & 255) / 255,
              blue: Double(v & 255) / 255
            ).frame(height: 54)
          }
        }
      }
      if !target.hasPrefix("/covers/") || s.book(String(target.dropFirst("/covers/".count)))?.personal != true {
        Text("This change is shared with everyone in the library.")
      }
      Button(theme ? "Install theme" : "Use image") { submit(.confirm) }
        .buttonStyle(.borderedProminent).foregroundStyle(palette.paper)
    }
  }

  private func edition(_ match: UploadMatch, scope: String) -> some View {
    let filters = Filters(branch: match.Library, scope: scope)
    let copy = s.scoped(filters).book(match.Item)
    let title = match.Title.isEmpty ? copy?.Title ?? "" : match.Title
    let author = match.Author.isEmpty ? copy?.byline ?? "" : match.Author
    let layout = size.isAccessibilitySize
      ? AnyLayout(VStackLayout(alignment: .leading, spacing: 12))
      : AnyLayout(HStackLayout(spacing: 16))
    return layout {
      if let copy {
        Cover(b: copy).frame(width: 96).environment(\.browseFilters, filters)
      }
      VStack(alignment: .leading, spacing: 4) {
        Text(title).font(.heading(match.Duplicate ? 26 : 22)).fixedSize(horizontal: false, vertical: true)
          .accessibilityAddTraits(.isHeader)
        if !author.isEmpty { Text(author) }
      }.frame(maxWidth: .infinity, alignment: .leading)
    }
  }

  @ViewBuilder private func matchDecision(_ match: UploadMatch) -> some View {
    Text(match.heading).font(.heading(26)).accessibilityAddTraits(.isHeader)
    edition(match, scope: "shared")
    Button("Keep private") { submit(.choice("keep_private")) }
      .buttonStyle(.borderedProminent).foregroundStyle(palette.paper).controlSize(.large)
      .focused($keepFocused).accessibilityFocused($keepAnnounced)
      .keyboardShortcut(.defaultAction)
      .onAppear {
        keepFocused = true
        keepAnnounced = true
      }
    if let action = match.alternative(in: options?.shared ?? []) {
      Button(match.alternativeLabel) {
        submit(.choice(action))
      }.buttonStyle(.bordered).controlSize(.large).foregroundStyle(palette.spruce)
    }
    backToReview
  }

  private var backToReview: some View {
    Button("Back to review") { matching = false }
      .keyboardShortcut(.cancelAction).foregroundStyle(palette.spruce).frame(minHeight: 44)
  }

  private enum Outcome {
    case review(FileReview, match: Bool)
    case finished(String)
  }

  @MainActor private func submit(_ operation: UploadOperation) {
    guard transfer == nil, app.uploadOperation == nil, app.grant?.file == target,
      app.client === client, !book || destination != nil,
      let loader = app.upload ?? client.uploader(target, transport: nil)
    else { return }
    app.upload = loader
    app.uploadOperation = operation
    let files = urls
    let lib = library
    let license = licensed
    let name = title
    let writer = author
    let previous = result
    let destination = self.destination
    let negotiated = self.negotiated
    let shared = options?.shared ?? []
    let owner = client
    failure = ""
    // Keep the commit alive through a lock or scene transition. Go persists
    // the exact choice before sending, including if iOS terminates the app.
    let lifetime = operation.saving ? ActivityLifetime() : nil
    transfer = Task {
      defer {
        lifetime?.finish()
        if app.upload === loader {
          transfer = nil
          app.uploadOperation = nil
          if app.toolOwner == nil { app.finishTools(failure) }
        }
      }
      do {
        let worker = Task.detached { () throws -> Outcome in
          func commit(_ value: FileReview, _ action: String) throws -> Outcome {
            try Task.checkCancellation()
            guard let decision = value.DecisionID, !decision.isEmpty, value.Library == lib
            else { throw URLError(.badServerResponse) }
            var issue: NSError?
            let item = loader.commitDecision(decision, action: action, error: &issue)
            if let issue { throw issue }
            return .finished(item)
          }
          switch operation {
          case .transfer:
            let value = try transferFiles(files, loader, library: lib, licensed: license) { amount in
              DispatchQueue.main.async { if app.upload === loader { progress = amount } }
            }
            return .review(value, match: false)
          case .choice(let action):
            guard let previous, let match = previous.Match, destination?.personal == true,
              action == "keep_private" || action == match.alternative(in: shared)
            else { throw URLError(.badServerResponse) }
            return try commit(previous, action)
          case .change, .confirm:
            guard negotiated else {
              try loader.publish(name, author: writer)
              return .finished("")
            }
            guard let previous, let destination else { throw URLError(.badServerResponse) }
            var issue: NSError?
            let json = loader.decide(name, author: writer, library: lib, error: &issue)
            if let issue { throw issue }
            let next = try JSONDecoder().decode(FileReview.self, from: Data(json.utf8))
            if case .change = operation { return .review(next, match: false) }
            switch next.step(for: destination, previous: previous, shared: shared) {
            case .review: return .review(next, match: false)
            case .match: return .review(next, match: true)
            case .publish(let action): return try commit(next, action)
            }
          }
        }
        let value = try await withTaskCancellationHandler(
          operation: { try await worker.value },
          onCancel: {
            worker.cancel()
            loader.stop()
          })
        guard app.upload === loader else { return }
        switch value {
        case .review(let review, let prompt):
          result = review
          // A matching decision is a detour from the same editable draft.
          if !prompt {
            title = review.Title
            author = review.Author
          }
          matching = prompt
          urls = []
          if negotiated && review.Library != lib {
            library = ""
            failure = "Choose an available destination."
            await refreshOptions(loader)
          }
          if let data = loader.image() { image = UIImage(data: data) }
        case .finished(let item):
          app.finishTools(open: item)
        }
      } catch {
        guard app.upload === loader else { return }
        let uncertain = await Task.detached { owner.pendingDecision() }.value
        guard app.upload === loader else { return }
        if negotiated && previous != nil && uncertain.isEmpty && !client.closed() {
          // Keep a rejected choice visible where it was made. Returning to
          // review obtains a fresh decision before the next submission.
          if !matching { library = "" }
          failure = error.localizedDescription
          await refreshOptions(loader)
        } else {
          app.finishTools(
            (error as NSError).domain == NSCocoaErrorDomain
              ? "Check the selected file and try again." : error.localizedDescription)
        }
      }
    }
  }

  private func refreshOptions(_ loader: MobileUpload) async {
    let updated = await Task.detached { () -> UploadChoices? in
      var issue: NSError?
      let reply = loader.refreshOptions(&issue)
      guard issue == nil else { return nil }
      return try? JSONDecoder().decode(UploadChoices.self, from: Data(reply.utf8))
    }.value
    guard app.upload === loader else { return }
    if let updated { options = updated }
    if client.closed() { app.finishTools() }
  }
}

private struct ExportFile: Identifiable {
  let url: URL
  var id: URL { url }
}
private struct ExportPicker: UIViewControllerRepresentable {
  let url: URL
  func makeUIViewController(context: Context) -> UIDocumentPickerViewController {
    UIDocumentPickerViewController(forExporting: [url], asCopy: true)
  }
  func updateUIViewController(_ controller: UIDocumentPickerViewController, context: Context) {}
}
private struct ConversionExport: View {
  let group: ToolGroup, client: MobileClient
  @State private var file: ExportFile?
  @State private var directory: URL?
  @State private var writing: Task<Void, Never>?
  @State private var failed = false
  var body: some View {
    if writing != nil {
      Button("Cancel export") { writing?.cancel() }
    } else {
      Button(group.Format == "m4b" ? "Save M4B to Files" : "Save ZIP to Files") { start() }
    }
    if failed {
      Text("Couldn’t prepare the copy. Reload to check its availability.").foregroundStyle(.red)
    }
    Color.clear.frame(height: 0).sheet(item: $file, onDismiss: clear) { ExportPicker(url: $0.url) }
      .onDisappear {
        writing?.cancel()
        if file == nil { clear() }
      }
  }
  private func clear() {
    if let directory { try? FileManager.default.removeItem(at: directory) }
    directory = nil
  }
  private func start() {
    failed = false
    let folder = URL.temporaryDirectory.appending(path: "pagehound-export-" + UUID().uuidString)
    let dest = folder.appending(path: group.Format == "m4b" ? "Pagehound.m4b" : "Pagehound.zip")
    directory = folder
    let client = self.client
    let jobID = group.Output
    writing = Task {
      let job = Task.detached {
        do {
          try FileManager.default.createDirectory(
            at: folder, withIntermediateDirectories: true,
            attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
          guard let output = client.conversion(jobID),
            FileManager.default.createFile(atPath: dest.path, contents: nil)
          else { throw URLError(.cannotCreateFile) }
          let handle = try FileHandle(forWritingTo: dest)
          defer { try? handle.close() }
          while output.more() {
            try Task.checkCancellation()
            let block = try output.next()
            try handle.write(contentsOf: block)
          }
          try handle.synchronize()
        } catch {
          try? FileManager.default.removeItem(at: folder)
          throw error
        }
      }
      do {
        try await withTaskCancellationHandler(
          operation: { try await job.value }, onCancel: { job.cancel() })
        try Task.checkCancellation()
        file = ExportFile(url: dest)
      } catch {
        failed = !Task.isCancelled
        clear()
      }
      writing = nil
    }
  }
}
