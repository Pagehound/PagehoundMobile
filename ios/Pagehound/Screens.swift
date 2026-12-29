import Mobile
import SwiftUI

extension Font {
  static func heading(_ size: CGFloat) -> Font {
    .custom("SourceSerif4Roman-Regular", size: size, relativeTo: .title2)
  }
}

extension EnvironmentValues {
  @Entry var openServerTools: (String) -> Void = { _ in }
  @Entry var actionColumns = 1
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
  let sceneID: String
  @ObservedObject var appearance: Appearance
  @Environment(\.colorScheme) private var system
  var palette: Paint { appearance.palette(appearance.dark(system)) }
  @EnvironmentObject var app: Library
  var body: some View {
    NavigationStack(path: $app.path) {
      Group {
        if let shelf = app.shelf, let client = app.client {
          Browser(s: shelf).id(ObjectIdentifier(client))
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
          case .detail(let id):
            if let b = shelf.book(id) { Details(s: shelf, b: b) }
          case .player:
            PlayerScreen(s: shelf, audio: app.audio)
          case .reader(let id, let spine, let paragraph, let jump):
            if let b = shelf.book(id), let c = app.client {
              Reader(
                s: shelf, b: b, audio: app.audio, c: c, index: spine, paragraph: paragraph,
                saveJump: jump)
            }
          }
        }
      }
    }
    .safeAreaInset(edge: .top, spacing: 0) {
      if !app.error.isEmpty {
        VStack(alignment: .leading, spacing: 4) {
          Text([app.error, app.unconfirmed].filter { !$0.isEmpty }.joined(separator: " "))
            .foregroundStyle(.red)
          if app.blocked {
            ViewThatFits(in: .horizontal) {
              HStack(spacing: 16) { recoveryActions }.fixedSize(horizontal: true, vertical: false)
              VStack(alignment: .leading) { recoveryActions }
            }.disabled(app.busy)
              .task(id: app.blocked) {
                guard let client = app.client else { return }
                let available = await Task.detached { client.hasDownloads() }.value
                if app.client === client { savedBooks = available }
              }.onDisappear { savedBooks = false }
          } else {
            Button("Dismiss") { app.error = "" }.frame(minHeight: 44)
          }
        }.frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal).background(
          palette.paper)
      }
    }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      switch app.path.last {
      case .player, .reader: EmptyView()
      default:
        if let shelf = app.shelf { MiniPlayer(s: shelf, audio: app.audio) }
      }
    }
    .statusBarPaper(palette.paper)
    .foregroundStyle(palette.ink)
    .tint(palette.spruce)
    .environment(\.openServerTools, { app.tools($0, owner: sceneID) })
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
      "Sign out and remove downloads?\(app.pendingCount>0 ? " Unsynced places will be lost." : "")",
      isPresented: $app.confirmExit, titleVisibility: .visible
    ) {
      Button("Sign out and remove downloads", role: .destructive) { app.logout(erase: true) }
      if app.pendingCount > 0 && app.client != nil {
        Button("Review places") { app.path.append(.downloads) }
      }
      Button("Cancel", role: .cancel) {}
    }
    .alert(
      app.offline ? "Leave without saving this place?" : "Open downloads without saving?",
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
      Button("Open downloads") { app.useDownloads() }.frame(minHeight: 44)
    }
    Button("Discard and refresh") { app.reload() }.frame(minHeight: 44)
  }
}

struct PrivacyPolicyLink: View {
  @Environment(\.openURL) private var openURL
  @State private var unavailable = false
  private static let url = URL(string: "https://github.com/Pagehound/PagehoundMobile/blob/main/PRIVACY.md")!

  var body: some View {
    VStack(spacing: 6) {
      Button {
        openURL(Self.url) { accepted in unavailable = !accepted }
      } label: {
        Text("Privacy policy").font(.subheadline).frame(minHeight: 44).contentShape(Rectangle())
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
                Button("Open downloads") { app.useDownloads() }.frame(maxWidth: .infinity)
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
            if saved > 0 {
              if canOpen {
                Button("Open downloads") { app.useDownloads() }.buttonStyle(.bordered).controlSize(
                  .large)
              }
              Text(
                "Signing in to another account removes these downloads\(unsynced>0 ? " and any unsynced places" : "")."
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
          }
          PrivacyPolicyLink().frame(maxWidth: .infinity)
        }.frame(maxWidth: 380).padding(24).frame(maxWidth: .infinity, minHeight: box.size.height)
      }.background(palette.paper)
    }.task(id: app.busy) {
      guard !app.busy else { return }
      let count = await DeviceStorage.summary()
      let available = await Task.detached { MobileCanOpenDownloads(DeviceStorage.root.path) }.value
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
  init(_ book: Book, in shelf: Shelf?) {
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
    }
    guard !client.closed() else { return .resolved(nil) }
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
    let retained = shown?.key.session == key.session && shown?.key.art == art ? shown?.image : nil
    ZStack(alignment: .topLeading) {
      if let image = loader.cached(key) ?? retained {
        Image(uiImage: image).resizable().scaledToFill()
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
  let b: Book
  var body: some View {
    Color(red: 0.16, green: 0.29, blue: 0.26)
      .aspectRatio(b.audio ? 1 : 2 / 3, contentMode: .fit)
      .overlay(alignment: .topLeading) {
        ArtworkImage(art: Artwork(b, in: app.shelf)) {
          Text(b.Title).font(.heading(18)).minimumScaleFactor(0.7).lineLimit(4).foregroundStyle(
            .white
          ).padding(12)
        }
      }
      .clipShape(.rect(cornerRadius: 4))
      .accessibilityHidden(true)
  }
}

// Reserve room for the longest name in every equal-width cell. Only the label
// changes on resize, so a button's action and any open dialog keep their state.
struct ActionIcon: View {
  @Environment(\.actionColumns) private var columns
  @ScaledMetric(relativeTo: .subheadline) private var titleWidth: CGFloat = 90
  let title: String, icon: String, side: CGFloat
  var indicator: Color = .clear
  var body: some View {
    let image = Image(decorative: icon).renderingMode(.template).resizable()
      .frame(width: side, height: side)
    ViewThatFits(in: .horizontal) {
      HStack(spacing: 8) {
        image
        Text(title).font(.subheadline.weight(.semibold)).fixedSize()
      }
      .padding(.horizontal, 12).padding(.vertical, 6)
      .background(indicator, in: Capsule())
      .frame(minWidth: max(480 / CGFloat(columns), 64 + titleWidth))
      image.frame(width: 60, height: 36).background(indicator, in: Capsule())
    }
    .frame(minWidth: 0, maxWidth: .infinity, minHeight: 56).contentShape(Rectangle())
  }
}

struct BookButtons: View {
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book
  var recent: Book? = nil
  var unavailable: (() -> Void)? = nil
  private var ebook: Book? { s.Download ? s.ebook(b) : nil }
  private var audio: Book? { s.audio(b) }
  private var listenFirst: Bool {
    guard let a = audio, let e = ebook else { return audio != nil }
    if let recent { return recent.audio }
    return !a.Place.Finished && (e.Place.Finished || a.Place.Updated > e.Place.Updated)
  }
  var body: some View {
    let along = ebook.map { unavailable != nil || app.client?.canFollow($0.id) == true } == true
      && audio != nil
    let count = [ebook != nil, audio != nil, along].filter { $0 }.count
    HStack(spacing: 12) {
      if let e = ebook {
        FormatButton(title: "Read", icon: "read_book", primary: !listenFirst) { app.read(e) }
      }
      if let a = audio {
        FormatButton(title: "Listen", icon: "headphones", primary: listenFirst) { app.listen(a) }
      }
      if let e = ebook, let a = audio, along {
        Narration(
          e: e, a: a, switching: false,
          unavailable: unavailable ?? { app.path.append(.detail(b.id)) })
      }
    }.environment(\.actionColumns, max(1, count)).frame(maxWidth: 640)
  }
}

struct FormatButton: View {
  @Environment(\.palette) private var palette
  let title: String
  let icon: String
  var primary = false
  let action: () -> Void
  var body: some View {
    Button(action: action) {
      ActionIcon(title: title, icon: icon, side: icon == "narration" ? 32 : 28)
        .foregroundStyle(primary ? palette.paper : palette.spruce)
        .background(
          primary ? palette.spruce : palette.spruce.opacity(0.10), in: .rect(cornerRadius: 16)
        )
        .contentShape(Rectangle())
    }.buttonStyle(.plain).accessibilityLabel(title)
      .contextMenu { Button(title, action: action) }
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
            app.path.append(.group(row.Kind, row.Group, row.Name, Filters()))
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
                Button {
                  app.path.append(.detail(other.id))
                } label: {
                  VStack(alignment: .leading, spacing: 5) {
                    Cover(b: other).frame(height: min(width, 176) * 1.5, alignment: .bottom)
                      .padding(.bottom, 4)
                    Text(other.Title).font(.heading(17)).lineLimit(2).multilineTextAlignment(
                      .leading)
                    Text(tile.Number.isEmpty ? other.byline : "Book " + tile.Number)
                      .font(.footnote).foregroundStyle(.secondary).lineLimit(2)
                      .multilineTextAlignment(.leading)
                  }.frame(width: min(width, 176), alignment: .leading).contentShape(Rectangle())
                }.buttonStyle(.plain).accessibilityLabel(other.Title)
                  .accessibilityValue(tile.Number.isEmpty ? other.byline : "Book " + tile.Number)
              }
            }
          }
        }
      }
    }
    if rows?.isEmpty == true, let audio = s.audio(b), let chapters = audio.Chapters,
      !chapters.isEmpty
    {
      DisclosureGroup("Chapters") {
        ForEach(chapters.indices, id: \.self) { i in
          let ch = chapters[i]
          Button(ch.Title.isEmpty ? "Chapter \(i+1)" : ch.Title) { app.listen(audio, at: ch.Start) }
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        }
      }
    }
    Color.clear.frame(height: 0).task(id: app.revision) {
      guard let c = app.client else { return }
      let key = b.ID
      let result = await Task.detached(priority: .userInitiated) { c.related(key) }.value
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

  var body: some View {
    VStack(spacing: 0) {
      Cover(b: b)
      if !app.offline {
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
            Button("Clear rating") {
              app.noteUse()
              app.edit(b, "rating", time: 0)
            }
          }
        } label: {
          HStack(spacing: 4) {
            ForEach(1...5, id: \.self) { value in
              Image(systemName: value <= b.Rating ? "star.fill" : "star")
                .font(.system(size: 17, weight: .medium))
                .foregroundStyle(value <= b.Rating ? palette.spruce : palette.ink.opacity(0.62))
                .frame(width: 20)
            }
          }.frame(maxWidth: .infinity, minHeight: 44).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Your rating")
        .accessibilityValue(b.Rating == 0 ? "Not rated" : "\(b.Rating) of 5 stars")
        .disabled(app.blocked || app.busy)
      }
    }.frame(width: 116)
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
        BookButtons(s: s, b: b, unavailable: { panel = .matching })
        if !app.offline { PlaceDecision(s: s, b: b) }
        if !s.Download && ebook != nil {
          Text(
            "Reading requires download permission on Pagehound. Ask the server administrator for access."
          )
        }
        if !alert.isEmpty { Button(alert) { app.path.append(.downloads) } }
        if !app.offline && ebook?.Analysis?.State == "failed" {
          Button("Read Along needs attention") { panel = .matching }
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
        if !app.offline {
          Divider()
          Organize(s: s, b: b)
          if s.Manage { pairing }
        }
      }.padding(20).frame(maxWidth: 820)
    }.frame(maxWidth: .infinity).background(palette.paper)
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
        if s.Download || (ebook != nil && audio != nil && !app.offline) {
          ToolbarItem(placement: .topBarTrailing) {
            Menu {
              if s.Download {
                Button { panel = .downloads } label: { Label("Downloads", image: "downloads") }
              }
              if ebook != nil && audio != nil && !app.offline {
                Button { panel = .matching } label: {
                  Label(BookPanel.matching.rawValue, image: "narration")
                }
              }
            } label: {
              Image(systemName: "ellipsis.circle")
            }.accessibilityLabel("Book options")
          }
        }
      }
      .sheet(item: $panel) { selected in
        NavigationStack {
          ScrollView {
            VStack(alignment: .leading, spacing: 16) {
              if selected == .downloads {
                DownloadPanel(id: b.ID)
              } else if let a = audio, let e = ebook {
                if let help = app.client?.narrationHelp(e.ID), !help.isEmpty { Text(help) }
                if !app.offline { Analysis(s: s, e: e, a: a) }
              }
            }.padding(20).frame(maxWidth: 700, alignment: .leading)
          }.frame(maxWidth: .infinity).background(palette.paper).navigationTitle(selected.rawValue)
            .navigationBarTitleDisplayMode(.inline).toolbar { Button("Done") { panel = nil } }
        }.statusBarPaper(palette.paper).presentationDetents([.medium, .large])
      }.task(id: b.ID) {
        guard s.Download, let c = app.client else { return }
        let key = b.ID
        while !Task.isCancelled && c === app.client {
          alert = await Task.detached { c.downloadAlert(key) }.value
          do { try await Task.sleep(for: .seconds(3)) } catch { return }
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
      Button(joining ? "Cancel" : "Join editions") { joining.toggle() }
      if joining {
        TextField("Find an edition", text: $query).textFieldStyle(.roundedBorder)
        ForEach(
          s.works.filter {
            $0.Pair.isEmpty && $0.audio != b.audio
              && (query.isEmpty || $0.Title.localizedCaseInsensitiveContains(query))
          }
        ) { other in
          Button("Join with \(other.Title) by \(other.Author)") {
            app.edit(b, "join", other.id)
            joining = false
          }
        }
      }
    } else {
      Button("Separate editions") { confirm = true }.confirmationDialog(
        "Separate these editions for the whole library?", isPresented: $confirm,
        titleVisibility: .visible
      ) {
        Button("Separate editions", role: .destructive) { app.edit(b, "separate") }
      }
    }
  }
}

private struct Analysis: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  let e: Book
  let a: Book
  @State private var cancelJob = false
  var actions: [String] {
    switch e.Analysis?.State {
    case nil, "canceled": return ["start"]
    case "running", "queued": return ["pause", "cancel"]
    case "paused": return ["resume", "cancel"]
    case "requested": return ["approve", "cancel"]
    case "failed": return e.Analysis?.Cause == "mismatch" ? ["again"] : ["retry", "again"]
    case "complete": return ["again"]
    default: return []
    }
  }
  var body: some View {
    VStack(alignment: .leading, spacing: 12) {

      if let j = e.Analysis, j.State != "complete" {
        Text(
          [
            "complete": "Analysis complete", "requested": "Awaiting approval",
            "running": "Preparing Read Along",
          ][j.State] ?? j.State.capitalized)
        if ["running", "paused"].contains(j.State) {
          HStack {
            ProgressView(value: Double(j.Progress), total: 100)
            Text("\(j.Progress)%")
          }
        }
        if !j.Note.isEmpty { Text(j.Note).foregroundStyle(.secondary) }
      }
      VStack(alignment: .leading, spacing: 16) {
        ForEach(actions.filter { s.Analyze || ["start", "again"].contains($0) }, id: \.self) { op in
          Button(
            [
              "start": s.Analyze ? "Analyze editions" : "Request analysis",
              "again": "Analyze again",
            ][op] ?? op.capitalized
          ) {
            if op == "cancel" { cancelJob = true } else { app.edit(e, "analysis", op) }
          }
        }
      }
      if !e.MapID.isEmpty {
        Text("When switching formats")
        Picker(
          "When switching formats",
          selection: Binding(get: { e.Follow }, set: { app.edit(e, "follow", $0) })
        ) {
          Text("Ask me").tag("ask")
          Text("Separate").tag("apart")
          Text("Together").tag("together")
        }.pickerStyle(.segmented)

      }
    }.confirmationDialog(
      "Cancel analysis for everyone?", isPresented: $cancelJob, titleVisibility: .visible
    ) { Button("Cancel analysis", role: .destructive) { app.edit(e, "analysis", "cancel") } }.task(
      id: e.Analysis?.State
    ) {
      while ["running", "queued", "requested", "stopping"].contains(e.Analysis?.State ?? "") {
        do { try await Task.sleep(for: .seconds(6)) } catch { return }
        app.poll(e.id)
      }
    }
  }
}
