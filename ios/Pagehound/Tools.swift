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
          }
          ToolbarItem(placement: .confirmationAction) {
            Button("Done") { app.finishTools() }.disabled(loading)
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
private struct FileReview: Decodable {
  let Title, Author: String
  let Files, Colors: [String]?
  let Restoring: Bool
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
  @EnvironmentObject var app: Library
  @Environment(\.scenePhase) var phase
  let client: MobileClient, s: Shelf, target: String
  @State private var urls: [URL] = []
  @State private var library = ""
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
        Text(subject).font(.heading(28))
        if transfer != nil {
          Text(
            result != nil
              ? "Saving…" : progress == 1 ? "Checking the files…" : "Sending to Pagehound…")
          ProgressView(value: progress)
        } else if let result {
          review(result)
        } else {
          if book {
            Picker("Library", selection: $library) {
              if library.isEmpty { Text("Choose a library").tag("") }
              ForEach(s.Libraries ?? []) { Text($0.Name).tag($0.ID) }
            }.pickerStyle(.menu)
          }
          Text(
            book
              ? "One EPUB up to 128 MiB, one M4B or M4A, or up to 512 numbered MP3 tracks. Audiobooks can be up to 8 GiB."
              : theme ? "VSIX or JSON, up to 8 MiB" : "JPEG, PNG or WebP, up to 8 MiB"
          ).foregroundStyle(.secondary)
          Button("Choose files") { picking = true }.buttonStyle(.bordered)
          if !urls.isEmpty {
            Text(urls.count == 1 ? "1 file selected" : "\(urls.count) files selected")
            if theme { Toggle("I have permission to use and share these colors.", isOn: $licensed) }
            Button("Upload for review") { submit(false) }.buttonStyle(.borderedProminent)
              .foregroundStyle(palette.paper).disabled(
                (book && library.isEmpty) || (theme && !licensed))
          }
        }
        Button("Cancel") { app.finishTools() }
      }.frame(maxWidth: 620, alignment: .leading).padding(20)
    }.fileImporter(
      isPresented: $picking, allowedContentTypes: [.data], allowsMultipleSelection: book
    ) { selection in
      urls = (try? selection.get()) ?? []
    }.onAppear { if s.Libraries?.count == 1 { library = s.Libraries?.first?.ID ?? "" } }
      .onDisappear {
        transfer?.cancel()
        UIApplication.shared.isIdleTimerDisabled = false
      }
      .onChange(of: phase) { _, p in
        if p == .background && transfer != nil {
          transfer?.cancel()
          app.finishTools("Transfer stopped. Check the server for changes.")
        }
      }
  }
  @ViewBuilder func review(_ value: FileReview) -> some View {
    if book {
      if value.Restoring { Text("Restore an existing edition") }
      TextField("Title", text: $title).textFieldStyle(.roundedBorder).disabled(value.Restoring)
      TextField("Author", text: $author).textFieldStyle(.roundedBorder).disabled(value.Restoring)
      ForEach(value.Files ?? [], id: \.self) { Text($0) }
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
      Text("This change is shared with everyone in the library.")
    }
    Button(
      book
        ? (value.Restoring ? "Restore book" : "Add to library")
        : theme ? "Install theme" : "Use image"
    ) { submit(true) }.buttonStyle(.borderedProminent).foregroundStyle(palette.paper).disabled(
      book && title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
  }
  @MainActor func submit(_ publish: Bool) {
    guard transfer == nil, app.client === client,
      let loader = app.upload ?? client.uploader(target, transport: nil)
    else { return }
    app.upload = loader
    UIApplication.shared.isIdleTimerDisabled = true
    let files = urls
    let lib = library
    let license = licensed
    let name = title
    let writer = author
    transfer = Task {
      defer {
        if app.upload === loader {
          transfer = nil
          UIApplication.shared.isIdleTimerDisabled = false
        }
      }
      do {
        let worker = Task.detached { () -> FileReview? in
          if publish {
            try loader.publish(name, author: writer)
            return nil
          }
          return try transferFiles(files, loader, library: lib, licensed: license) { amount in
            DispatchQueue.main.async { if app.upload === loader { progress = amount } }
          }
        }
        let value = try await withTaskCancellationHandler(
          operation: { try await worker.value },
          onCancel: {
            worker.cancel()
            loader.stop()
          })
        guard app.upload === loader else { return }
        if let value {
          result = value
          title = value.Title
          author = value.Author
          urls = []
          if let data = loader.image() { image = UIImage(data: data) }
        } else {
          app.finishTools()
        }
      } catch {
        if app.upload === loader {
          app.finishTools(
            (error as NSError).domain == NSCocoaErrorDomain
              ? "Check the selected file and try again." : error.localizedDescription)
        }
      }
    }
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
