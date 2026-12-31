import Mobile
import SwiftUI

extension Font {
  static func heading(_ size: CGFloat) -> Font {
    .custom("SourceSerif4Roman-Regular", size: size, relativeTo: .title2)
  }
}

extension EnvironmentValues {
  @Entry var openLibrary: () -> Void = {}
  @Entry var openServerTools: (String) -> Void = { _ in }
  @Entry var browseFilters = Filters()
  @Entry var startBookUpload: (Filters) -> Void = { _ in }
}

struct Root: View {
  let sceneID: String
  @EnvironmentObject var app: Library
  var body: some View {
    Shell(sceneID: sceneID, appearance: app.appearance)
      .onReceive(NotificationCenter.default.publisher(for: UIApplication.didReceiveMemoryWarningNotification)) { _ in
        app.artwork.purge()
      }
  }
}

extension View {
  fileprivate func statusBarPaper(_ paper: Color) -> some View {
    overlay {
      GeometryReader { bounds in
        VStack(spacing: 0) {
          paper.frame(height: bounds.safeAreaInsets.top)
          Spacer(minLength: 0)
        }.ignoresSafeArea(.container, edges: .top)
      }
      .allowsHitTesting(false)
      .accessibilityHidden(true)
    }
  }
}

private struct Shell: View {
  @State private var savedBooks = false
  @State private var browserTab = "Home"
  let sceneID: String
  @ObservedObject var appearance: Appearance
  @Environment(\.colorScheme) private var system
  var palette: Paint { appearance.palette(appearance.dark(system)) }
  @EnvironmentObject var app: Library
  private var navigation: some View {
    NavigationStack(path: $app.path) {
      Group {
        if let shelf = app.shelf, app.client != nil {
          Browser(s: shelf, tab: $browserTab).id(app.visit).id(app.catalogGeneration)
        } else if app.checkingAccess {
          if app.busy {
            ProgressView("Checking library access…")
          } else {
            VStack(spacing: 16) {
              Button("Refresh library") { app.refreshAccess() }
              Button("Sign out") { app.requestExit() }
            }
          }
        } else {
          SignIn()
        }
      }
      .toolbar(.hidden, for: .navigationBar)
      .navigationDestination(for: Route.self) { destination in
        if let shelf = app.shelf {
          switch destination {
          case .activity(let visit): Activity(s: shelf, visit: visit)
          case .downloads: DownloadSettings()
          case .account: Account(s: shelf)
          case .administration: Administration(s: shelf)
          case .group(let kind, let id, let title, let filters):
            Directory(
              s: shelf, kind: kind, group: id, heading: title, initial: filters)
          case .appearance: AppearanceScreen(appearance: appearance)
          case .detail(let id, let filters):
            let projected = shelf.scoped(filters)
            if let b = projected.book(id) {
              Details(s: projected, b: b).environment(\.browseFilters, filters)
                .id(b.binding).id(app.catalogGeneration)
            }
          case .sharing(let request):
            SharingScreen(shelf: shelf, request: request).id(request)
          case .player:
            PlayerScreen(s: shelf, audio: app.audio)
          case .reader(let id, let spine, let paragraph, let jump, let along):
            if let b = shelf.book(id), let c = app.client {
              Reader(
                s: shelf, b: b, audio: app.audio, c: c, along: along,
                index: spine, paragraph: paragraph, saveJump: jump).id(destination)
            }
          }
        }
      }
    }
  }

  var body: some View {
    let notices = app.notices
    VStack(spacing: 0) {
      if !notices.message.isEmpty || app.blocked && !app.checkingAccess {
        VStack(alignment: .leading, spacing: 4) {
          Text(notices.message)
            .foregroundStyle(.red)
          if app.blocked && !app.checkingAccess {
            ViewThatFits(in: .horizontal) {
              HStack(spacing: 16) { recoveryActions }.fixedSize(horizontal: true, vertical: false)
              VStack(alignment: .leading) { recoveryActions }
            }.disabled(app.busy)
              .task(id: app.blocked) {
                guard let client = app.client else { return }
                let available = await Task.detached { client.hasDownloads() }.value
                if app.client === client { savedBooks = available }
              }.onDisappear { savedBooks = false }
          } else if !app.error.isEmpty {
            Button("Dismiss") { app.error = "" }.frame(minHeight: 44)
          }
        }.frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal).background(
          palette.paper)
      }
      if notices.showRetry {
        PendingPublication().id(app.pendingDecision)
      }
      navigation
    }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      switch app.path.last {
      case nil, .player, .reader: EmptyView()
      case .detail(let id, let filters):
        if let shelf = app.shelf, let b = shelf.scoped(filters).book(id) {
          MiniPlayer(s: shelf, audio: app.audio, bookAudio: shelf.scoped(filters).audio(b)?.ID ?? "")
        }
      default:
        if let shelf = app.shelf { MiniPlayer(s: shelf, audio: app.audio) }
      }
    }
    .statusBarPaper(palette.paper)
    .foregroundStyle(palette.ink)
    .tint(palette.spruce)
    .onChange(of: app.visit) { browserTab = "Home" }
    .onChange(of: app.catalogGeneration) { browserTab = "Home" }
    .environment(\.openLibrary, {
      guard !app.busy else { return }
      browserTab = "Library"
      app.path.removeAll()
    })
    .environment(\.openServerTools, { app.tools($0, owner: sceneID) })
    .environment(\.startBookUpload, { app.tools("/upload", owner: sceneID, filters: $0) })
    .disabled(app.grant != nil && app.toolOwner != sceneID)
    .fullScreenCover(
      item: Binding(get: { app.toolOwner == sceneID ? app.grant : nil }, set: { _ in })
    ) {
      destination in
      if let c = app.client {
        ToolsScreen(grant: destination, client: c).statusBarPaper(palette.paper)
          .interactiveDismissDisabled()
      }
    }
    .environmentObject(appearance)
    .environment(\.palette, palette)
    .environment(\.colorScheme, appearance.dark(system) ? .dark : .light)
    .confirmationDialog(
      "Sign out and remove downloads?\(app.pendingCount > 0 || app.hasHeldPlaces ? " Unsynced places will be lost." : "")",
      isPresented: Binding(get: { app.confirmExit }, set: { presented in
        if !presented {
          DispatchQueue.main.async { if app.confirmExit { app.confirmExit = false } }
        }
      }), titleVisibility: .visible
    ) {
      Button("Sign out and remove downloads", role: .destructive) { app.confirmRemoval() }
      if app.pendingCount > 0 && app.shelf?.Download == true {
        Button("Review places") { app.path.append(.downloads) }
      }
      Button("Cancel", role: .cancel) {}
    }
    .alert(
      app.offline ? "Leave without saving this place?" : "Open the offline library without saving?",
      isPresented: $app.confirmSwitch
    ) {
      Button("Cancel", role: .cancel) {}
      Button(app.offline ? "Leave without saving" : "Open without saving", role: .destructive) {
        if app.offline {
          app.leaveDownloads(discard: true)
        } else {
          app.useDownloads(discard: true)
        }
      }
    } message: {
      Text(
        [
          app.unconfirmed,
          "Your last change is unconfirmed. Previously saved places will stay on this device.",
        ].filter { !$0.isEmpty }.joined(separator: "\n"))
    }
    .preferredColorScheme(appearance.override)
  }

  @ViewBuilder private var recoveryActions: some View {
    if savedBooks && app.path.last != .downloads {
      Button("Open offline library") { app.useDownloads() }.frame(minHeight: 44)
    }
    Button("Discard and refresh") { app.reload() }.frame(minHeight: 44)
  }
}

// Keep real SwiftUI Labels in menus so UIKit can place and tint their images.
extension Button where Label == SwiftUI.Label<Text, Image> {
  init(_ title: String, icon: String, role: ButtonRole? = nil, action: @escaping () -> Void) {
    self.init(role: role, action: action) { SwiftUI.Label(title, image: icon) }
  }
}

struct PrivacyPolicyLink: View {
  var inAccount = false
  @Environment(\.openURL) private var openURL
  @State private var unavailable = false
  private static let url = URL(string: "https://github.com/Pagehound/PagehoundMobile/blob/main/PRIVACY.md")!

  var body: some View {
    VStack(spacing: 6) {
      Button {
        openURL(Self.url) { accepted in unavailable = !accepted }
      } label: {
        HStack(spacing: 12) {
          if inAccount { Image(decorative: "privacy") }
          Text("Privacy policy").font(inAccount ? .body : .subheadline)
        }.frame(minHeight: 44).contentShape(Rectangle())
      }
      .accessibilityRemoveTraits(.isButton)
      .accessibilityAddTraits(.isLink)
      if unavailable {
        Text("Couldn’t open the policy. Copy this address into a browser.")
        Text(verbatim: Self.url.absoluteString).textSelection(.enabled)
      }
    }
  }
}

private struct SignIn: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  @State private var saved = 0
  @State private var canOpen = false
  @State private var slow = false
  @State private var unsynced = 0
  @State private var server = ""
  @State private var user = ""
  @State private var password = ""
  private enum Input: String {
    case server = "Enter your Pagehound server address."
    case user = "Enter your username."
    case password = "Enter your password."
  }
  @FocusState private var focus: Input?
  @State private var missing: Input?

  private func submit() {
    guard !app.busy, !app.openingLibrary else { return }
    let address = server.trimmingCharacters(in: .whitespacesAndNewlines)
    let name = user.trimmingCharacters(in: .whitespacesAndNewlines)
    missing = address.isEmpty ? .server : name.isEmpty ? .user : password.isEmpty ? .password : nil
    app.error = ""
    focus = missing
    if let missing {
      UIAccessibility.post(notification: .announcement, argument: missing.rawValue)
      return
    }
    app.signIn(address, name, password)
    password = ""
  }

  @ViewBuilder private func issue(_ field: Input) -> some View {
    if missing == field {
      Text(field.rawValue).font(.subheadline).foregroundStyle(palette.ink)
    }
  }

  var body: some View {
    GeometryReader { box in
      ScrollView {
        VStack(alignment: .leading, spacing: 16) {
          Image("Hound").resizable().frame(width: 96, height: 96).clipShape(.rect(cornerRadius: 20))
            .accessibilityHidden(true)
          Text("Pagehound").font(.heading(42)).padding(.bottom, 8)
          if app.restoring {
            if app.busy {
              ProgressView("Opening your library…").frame(maxWidth: .infinity)
                .task {
                  slow = false
                  try? await Task.sleep(for: .seconds(6))
                  if !Task.isCancelled { slow = true }
                }
              if slow && app.openingLibrary {
                Button("Stop loading") { app.pauseRestore() }.frame(maxWidth: .infinity)
              }
            } else {
              Text(app.recovery)
              Button {
                app.retryLibrary()
              } label: {
                Text(app.openingLibrary ? "Retry" : "Reconnect").frame(maxWidth: .infinity)
              }
              .buttonStyle(.borderedProminent).foregroundStyle(palette.paper)
              .buttonBorderShape(.capsule).controlSize(.large)
              if canOpen {
                Button("Open offline library") { app.useDownloads() }.frame(maxWidth: .infinity)
              }
              Button("Sign out") { app.requestExit() }.frame(maxWidth: .infinity)
            }
          } else if app.openingLibrary || app.busy {
            if app.busy {
              ProgressView(app.openingLibrary ? "Loading your library…" : "Signing in…")
                .frame(maxWidth: .infinity)
            } else {
              Text("Your library is still updating. Try again in a moment.")
              Button {
                app.retryLibrary()
              } label: {
                Text("Retry library").frame(maxWidth: .infinity)
              }
              .buttonStyle(.borderedProminent).foregroundStyle(palette.paper)
              .buttonBorderShape(.capsule).controlSize(.large)
            }
            if app.openingLibrary {
              Button("Sign out") { app.logout() }.frame(maxWidth: .infinity).controlSize(.large)
            }
          } else {
            if canOpen {
              Button("Open offline library") { app.useDownloads() }.buttonStyle(.bordered)
                .controlSize(.large)
            }
            if saved > 0 {
              Text(
                "Signing in to another account removes these downloads\(unsynced > 0 ? ". Unsynced places stay with that account." : ".")"
              ).font(.footnote).foregroundStyle(.secondary)
            }
            VStack(alignment: .leading, spacing: 6) {
              Text("Server")
              TextField(
                "", text: $server,
                prompt: Text("Enter your server address").foregroundColor(.secondary)
              )
              .keyboardType(.URL).focused($focus, equals: .server)
              .submitLabel(.next).onSubmit { focus = .user }
              .onChange(of: server) { if missing == .server { missing = nil } }
              .accessibilityLabel("Server")
              issue(.server)
              Text("Username").padding(.top, 8)
              TextField("", text: $user).textContentType(.username)
                .focused($focus, equals: .user).submitLabel(.next).onSubmit { focus = .password }
                .onChange(of: user) { if missing == .user { missing = nil } }
                .accessibilityLabel("Username")
              issue(.user)
              Text("Password").padding(.top, 8)
              SecureField("", text: $password).textContentType(.password)
                .focused($focus, equals: .password).submitLabel(.go).onSubmit(submit)
                .onChange(of: password) { if missing == .password { missing = nil } }
                .accessibilityLabel("Password")
              issue(.password)
            }
            .textFieldStyle(Field()).textInputAutocapitalization(.never).autocorrectionDisabled()
            Button(action: submit) {
              Text("Sign in").frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent).foregroundStyle(palette.paper).buttonBorderShape(
              .capsule
            ).controlSize(.large)
            PrivacyPolicyLink().frame(maxWidth: .infinity)
          }
        }.frame(maxWidth: 380).padding(24).frame(maxWidth: .infinity, minHeight: box.size.height)
      }.background(palette.paper)
    }.task(id: app.busy) {
      guard !app.busy else { return }
      let count = await DeviceStorage.summary()
      let available = await Task.detached { MobileCanOpenSaved(DeviceStorage.root.path) }.value
      guard !Task.isCancelled else { return }
      (saved, unsynced) = count
      canOpen = available
    }
  }
  private struct Field: TextFieldStyle {
    @Environment(\.palette) private var palette
    func _body(configuration: TextField<Self._Label>) -> some View {
      configuration.padding(12).overlay(
        RoundedRectangle(cornerRadius: 10).stroke(palette.ink.opacity(0.35)))
    }
  }
}

extension Artwork {
  init(_ book: Book, in shelf: Shelf?, filters: Filters = Filters()) {
    if filters.scoped {
      self = .scopedCover(id: book.id, generation: book.Generation, branch: filters.branch,
                          scope: filters.scope)
      return
    }
    let mate = book.Pair.isEmpty ? nil : shelf?.book(book.Pair)
    self = .cover(id: book.id, generation: book.Generation, pair: book.Pair,
                  mateGeneration: mate?.Generation ?? "")
  }

  // Called on the artwork queue. The Go store enforces catalog membership,
  // the download grant and the same offline deadline as the saved books.
  func load(_ client: MobileClient, preview: ArtworkLoader.Preview) -> ArtworkLoader.Outcome {
    let id: String, portrait: Bool
    switch self {
    case .cover(let book, _, _, _): (id, portrait) = (book, false)
    case .portrait(let author): (id, portrait) = (author, true)
    case .scopedCover(let id, _, let branch, let scope):
      guard !client.closed(), !client.accessChanged(),
        let data = try? client.coverScoped(id, branch: branch, scope: scope) else {
        return .resolved(nil)
      }
      return .resolved(thumbnail(data))
    }
    guard !client.closed(), !client.accessChanged() else { return .resolved(nil) }
    let disk = client.picture(id, portrait: portrait)
    let cached = disk?.read().flatMap(thumbnail)
    if let cached {
      if disk?.fresh() == true { return .resolved(cached) }
      preview(cached)
    }
    if client.offline() {
      guard !portrait, let data = try? client.cover(id) else { return .resolved(nil) }
      return .resolved(thumbnail(data))
    }
    guard let result = client.fetchPicture(id, portrait: portrait, cached: disk) else {
      return .resolved(nil)
    }
    if result.temporary {
      // Prefer a newer preview to the cover originally saved with a book.
      // Neither fallback should be cached as a fresh server response.
      return .temporary(cached ?? result.data.flatMap(thumbnail))
    }
    guard let data = result.data, let image = thumbnail(data) else { return .resolved(nil) }
    if let disk {
      // Preserve a small server JPEG. Normalize large or non-JPEG sources.
      let jpeg = data.count <= 1024 * 1024 && data.starts(with: [0xff, 0xd8, 0xff])
      if let bytes = jpeg ? data : image.jpegData(compressionQuality: 0.9) { disk.store(bytes) }
    }
    return .resolved(image)
  }
}

struct ArtworkImage<Placeholder: View>: View {
  @EnvironmentObject private var app: Library
  let art: Artwork
  @ViewBuilder let placeholder: () -> Placeholder
  @State private var shown: (key: ArtworkLoader.Key, image: UIImage)?

  var body: some View {
    let loader = app.artwork
    let key = loader.key(art)
    let retained = shown?.key == key ? shown?.image : nil
    ZStack(alignment: .topLeading) {
      if let image = loader.cached(key) ?? retained {
        if case .portrait = art {
          Image(uiImage: image).resizable().scaledToFill()
        } else {
          Image(uiImage: image).resizable().scaledToFit().clipShape(.rect(cornerRadius: 4))
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
        }
      } else {
        placeholder()
      }
    }
    .task(id: key) {
      let image = await loader.image(key, retaining: retained) { preview in
        if loader.key(art) == key { shown = (key, preview) }
      }
      guard !Task.isCancelled, loader.key(art) == key else { return }
      shown = image.map { (key, $0) }
    }
    .onDisappear { shown = nil }
  }
}

struct Cover: View {
  @EnvironmentObject var app: Library
  @Environment(\.browseFilters) private var filters
  let b: Book
  var body: some View {
    Color.clear
      .aspectRatio(b.audio ? 1 : 2 / 3, contentMode: .fit)
      .overlay(alignment: .topLeading) {
        ArtworkImage(art: Artwork(b, in: app.shelf, filters: filters)) {
          Text(b.Title).font(.heading(18)).minimumScaleFactor(0.7).lineLimit(4)
            .foregroundStyle(.white).padding(12)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(Color(red: 0.16, green: 0.29, blue: 0.26))
        }
      }
      .clipShape(.rect(cornerRadius: 4))
      .accessibilityHidden(true)
  }
}

// The parent measures the whole row at its current Dynamic Type size before
// dropping any labels. Keep every icon and its accessible name at either width.
struct ActionIcon: View {
  let title: String, icon: String, side: CGFloat
  let labels: Bool
  var indicator: Color = .clear
  var body: some View {
    HStack(spacing: 6) {
      Image(decorative: icon).renderingMode(.template).resizable().frame(width: side, height: side)
      if labels { Text(title).font(.subheadline.weight(.semibold)).fixedSize() }
    }
    .fixedSize().padding(.horizontal, labels ? 8 : 16).padding(.vertical, 6)
    .background(indicator, in: Capsule())
    .frame(maxWidth: .infinity, minHeight: 56).contentShape(Rectangle())
  }
}

struct BookButtons: View {
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book
  var recent: Book? = nil
  var active: BookMode?
  var prepare: () -> Void = {}
  var unavailable: (() -> Void)? = nil
  @State private var choice: ModeChoice?
  @State private var settings = false
  private var ebook: Book? { s.ebook(b).flatMap { s.Download && $0.ready ? $0 : nil } }
  private var audio: Book? { s.audio(b).flatMap { $0.ready ? $0 : nil } }
  private var listenFirst: Bool {
    guard let a = audio, let e = ebook else { return audio != nil }
    if let recent { return recent.audio }
    return !a.Place.Finished && (e.Place.Finished || a.Place.Updated > e.Place.Updated)
  }
  var body: some View {
    ViewThatFits(in: .horizontal) {
      row(labels: true)
      row(labels: false)
    }.frame(maxWidth: 780)
      .disabled(app.busy || app.blocked)
      .confirmationDialog(
        "Where should \(choice?.mode.rawValue ?? "Read Along") start?",
        isPresented: Binding(get: { choice != nil }, set: { if !$0 { choice = nil } }),
        titleVisibility: .visible, presenting: choice
      ) { request in
        if let text = request.text {
          Button("Start at reading position") { app.openMode(request, using: text) }
        }
        if let audio = request.audio {
          Button("Start at listening position") { app.openMode(request, using: audio) }
        }
      } message: { request in
        Text("Section \((request.ebook.Place.Spine ?? 0) + 1) or \(clock(request.audiobook.Place.Seconds))")
      }
      .sheet(isPresented: $settings) {
        if let e = ebook { ReadAlongSettings(id: e.ID) }
      }
  }
  private func row(labels: Bool) -> some View {
    HStack(spacing: 8) {
      if ebook != nil { button(.read, icon: "read_book", labels: labels) }
      if audio != nil { button(.listen, icon: "headphones", labels: labels) }
      if ebook != nil && audio != nil { button(.along, icon: "narration", labels: labels) }
    }
  }
  private func button(_ mode: BookMode, icon: String, labels: Bool) -> some View {
    let primary = active ?? (listenFirst ? BookMode.listen : .read)
    return FormatButton(title: mode.rawValue, icon: icon, labels: labels, primary: mode == primary) {
      guard mode != active else { return }
      if mode == .along, let e = ebook, app.client?.canFollow(e.id) != true {
        if let unavailable { unavailable() } else { settings = true }
        return
      }
      prepare()
      if let e = ebook, let a = audio {
        app.switchMode(mode, from: active, ebook: e, audiobook: a) { choice = $0 }
      } else if let e = ebook { app.read(e) }
      else if let a = audio { app.listen(a) }
    }.accessibilityAddTraits(active == mode ? .isSelected : [])
  }
}

struct FormatButton: View {
  @Environment(\.palette) private var palette
  let title: String
  let icon: String
  let labels: Bool
  var primary = false
  let action: () -> Void
  var body: some View {
    Button(action: action) {
      ActionIcon(title: title, icon: icon, side: icon == "narration" ? 28 : 24, labels: labels)
        .foregroundStyle(primary ? palette.paper : palette.spruce)
        .background(
          primary ? palette.spruce : palette.spruce.opacity(0.10), in: .rect(cornerRadius: 16)
        )
        .contentShape(Rectangle())
    }.buttonStyle(.plain).accessibilityLabel(title)
      .contextMenu {
        Button(title, icon: icon == "narration" ? "narration_menu" : icon, action: action)
      }
  }
}

private struct RelatedShelf: Decodable, Identifiable {
  let Kind, Group, Name, Heading: String
  let Books: [Tile]
  var id: String { Kind + Group }
}

private struct RelatedBooks: View {
  @EnvironmentObject var app: Library
  @Environment(\.palette) var palette
  let s: Shelf, b: Book
  @State private var rows: [RelatedShelf]?
  @ScaledMetric private var width: CGFloat = 116
  var body: some View {
    ForEach(rows ?? []) { row in
      VStack(alignment: .leading, spacing: 12) {
        if row.Kind == "Books" {
          Text(row.Heading).font(.heading(23))
        } else {
          Button {
            app.path.append(.group(row.Kind, row.Group, row.Name, s.filters))
          } label: {
            HStack {
              Text(row.Heading).font(.heading(23)).foregroundStyle(palette.ink)
                .multilineTextAlignment(.leading)
              Spacer()
              Image(systemName: "chevron.right").font(.subheadline.weight(.semibold))
            }.frame(minHeight: 44).contentShape(Rectangle())
          }.accessibilityHint("Show all")
        }
        ScrollView(.horizontal, showsIndicators: false) {
          LazyHStack(alignment: .top, spacing: 16) {
            ArtworkTiles(rows: row.Books) { tile in
              if let other = s.book(tile.ID) {
                let detail = tile.Number.isEmpty ? other.byline : "Book " + tile.Number
                Button {
                  app.path.append(.detail(other.id, s.filters))
                } label: {
                  VStack(alignment: .leading, spacing: 5) {
                    Cover(b: other).frame(height: min(width, 176) * 1.5, alignment: .bottom)
                      .padding(.bottom, 4)
                    Text(other.Title).font(.heading(17)).lineLimit(2).multilineTextAlignment(
                      .leading)
                    BookByline(tile: tile, text: detail, compact: true)
                  }.frame(width: min(width, 176), alignment: .leading).contentShape(Rectangle())
                }.buttonStyle(.plain).accessibilityLabel(other.Title)
                  .accessibilityValue([tile.formats, detail].filter { !$0.isEmpty }.joined(separator: ", "))
              }
            }
          }
        }
      }
    }
    if rows?.isEmpty == true, let audio = s.audio(b), audio.ready, let chapters = audio.Chapters,
      !chapters.isEmpty
    {
      DisclosureGroup {
        ForEach(chapters.indices, id: \.self) { i in
          let ch = chapters[i]
          Button(ch.Title.isEmpty ? "Chapter \(i+1)" : ch.Title) { app.listen(audio, at: ch.Start) }
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        }
      } label: {
        Label("Chapters", image: "contents")
      }
    }
    Color.clear.frame(height: 0).task(id: app.revision) {
      guard let c = app.client else { return }
      let key = b.ID
      let filters = s.filters
      let result = await Task.detached(priority: .userInitiated) {
        c.relatedScoped(key, branch: filters.branch, scope: filters.scope)
      }.value
      guard !Task.isCancelled, app.client === c else { return }
      rows = try? JSONDecoder().decode([RelatedShelf].self, from: Data(result.utf8))
    }
  }
}

private enum BookPanel: String, Identifiable {
  case downloads = "Downloads"
  case matching = "Read Along settings"
  var id: String { rawValue }
}

private struct RatedCover: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let b: Book

  private var stars: some View {
    HStack(spacing: 4) {
      ForEach(1...5, id: \.self) { value in
        Image(systemName: value <= b.Rating ? "star.fill" : "star")
          .font(.system(size: 17, weight: .medium))
          .foregroundStyle(value <= b.Rating ? palette.spruce : palette.ink.opacity(0.62))
          .frame(width: 20)
      }
    }.frame(maxWidth: .infinity, minHeight: 44).contentShape(Rectangle())
  }

  var body: some View {
    VStack(spacing: 0) {
      Cover(b: b)
      if app.offline {
        if b.Rating > 0 {
          stars.accessibilityElement().accessibilityLabel("Your rating")
            .accessibilityValue("\(b.Rating) of 5 stars")
        }
      } else {
        Menu {
          ForEach(1...5, id: \.self) { value in
            let title = value == 1 ? "1 star" : "\(value) stars"
            Button {
              app.noteUse()
              if value != b.Rating { app.edit(b, "rating", time: Double(value)) }
            } label: {
              if value == b.Rating {
                Label(title, systemImage: "checkmark")
              } else {
                Text(title)
              }
            }.accessibilityAddTraits(value == b.Rating ? .isSelected : [])
          }
          if b.Rating > 0 {
            Divider()
            Button("Clear rating", icon: "clear_rating") {
              app.noteUse()
              app.edit(b, "rating", time: 0)
            }
          }
        } label: {
          stars
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Your rating")
        .accessibilityValue(b.Rating == 0 ? "Not rated" : "\(b.Rating) of 5 stars")
        .disabled(app.blocked || app.busy)
      }
    }.frame(width: 116)
  }
}

struct EditionRow: Decodable, Identifiable {
  let ID, Format, Detail: String
  var id: String { self.ID }
}

// A book can have several files. Each opens on its own page, with its own
// place, downloads and companion. The ones on this page already do nothing.
private struct Editions: View {
  @EnvironmentObject var app: Library
  @Environment(\.palette) private var palette
  let shelf: Shelf
  let files: [EditionRow]
  let here: Set<String>
  var body: some View {
    VStack(alignment: .leading, spacing: 4) {
      Text("Editions").font(.heading(22)).accessibilityAddTraits(.isHeader)
      ForEach(files) { row in
        // A filter hides some of them. They open under All books.
        if let book = shelf.Items.book(row.ID) {
          if here.contains(row.ID) {
            line(row, book, opens: false).accessibilityElement(children: .combine)
          } else {
            Button {
              app.path.append(.detail(row.ID, shelf.book(row.ID) == nil ? Filters() : shelf.filters))
            } label: {
              line(row, book, opens: true)
            }.buttonStyle(.plain).accessibilityLabel(row.Format).accessibilityValue(row.Detail)
          }
        }
      }
    }
  }
  private func line(_ row: EditionRow, _ book: Book, opens: Bool) -> some View {
    HStack(spacing: 12) {
      Cover(b: book).frame(width: 36).accessibilityHidden(true)
        .environment(\.browseFilters, shelf.book(row.ID) == nil ? Filters() : shelf.filters)
      VStack(alignment: .leading, spacing: 2) {
        Text(row.Format).font(.subheadline.weight(.semibold))
        Text(row.Detail).font(.subheadline).foregroundStyle(.secondary)
      }
      Spacer(minLength: 0)
      if opens {
        Image(systemName: "chevron.right").font(.footnote).foregroundStyle(palette.spruce)
      }
    }.frame(minHeight: 60).contentShape(Rectangle())
  }
}

struct Details: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  let b: Book
  @Environment(\.dynamicTypeSize) private var typeSize
  @State private var panel: BookPanel?
  @State private var expanded = false
  @State private var synopsis = ""
  @State private var displayedSource: String?
  @State private var alert = ""
  private var ebook: Book? { s.ebook(b) }
  private var audio: Book? { s.audio(b) }
  @State private var files: [EditionRow]?
  @State private var sharing: [String: [SharingAction]] = [:]
  private var editions: [Book] { [ebook, audio].compactMap { $0 } }
  private var personal: Bool { editions.contains(where: \.personal) }
  @State private var joining = false
  @State private var query = ""
  @State private var confirm = false
  var body: some View {
    ScrollView {
      VStack(alignment: .leading, spacing: 18) {
        let layout =
          typeSize.isAccessibilitySize
          ? AnyLayout(VStackLayout(alignment: .leading, spacing: 16))
          : AnyLayout(HStackLayout(alignment: .top, spacing: 20))
        layout {
          RatedCover(b: b)
          VStack(alignment: .leading, spacing: 8) {
            Text(b.Title).font(.heading(28)).fixedSize(horizontal: false, vertical: true)
            Text(b.byline).foregroundStyle(.secondary)
            if personal {
              let formats = editions.filter(\.personal).map { $0.format.lowercased() }
              Text("Private " + formats.joined(separator: " and ")).font(.subheadline)
            }
            if !b.Series.isEmpty {
              Text(b.Series + (b.Number.isEmpty ? "" : " · Book " + b.Number)).font(.subheadline)
                .foregroundStyle(.secondary)
            }
            if let a = audio, a.Place.Seconds > 0, !a.Place.Finished {
              Text(a.location).font(.subheadline).foregroundStyle(palette.spruce)
            }
          }.frame(
            maxWidth: .infinity,
            minHeight: typeSize.isAccessibilitySize ? nil : (b.audio ? 116 : 174),
            alignment: .leading
          ).layoutPriority(1)
        }
        if audio?.ready == true || s.Download && ebook?.ready == true {
          BookButtons(s: s, b: b, unavailable: { panel = .matching })
        } else if app.offline {
          Text("Connect to read or listen.").foregroundStyle(.secondary)
        }
        if let files, !files.isEmpty {
          Editions(shelf: s, files: files, here: Set([b.ID] + editions.map(\.ID)))
        } else if files != nil, b.personal, s.book(b.Pair) == nil,
          let companion = s.Items.book(b.Pair), !companion.personal {
          Button("View \(companion.format.lowercased()) in \(s.name(of: companion))") {
            app.path.append(.detail(companion.ID))
          }
        }
        if !app.offline { PlaceDecision(s: s, b: b) }
        if !s.Download && ebook != nil && !app.offline {
          Text(
            "Reading requires download permission on Pagehound. Ask the server administrator for access."
          )
        }
        if !alert.isEmpty { Button(alert) { app.path.append(.downloads) } }
        if !app.offline, let e = ebook, let a = audio, let job = e.Analysis, job.State == "failed" {
          VStack(alignment: .leading, spacing: 4) {
            Text("Read Along").font(.heading(21))
            Text(job.status)
            AnalysisCommands(s: s, e: e, a: a, compact: true)
          }
        }
        if displayedSource == b.Description && !synopsis.isEmpty {
          let preview = !expanded && synopsis.count > 190
          VStack(alignment: .leading, spacing: 2) {
            Text(
              verbatim: preview ? synopsis.replacingOccurrences(of: "\n\n", with: " ") : synopsis
            ).font(
              .custom("Literata-Regular", size: 16)
            ).lineSpacing(5)
              .lineLimit(preview ? 4 : nil)
            if synopsis.count > 190 {
              Button(expanded ? "Less" : "More") { expanded.toggle() }.frame(minHeight: 44)
            }
          }
        }
        if !app.offline { bookmarks }
        RelatedBooks(s: s, b: b)
        if !app.offline || editions.contains(where: { $0.supportsProgress(with: s.Items.book($0.Pair)) }) {
          Divider()
          Organize(s: s, b: b, actions: sharing)
          if !app.offline && !s.hasScopes && s.Manage { pairing }
        }
      }.padding(20).frame(maxWidth: 820)
    }.frame(maxWidth: .infinity).background(palette.paper)
      .task(id: [String(app.clientEpoch)] + editions.map(\.ID)) { await loadSharing() }
      .task(id: [String(app.clientEpoch), String(app.revision), b.ID]) {
        guard let c = app.client else { return }
        let id = b.ID
        let text = await Task.detached { c.editions(id) }.value
        guard !Task.isCancelled, app.client === c else { return }
        files = (try? JSONDecoder().decode([EditionRow].self, from: Data(text.utf8))) ?? []
      }
      .task(id: b.Description) {
        let raw = b.Description
        guard raw != displayedSource else { return }
        let cleaned = await Task.detached { MobileDescriptionText(raw) }.value
        guard !Task.isCancelled else { return }
        displayedSource = raw
        expanded = false
        synopsis = cleaned
      }
      .toolbar {
        let shareable = editions.filter { sharing[$0.ID]?.contains(.share) == true }
        let saves = s.Download && editions.contains(where: \.ready)
        if saves || !shareable.isEmpty || (ebook != nil && audio != nil && !app.offline) {
          ToolbarItem(placement: .topBarTrailing) {
            Menu {
              ForEach(shareable) { book in
                SharingCommands(book: book, actions: [.share], inMenu: true)
              }
              if saves {
                Button("Downloads", icon: "downloads") { panel = .downloads }
              }
              if ebook != nil && audio != nil && !app.offline {
                Button(BookPanel.matching.rawValue, icon: "narration_menu") { panel = .matching }
              }
            } label: {
              Image(systemName: "ellipsis.circle")
            }.accessibilityLabel("Book options")
          }
        }
      }
      .sheet(item: $panel) { selected in
        if selected == .matching, let e = ebook {
          ReadAlongSettings(id: e.ID)
        } else {
          NavigationStack {
            ScrollView {
              DownloadPanel(id: b.ID).padding(20).frame(maxWidth: 700, alignment: .leading)
            }.frame(maxWidth: .infinity).background(palette.paper).navigationTitle(selected.rawValue)
              .navigationBarTitleDisplayMode(.inline).toolbar { Button("Done") { panel = nil } }
          }.statusBarPaper(palette.paper).presentationDetents([.medium, .large])
        }
      }.task(id: [String(app.clientEpoch), b.ID]) {
        guard s.Download, let c = app.client else { return }
        let key = b.ID
        while !Task.isCancelled && c === app.client {
          alert = await Task.detached { c.downloadAlert(key) }.value
          do { try await Task.sleep(for: .seconds(3)) } catch { return }
        }
      }
  }
  private func loadSharing() async {
    sharing = [:]
    guard s.PrivateLibrariesV1 == true, s.hasScopes, let c = app.client, !c.offline() else { return }
    for edition in editions {
      let key = edition.ID
      do {
        let available: [String]
        if let actions = edition.SharingActions {
          available = actions
        } else {
          available = try await Task.detached {
            var error: NSError?
            let value = c.sharingActions(key, error: &error)
            if let error { throw error }
            return try JSONDecoder().decode([String].self, from: Data(value.utf8))
          }.value
        }
        guard !Task.isCancelled, app.client === c, !app.recheckAccess(c) else { return }
        sharing[key] = available.compactMap(SharingAction.init(rawValue:)).filter {
          $0 != .share || s.UploadOptions?.shared.isEmpty == false
        }
      } catch {
        guard !Task.isCancelled, app.client === c else { return }
        if c.closed() || c.accessChanged() { app.fail(c, error) }
      }
    }
  }

  @ViewBuilder var bookmarks: some View {
    let books = [s.ebook(b), s.audio(b)].compactMap { $0 }
    ForEach(books) { book in UndoMark(book: book) }
    if books.contains(where: { !($0.Bookmarks ?? []).isEmpty }) {
      Text("Bookmarks").font(.heading(25))
      ForEach(books) { book in
        ForEach(book.Bookmarks ?? [], id: \.ID) { m in
          HStack {
            Button {
              if book.audio { app.listen(book, at: m.Seconds) } else { app.read(book, at: m) }
            } label: {
              Text(book.audio ? (m.Label.isEmpty ? clock(m.Seconds) : m.Label) : m.label)
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading).contentShape(
                  Rectangle())
            }.disabled(!book.audio && (!s.Download || m.Spine == nil))
            NoteActions(book: book, m: m, notes: s.BookmarkNotes)
          }
        }
      }
    }
  }
  @ViewBuilder var pairing: some View {
    if b.Pair.isEmpty {
      if joining {
        Button("Cancel") { joining = false }
      } else {
        Button("Join editions", icon: "link_editions") { joining = true }
      }
      if joining {
        TextField("Find an edition", text: $query).textFieldStyle(.roundedBorder)
        ForEach(
          s.Items.filter {
            s.includes($0) && $0.Pair.isEmpty && $0.audio != b.audio
              && (query.isEmpty || $0.Title.localizedCaseInsensitiveContains(query))
          }
        ) { other in
          Button("Join with \(other.Title) by \(other.Author)") {
            app.edit(b, "join", other.id, companion: other)
            joining = false
          }
        }
      }
    } else {
      Button("Separate editions", icon: "unlink_editions") { confirm = true }.confirmationDialog(
        "Separate these editions for the whole library?", isPresented: $confirm,
        titleVisibility: .visible
      ) {
        Button("Separate editions", role: .destructive) { app.edit(b, "separate") }
      }
    }
  }
}

struct FollowPicker: View {
  let title: String
  @Binding var selection: String
  var body: some View {
    LabeledContent(title) {
      Picker(title, selection: $selection) {
        Text("Ask me").tag("ask")
        Text("Keep together").tag("together")
        Text("Keep separate").tag("apart")
      }.labelsHidden().accessibilityLabel(title).pickerStyle(.menu)
        .accessibilityIdentifier(title == "This book" ? "book-follow" : "account-follow")
    }.frame(minHeight: 44)
  }
}

private struct ReadAlongSettings: View {
  @Environment(\.palette) private var palette
  @Environment(\.dismiss) private var dismiss
  @EnvironmentObject var app: Library
  let id: String

  var body: some View {
    NavigationStack {
      ScrollView {
        if let shelf = app.shelf, let e = shelf.book(id), let a = shelf.audio(e) {
          VStack(alignment: .leading, spacing: 12) {
            if let help = app.client?.narrationHelp(e.ID), !help.isEmpty,
               e.Analysis == nil || !e.MapID.isEmpty || e.Analysis?.State == "canceled" || app.offline {
              Text(help)
            }
            if !app.offline {
              if let job = e.Analysis {
                Text(job.status).font(.headline)
                if ["running", "paused"].contains(job.State) {
                  HStack {
                    ProgressView(value: Double(job.Progress), total: 100)
                    Text("\(job.Progress)%")
                  }
                }
                if !job.Note.isEmpty && job.Note != job.status { Text(job.Note).foregroundStyle(.secondary) }
              }
              AnalysisCommands(s: shelf, e: e, a: a)
              if !e.MapID.isEmpty {
                FollowPicker(title: "This book", selection: Binding(
                  get: { e.Follow }, set: { app.edit(e, "follow", $0) }))
              }
            }
            if !app.error.isEmpty { Text(app.error).foregroundStyle(.red) }
          }.padding(20).frame(maxWidth: 700, alignment: .leading)
            .task(id: e.Analysis?.State) {
              guard !app.offline else { return }
              while ["running", "queued", "requested", "paused", "stopping"].contains(e.Analysis?.State ?? "") {
                do { try await Task.sleep(for: .seconds(6)) } catch { return }
                app.poll(id)
              }
            }
        }
      }.frame(maxWidth: .infinity).background(palette.paper)
        .navigationTitle(BookPanel.matching.rawValue).navigationBarTitleDisplayMode(.inline)
        .toolbar { Button("Done") { dismiss() } }
    }.statusBarPaper(palette.paper).presentationDetents([.medium, .large])
  }
}

struct AnalysisCommands: View {
  @EnvironmentObject var app: Library
  let s: Shelf, e: Book, a: Book
  var compact = false
  var done: () -> Void = {}
  @State private var cancellation: Book?
  private var actions: [String] {
    let job = e.Analysis
    let all = analysisActions(state: job?.State, cause: job?.Cause, canAnalyze: s.Analyze,
                              privatePair: e.personal || a.personal, canCancel: job?.CanCancel)
    if !compact { return all }
    if all.contains("cancel") { return ["cancel"] }
    return job?.State == "failed" ? Array(all.prefix(1)) : []
  }
  private func icon(_ op: String) -> String {
    switch op {
    case "again": return "refresh"
    case "retry": return "retry"
    case "approve": return "finished"
    case "pause": return "pause"
    case "resume": return "resume"
    case "cancel": return "stop_analysis"
    default: return "narration_menu"
    }
  }
  private func label(_ op: String) -> String {
    switch op {
    case "start": return s.Analyze ? "Analyze editions" : "Request analysis"
    case "again": return s.Analyze ? "Analyze again" : "Request analysis again"
    case "cancel": return e.Analysis?.cancellation ?? "Cancel analysis"
    default: return op.capitalized
    }
  }
  private var question: String {
    if cancellation?.Analysis?.State == "requested" { return "Cancel this Read Along request?" }
    return e.personal || a.personal ? "Cancel this analysis?" : "Cancel analysis for everyone?"
  }
  var body: some View {
    ForEach(actions, id: \.self) { op in
      Button(label(op), icon: icon(op)) {
        if op == "cancel" { cancellation = e } else { app.edit(e, "analysis", op, done: done) }
      }.frame(minHeight: 44).disabled(app.busy || app.blocked)
    }.alert(
      question, isPresented: Binding(get: { cancellation != nil }, set: { if !$0 { cancellation = nil } }),
      presenting: cancellation
    ) { observed in
      Button("Keep", role: .cancel) {}
      Button(observed.Analysis?.cancellation ?? "Cancel analysis", role: .destructive) {
        app.edit(observed, "analysis", "cancel", done: done)
      }
    }
  }
}
