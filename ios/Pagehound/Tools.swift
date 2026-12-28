import Mobile
import SwiftUI
import UniformTypeIdentifiers
import WebKit

struct ToolsScreen: View {
  @EnvironmentObject var app: Library
  let grant: ToolGrant, client: MobileClient
  @Environment(\.palette) private var palette
  @State private var failure = ""
  @State private var target = ""
  @State private var pending = ""
  var body: some View {
    NavigationStack {
      VStack {
        if let file = grant.file, let shelf = app.shelf {
          FileScreen(client: client, s: shelf, target: file)
        } else {
          if !failure.isEmpty { Text(failure).foregroundStyle(.red) }
          if !target.isEmpty {
            Button(
              target == "/themes"
                ? "Choose theme file" : target == "/upload" ? "Upload book" : "Choose image"
            ) { pending = target }
          }
          PrivateBrowser(
            grant: grant, client: client, failure: $failure, target: $target, pending: $pending)
        }
      }.frame(maxWidth: .infinity, maxHeight: .infinity).background(palette.paper).foregroundStyle(
        palette.ink
      ).tint(palette.spruce).navigationTitle("Server tools").navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(palette.paper, for: .navigationBar)
        .toolbarBackground(.visible, for: .navigationBar)
        .toolbar { Button("Done") { app.finishTools() } }
        .confirmationDialog(
          "Leave this page and choose a file?",
          isPresented: Binding(get: { !pending.isEmpty }, set: { if !$0 { pending = "" } }),
          titleVisibility: .visible, presenting: pending
        ) {
          destination in Button("Choose file") { app.files(destination) }
        }
    }
  }
}

// Keep WebKit's file-drop interactions off the content view, including after
// process replacement. Ordinary text editing stays with WebKit.
private final class ToolsWebView: WKWebView {
  override func layoutSubviews() {
    super.layoutSubviews()
    disableDrops(self)
  }
  func disableDrops(_ view: UIView) {
    for item in view.interactions where item is UIDropInteraction { view.removeInteraction(item) }
    for child in view.subviews { disableDrops(child) }
  }
}
private struct PrivateBrowser: UIViewRepresentable {
  let grant: ToolGrant, client: MobileClient
  @Binding var failure: String
  @Binding var target: String
  @Binding var pending: String
  func makeCoordinator() -> Delegate {
    Delegate(
      client: client, initial: grant.url, failure: $failure, target: $target, pending: $pending)
  }
  final class Delegate: NSObject, WKNavigationDelegate, WKUIDelegate {
    let client: MobileClient, initial: String
    var first = true
    @Binding var failure: String
    @Binding var target: String
    @Binding var pending: String
    init(
      client: MobileClient, initial: String, failure: Binding<String>, target: Binding<String>,
      pending: Binding<String>
    ) {
      self.client = client
      self.initial = initial
      _failure = failure
      _target = target
      _pending = pending
    }
    func webView(
      _ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
      initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor ([URL]?) -> Void
    ) {
      completionHandler(nil)
      if frame.isMainFrame && !target.isEmpty { pending = target }
    }
    func webView(
      _ view: WKWebView, decidePolicyFor action: WKNavigationAction,
      decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
    ) {
      let url = action.request.url?.absoluteString ?? ""
      let main =
        action.targetFrame?.isMainFrame == true && !action.shouldPerformDownload && !client.closed()
      let allowed = main && (first && url == initial || client.toolPage(url))
      first = false
      if main && client.fileTarget(url) == "/upload" {
        pending = "/upload"
      } else if !allowed {
        failure = "This page is outside server tools."
      }
      decisionHandler(allowed ? .allow : .cancel)
    }
    func webView(
      _ view: WKWebView, decidePolicyFor response: WKNavigationResponse,
      decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void
    ) {
      let url = response.response.url
      let allowed =
        response.canShowMIMEType && response.response.mimeType == "text/html"
        && client.toolPage(url?.absoluteString ?? "")
      if !allowed {
        failure = "Couldn’t open this tool. Close and try again."
      } else if !["/web/art/search", "/web/themes"].contains(url?.path ?? "") {
        target = client.fileTarget(url?.absoluteString ?? "")
      }
      decisionHandler(allowed ? .allow : .cancel)
    }
    func webView(
      _ view: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!,
      withError error: Error
    ) {
      if (error as NSError).code != NSURLErrorCancelled {
        failure = "Couldn’t connect to the server. Close and try again."
      }
    }
  }
  func makeUIView(context: Context) -> WKWebView {
    let config = WKWebViewConfiguration()
    config.websiteDataStore = .nonPersistent()
    config.mediaTypesRequiringUserActionForPlayback = .all
    let script = """
      for (const kind of ['drop','dragover','paste','click']) {
        document.addEventListener(kind, event => {
          const data=event.dataTransfer || event.clipboardData;
          if ((data && Array.from(data.types).includes('Files')) || event.target.matches?.('input[type=file]')) {
            event.preventDefault(); event.stopImmediatePropagation();
          }
        }, true);
      }
      const hide = () => document.querySelectorAll('input[type=file]').forEach(input => {
        if (!input.disabled) input.disabled=true;
        const section=input.closest('details') || input;
        if (!section.hidden) section.hidden=true;
      });
      new MutationObserver(hide).observe(document,{subtree:true,childList:true});
      """
    config.userContentController.addUserScript(
      WKUserScript(
        source: script, injectionTime: .atDocumentStart, forMainFrameOnly: false, in: .defaultClient
      ))
    let web = ToolsWebView(frame: .zero, configuration: config)
    web.navigationDelegate = context.coordinator
    web.uiDelegate = context.coordinator
    web.allowsLinkPreview = false
    guard let url = URL(string: grant.url),
      let cookie = HTTPCookie.cookies(
        withResponseHeaderFields: [
          "Set-Cookie": "__Host-pagehound-open=" + grant.ticket
            + "; Path=/; Secure; HttpOnly; SameSite=Lax"
        ], for: url
      ).first,
      cookie.isSecure && cookie.isSessionOnly && cookie.isHTTPOnly
    else {
      DispatchQueue.main.async { failure = "Couldn’t start a private session." }
      return web
    }
    config.websiteDataStore.httpCookieStore.setCookie(cookie) { [weak web] in
      guard let web, web.navigationDelegate != nil, !client.closed() else { return }
      web.load(URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData))
    }
    return web
  }
  func updateUIView(_ view: WKWebView, context: Context) {}
  static func dismantleUIView(_ view: WKWebView, coordinator: Delegate) {
    view.navigationDelegate = nil
    view.stopLoading()
    view.configuration.websiteDataStore.removeData(
      ofTypes: WKWebsiteDataStore.allWebsiteDataTypes(), modifiedSince: .distantPast
    ) {}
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
      let loader = app.upload ?? client.uploader(target, ticket: "", transport: nil)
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
