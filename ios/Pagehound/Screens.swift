import ImageIO
import Mobile
import SwiftUI

extension Font {
  static func heading(_ size: CGFloat) -> Font {
    .custom("SourceSerif4Roman-Regular", size: size, relativeTo: .title2)
  }
}

extension EnvironmentValues {
  @Entry var openServerTools: (String) -> Void = { _ in }
}

struct Root: View {
  let sceneID: String
  @EnvironmentObject var app: Library
  var body: some View { Shell(sceneID: sceneID, appearance: app.appearance) }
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
          case .downloads: DownloadSettings()
          case .account: Account(s: shelf)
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
                b: b, audio: app.audio, c: c, index: spine, paragraph: paragraph, saveJump: jump)
            }
          }
        }
      }
    }
    .safeAreaInset(edge: .top, spacing: 0) {
      if !app.error.isEmpty {
        HStack {
          Text([app.error, app.unconfirmed].filter { !$0.isEmpty }.joined(separator: " "))
            .foregroundStyle(.red)
          Spacer()
          if app.blocked {
            Button("Discard and refresh") { app.reload() }
          } else {
            Button("Dismiss") { app.error = "" }
          }
        }.padding().background(palette.paper)
      }
    }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      if let shelf = app.shelf, app.path.last != .player { MiniPlayer(s: shelf, audio: app.audio) }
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
    .environment(\.palette, palette)
    .environment(\.colorScheme, appearance.dark(system) ? .dark : .light)
    .confirmationDialog(
      "Sign out and remove downloads? \(app.pendingCount) unsynced places will be lost.",
      isPresented: $app.confirmExit, titleVisibility: .visible
    ) {
      Button("Sign out and remove downloads", role: .destructive) { app.logout(erase: true) }
      if app.pendingCount > 0 { Button("Review places") { app.path.append(.downloads) } }
      Button("Cancel", role: .cancel) {}
    }
    .preferredColorScheme(appearance.override)
  }
}

private struct SignIn: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  @State private var saved = 0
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
          if app.openingLibrary || app.busy {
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
              Button("Open downloads") { app.useDownloads() }.buttonStyle(.bordered).controlSize(
                .large)
              Text(
                "Signing into another account removes these downloads and \(unsynced) unsynced places."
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
        }.frame(maxWidth: 380).padding(24).frame(maxWidth: .infinity, minHeight: box.size.height)
      }.background(palette.paper)
    }.task { (saved, unsynced) = await DeviceStorage.summary() }
  }
  private struct Field: TextFieldStyle {
    @Environment(\.palette) private var palette
    func _body(configuration: TextField<Self._Label>) -> some View {
      configuration.padding(12).overlay(
        RoundedRectangle(cornerRadius: 10).stroke(palette.ink.opacity(0.35)))
    }
  }
}

struct Cover: View {
  @EnvironmentObject var app: Library
  let b: Book
  @State private var picture: UIImage?
  var body: some View {
    Color(red: 0.16, green: 0.29, blue: 0.26)
      .aspectRatio(b.audio ? 1 : 2 / 3, contentMode: .fit)
      .overlay(alignment: .topLeading) {
        if let picture {
          Image(uiImage: picture).resizable().scaledToFill()
        } else {
          Text(b.Title).font(.heading(18)).minimumScaleFactor(0.7).lineLimit(4).foregroundStyle(
            .white
          ).padding(12)
        }
      }
      .clipShape(.rect(cornerRadius: 4))
      .accessibilityHidden(true)
      .task(id: b.id + String(app.artRevision)) {
        picture = nil
        guard let c = app.client else { return }
        let id = b.id
        let result = await Task.detached(priority: .utility) { () -> UIImage? in
          guard let data = try? c.cover(id),
            let source = CGImageSourceCreateWithData(data as CFData, nil),
            let small = CGImageSourceCreateThumbnailAtIndex(
              source, 0,
              [
                kCGImageSourceCreateThumbnailFromImageAlways: true,
                kCGImageSourceThumbnailMaxPixelSize: 1024,
              ] as CFDictionary)
          else { return nil }
          return UIImage(cgImage: small)
        }.value
        guard app.client === c, !Task.isCancelled else { return }
        if c.closed() { app.logout("Your session ended. Sign in again.") } else { picture = result }
      }
  }
}

struct BookButtons: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  let b: Book
  var recent: Book? = nil
  private var preferRead: Bool {
    guard s.Download, let e = s.ebook(b) else { return false }
    guard let a = s.audio(b) else { return true }
    if let recent { return !recent.audio }
    return !e.Place.Finished && e.Place.Updated > 0
      && (a.Place.Finished || e.Place.Updated >= a.Place.Updated)
  }
  @ViewBuilder var links: some View {
    if let e = s.ebook(b), s.Download {
      if preferRead {
        Button("Read") { app.read(e) }.buttonStyle(.borderedProminent).foregroundStyle(
          palette.paper)
      } else {
        Button("Read") { app.read(e) }.buttonStyle(.bordered)
      }
    }
    if let a = s.audio(b) {
      if preferRead {
        Button("Listen") { app.listen(a) }.buttonStyle(.bordered)
      } else {
        Button("Listen") { app.listen(a) }.buttonStyle(.borderedProminent).foregroundStyle(
          palette.paper)
      }
    }
  }
  var body: some View {
    ViewThatFits(in: .horizontal) {
      HStack(spacing: 8) { links }.fixedSize()
      VStack(alignment: .leading, spacing: 8) { links }
    }.buttonBorderShape(.capsule).controlSize(.regular).frame(minHeight: 44)
  }
}

struct Details: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  let b: Book
  @Environment(\.dynamicTypeSize) private var typeSize
  @State private var joining = false
  @State private var query = ""
  @State private var confirm = false
  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 20) {
        let layout =
          typeSize.isAccessibilitySize
          ? AnyLayout(VStackLayout(alignment: .leading, spacing: 16))
          : AnyLayout(HStackLayout(spacing: 20))
        layout {
          Cover(b: b).frame(width: 116)
          VStack(alignment: .leading, spacing: 8) {
            Text(b.Title).font(.heading(28)).fixedSize(horizontal: false, vertical: true)
            Text(b.byline).foregroundStyle(.secondary)
            if !b.Series.isEmpty { Text(b.Series).font(.footnote) }
            BookButtons(s: s, b: b)
          }.frame(maxWidth: .infinity, alignment: .leading).layoutPriority(1)
        }
        if !s.Download && s.ebook(b) != nil {
          Text(
            "Reading requires download permission on Pagehound. Ask the server administrator for access."
          )
        }
        if s.Download { DownloadPanel(id: b.ID) }
        if app.offline {
          if let a = s.audio(b), let e = s.ebook(b), !e.MapID.isEmpty {
            Narration(e: e, a: a, switching: false)
          }
        } else {
          HStack(spacing: 0) {
            ForEach(1...5, id: \.self) { i in
              Button {
                app.edit(b, "rating", time: Double(i))
              } label: {
                Image(systemName: i <= b.Rating ? "star.fill" : "star").frame(width: 44, height: 44)
              }.accessibilityLabel("\(i) stars")
            }
            if b.Rating > 0 { Button("Clear") { app.edit(b, "rating", time: 0) } }
          }
          Organize(s: s, b: b)
          if let a = s.audio(b), let e = s.ebook(b) { Analysis(s: s, e: e, a: a) }
          if !b.Description.isEmpty {
            Text(b.Description).font(.custom("Literata-Regular", size: 17)).lineSpacing(6)
          }
          bookmarks
          if s.Manage { pairing }
        }
      }.padding(20).frame(maxWidth: 820)
    }.frame(maxWidth: .infinity).background(palette.paper)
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
      Text("Read along").font(.heading(26))
      if let j = e.Analysis {
        Text(
          [
            "complete": "Analysis complete", "requested": "Awaiting approval",
            "running": "Matching narration",
          ][j.State] ?? j.State.capitalized)
        if ["running", "paused"].contains(j.State) {
          HStack {
            ProgressView(value: Double(j.Progress), total: 100)
            Text("\(j.Progress)%")
          }
        }
        if !j.Note.isEmpty { Text(j.Note).foregroundStyle(.secondary) }
      }
      if app.client?.canFollow(e.id) == true {
        Narration(e: e, a: a, switching: false)
          .buttonStyle(.borderedProminent).foregroundStyle(palette.paper).buttonBorderShape(
            .capsule)
      }
      HStack(spacing: 16) {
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
        Text("Reading and listening")
        Picker(
          "Reading and listening",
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
