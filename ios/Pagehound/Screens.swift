import ImageIO
import Mobile
import SwiftUI

extension Font {
  static func heading(_ size: CGFloat) -> Font {
    .custom("SourceSerif4Roman-Regular", size: size, relativeTo: .title2)
  }
}

struct Root: View {
  @EnvironmentObject var app: Library
  var body: some View { Shell(appearance: app.appearance) }
}
private struct Shell: View {
  @ObservedObject var appearance: Appearance
  @Environment(\.colorScheme) private var system
  var palette: Paint { appearance.palette(appearance.dark(system)) }
  @EnvironmentObject var app: Library
  var body: some View {
    NavigationStack(path: $app.path) {
      Group {
        if let shelf = app.shelf {
          Home(s: shelf)
        } else {
          SignIn()
        }
      }
      .toolbar(.hidden, for: .navigationBar)
      .navigationDestination(for: Route.self) { destination in
        if let shelf = app.shelf {
          switch destination {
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
          Text(app.error).foregroundStyle(.red)
          Spacer()
          if app.blocked {
            Button("Refresh") { app.reload() }
          } else {
            Button("Dismiss") { app.error = "" }
          }
        }.padding().background(palette.paper)
      }
    }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      if let shelf = app.shelf, app.path.last != .player { MiniPlayer(s: shelf, audio: app.audio) }
    }
    .foregroundStyle(palette.ink)
    .tint(palette.spruce)
    .environment(\.palette, palette)
    .environment(\.colorScheme, appearance.dark(system) ? .dark : .light)
    .preferredColorScheme(appearance.override)
  }
}

private struct SignIn: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  @State private var server = ""
  @State private var user = ""
  @State private var password = ""
  var body: some View {
    GeometryReader { box in
      ScrollView {
        VStack(alignment: .leading, spacing: 16) {
          Image("Hound").resizable().frame(width: 96, height: 96).clipShape(.rect(cornerRadius: 20))
            .accessibilityHidden(true)
          Text("Pagehound").font(.heading(42)).padding(.bottom, 8)
          VStack(alignment: .leading, spacing: 6) {
            Text("Server")
            TextField("https://books.example.org", text: $server).keyboardType(.URL)
              .accessibilityLabel("Server")
            Text("Username").padding(.top, 8)
            TextField("", text: $user).accessibilityLabel("Username")
            Text("Password").padding(.top, 8)
            SecureField("", text: $password).accessibilityLabel("Password")
          }
          .textFieldStyle(Field()).textInputAutocapitalization(.never).autocorrectionDisabled()
          Button {
            app.signIn(server, user, password)
            password = ""
          } label: {
            Text(app.busy ? "Signing in…" : "Sign in").frame(maxWidth: .infinity)
          }
          .buttonStyle(.borderedProminent).foregroundStyle(palette.paper).buttonBorderShape(
            .capsule
          ).controlSize(.large)
          .disabled(app.busy || server.isEmpty || user.isEmpty || password.isEmpty)
        }.frame(maxWidth: 380).padding(24).frame(maxWidth: .infinity, minHeight: box.size.height)
      }.background(palette.paper)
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
      .task(id: b.id) {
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
  @ViewBuilder var links: some View {
    if let e = s.ebook(b), s.Download {
      Button("Read") { app.read(e) }.buttonStyle(.bordered)
    }
    if let a = s.audio(b) {
      Button("Listen") { app.listen(a) }.buttonStyle(.borderedProminent).foregroundStyle(
        palette.paper)
    }
  }
  var body: some View {
    ViewThatFits(in: .horizontal) {
      HStack(spacing: 8) { links }.fixedSize()
      VStack(alignment: .leading, spacing: 8) { links }
    }.buttonBorderShape(.capsule).controlSize(.regular)
  }
}

private struct Home: View {
  @Environment(\.palette) private var palette
  @Environment(\.horizontalSizeClass) var width
  @EnvironmentObject var app: Library
  let s: Shelf
  @State private var query = ""
  var matches: [Book] {
    s.works.filter {
      query.isEmpty
        || [$0.Title, $0.Author, $0.Series].joined(separator: " ").localizedCaseInsensitiveContains(
          query)
    }
    .sorted { $0.Added > $1.Added }
  }
  var recent: Book? {
    s.works.filter { s.recent($0) > 0 }.max { s.recent($0) < s.recent($1) }
  }
  var body: some View {
    ScrollView {
      VStack(alignment: .leading, spacing: 20) {
        HStack(spacing: 8) {
          Image("Hound").resizable().frame(width: 40, height: 40).clipShape(.rect(cornerRadius: 10))
            .accessibilityHidden(true)
          Text("Pagehound").font(.heading(27)).minimumScaleFactor(0.75)
          Spacer()
          Button {
            app.reload()
          } label: {
            Image(systemName: "arrow.clockwise").frame(width: 44, height: 44)
          }.accessibilityLabel("Refresh library")
          Menu {
            Button("Appearance") { app.path.append(.appearance) }
            Button("Sign out") { app.logout() }
          } label: {
            Image(systemName: "person.crop.circle").font(.title2).frame(width: 44, height: 44)
          }.accessibilityLabel("Account").accessibilityValue(app.appearance.themeName)
        }
        HStack {
          Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
          TextField("Search books and authors", text: $query).autocorrectionDisabled()
          if !query.isEmpty { Button("Clear") { query = "" } }
        }.padding(12).background(palette.ink.opacity(0.05), in: .rect(cornerRadius: 12))
        if app.busy { ProgressView() }
        if let b = recent, query.isEmpty {
          HStack(spacing: 16) {
            Button {
              app.path.append(.detail(b.id))
            } label: {
              Cover(b: b).frame(width: width == .regular ? 192 : 108)
            }
            .accessibilityLabel(b.Title)
            VStack(alignment: .leading, spacing: 8) {
              Button(b.Title) { app.path.append(.detail(b.id)) }.buttonStyle(.plain).font(
                .heading(width == .regular ? 38 : 25))
              Text(b.Author).font(.subheadline).foregroundStyle(.secondary)
              if let a = s.audio(b) {
                Wave(progress: a.Place.Seconds / a.duration).frame(height: 32)
              }
              BookButtons(s: s, b: b)
            }.frame(maxWidth: .infinity, alignment: .leading).layoutPriority(1)
          }.padding(16).background(palette.wash, in: .rect(cornerRadius: 16))
        }
        if matches.isEmpty && !app.busy {
          Text(
            query.isEmpty
              ? "No books yet. Add books on your Pagehound server, then refresh."
              : "No matches. Try another title or author.")
        } else {
          Text(query.isEmpty ? "Recently added" : "Search results").font(.heading(26))
            .accessibilityAddTraits(.isHeader)
        }
        LazyVGrid(
          columns: [GridItem(.adaptive(minimum: 140, maximum: 200), spacing: 16, alignment: .top)],
          alignment: .leading, spacing: 24
        ) {
          ForEach(matches) { b in
            Button {
              app.path.append(.detail(b.id))
            } label: {
              VStack(alignment: .leading, spacing: 4) {
                Color.clear.aspectRatio(2 / 3, contentMode: .fit).overlay(alignment: .bottom) {
                  Cover(b: b)
                }.padding(.bottom, 4)
                Text(b.Title).font(.heading(19))
                Text(b.Author).font(.subheadline).foregroundStyle(.secondary)
              }.multilineTextAlignment(.leading).contentShape(Rectangle())
            }.buttonStyle(.plain)
          }
        }
      }.frame(maxWidth: 1200).padding(20)
    }.frame(maxWidth: .infinity).background(palette.paper)
  }
}

struct Details: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  let b: Book
  @State private var joining = false
  @State private var query = ""
  @State private var confirm = false
  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 20) {
        HStack(spacing: 20) {
          Cover(b: b).frame(width: 116)
          VStack(alignment: .leading, spacing: 8) {
            Text(b.Title).font(.heading(30))
            Text(b.Author).foregroundStyle(.secondary)
            if !b.Series.isEmpty { Text(b.Series).font(.footnote) }
            BookButtons(s: s, b: b)
          }.frame(maxWidth: .infinity, alignment: .leading).layoutPriority(1)
        }
        if !s.Download && s.ebook(b) != nil {
          Text(
            "Reading requires download permission on Pagehound. Ask the server administrator for access."
          )
        }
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
        if let a = s.audio(b), let e = s.ebook(b) { Analysis(s: s, e: e, a: a) }
        if !b.Description.isEmpty {
          Text(b.Description).font(.custom("Literata-Regular", size: 17)).lineSpacing(6)
        }
        bookmarks
        if s.Manage { pairing }
      }.padding(20).frame(maxWidth: 820)
    }.frame(maxWidth: .infinity).background(palette.paper)
  }
  @ViewBuilder var bookmarks: some View {
    let books = [s.ebook(b), s.audio(b)].compactMap { $0 }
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
            Button {
              app.edit(book, "unbookmark", m.ID)
            } label: {
              Image(systemName: "trash").frame(width: 44, height: 44)
            }.accessibilityLabel("Remove bookmark")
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
      if !e.MapID.isEmpty {
        Button("Read with narration") {
          app.read(e, along: true)
          app.listen(a, show: false)
        }
        .buttonStyle(.borderedProminent).foregroundStyle(palette.paper).buttonBorderShape(.capsule)
      }
      HStack(spacing: 16) {
        ForEach(actions.filter { s.Analyze || ["start", "again"].contains($0) }, id: \.self) { op in
          Button(
            [
              "start": s.Analyze ? "Analyze editions" : "Request analysis",
              "again": "Analyze again",
            ][op] ?? op.capitalized
          ) {
            app.edit(e, "analysis", op)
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
        if e.Follow != "apart" && !e.Tied {
          Button("Read from listening position") {
            app.edit(
              a, "place", "consent",
              time: app.audio.current == a.id ? app.audio.at : a.Place.Seconds)
          }
        }
      }
    }.task(id: e.Analysis?.State) {
      while ["running", "queued", "requested", "stopping"].contains(e.Analysis?.State ?? "") {
        do { try await Task.sleep(for: .seconds(6)) } catch { return }
        app.poll(e.id)
      }
    }
  }
}
