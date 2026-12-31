import Mobile
import SwiftUI

struct Tile: Decodable, Identifiable {
  let ID, Name, Status, Number, RecentID: String
  let Covers: [String]?
  let Count: Int
  let Shared: Bool
  let HasEbook, HasAudio: Bool
  var id: String { self.ID }

  var formats: String {
    if HasEbook && HasAudio { return "Ebook and audiobook" }
    if HasEbook { return "Ebook" }
    return HasAudio ? "Audiobook" : ""
  }
}

struct BookByline: View {
  let tile: Tile
  let text: String
  var compact = false
  @Environment(\.palette) private var palette
  @Environment(\.dynamicTypeSize) private var typeSize
  @ScaledMetric(relativeTo: .subheadline) private var side: CGFloat = 16
  @ScaledMetric(relativeTo: .subheadline) private var lineHeight: CGFloat = 20
  @ScaledMetric(relativeTo: .footnote) private var compactHeight: CGFloat = 17

  var body: some View {
    let stacked = typeSize >= .xxxLarge
    let layout = stacked
      ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4))
      : AnyLayout(HStackLayout(alignment: .top, spacing: 6))
    layout {
      if tile.HasEbook || tile.HasAudio {
        HStack(spacing: 4) {
          if tile.HasEbook { mark("read_book") }
          if tile.HasAudio { mark("headphones") }
        }
        .frame(height: stacked ? nil : (compact ? compactHeight : lineHeight))
        .fixedSize()
        .accessibilityHidden(true)
      }
      if !text.isEmpty {
        Text(text).font(compact ? .footnote : .subheadline)
          .lineLimit(2).multilineTextAlignment(.leading)
      }
    }.foregroundStyle(palette.ink.opacity(0.72))
  }

  private func mark(_ name: String) -> some View {
    Image(decorative: name).renderingMode(.template).resizable()
      .frame(width: min(side, 24), height: min(side, 24))
  }
}
// Keep SwiftUI's stable tile IDs without allocating an enumerated copy of
// a large library each time the view updates.
private struct TileOffsets: RandomAccessCollection {
  let rows: [Tile]
  var startIndex: Int { rows.startIndex }
  var endIndex: Int { rows.endIndex }
  subscript(_ index: Int) -> (index: Int, tile: Tile) { (index, rows[index]) }
}

// This is deliberately not observable. Scroll visibility only changes the
// speculative queue. It must not invalidate the grid or track pixel offsets.
@MainActor final class ArtworkWindow {
  let owner = UUID()
  var visible: [String: Int] = [:]
  var forward = true
}

struct ArtworkTiles<Content: View>: View {
  @EnvironmentObject private var app: Library
  @Environment(\.browseFilters) private var filters
  @State private var own = ArtworkWindow()
  let rows: [Tile]
  var kind = "Books"
  var ahead = 3
  /// A list that wants to know which rows are on screen.
  var shared: ArtworkWindow?
  private var window: ArtworkWindow { shared ?? own }
  @ViewBuilder var content: (Tile) -> Content

  var body: some View {
    ForEach(TileOffsets(rows: rows), id: \.tile.ID) { index, tile in
      content(tile)
        .onScrollVisibilityChange(threshold: 0.01) { visible in
          update(tile.id, at: visible ? index : nil)
        }
        .onChange(of: [index, rows.count, ahead, app.revision, app.artRevision]) { _, _ in
          if window.visible[tile.id] != nil { update(tile.id, at: index) }
        }
        .onDisappear { update(tile.id, at: nil) }
    }
  }

  private func update(_ id: String, at index: Int?) {
    if let index {
      if let first = window.visible.values.min(), let last = window.visible.values.max() {
        if index < first { window.forward = false }
        if index > last { window.forward = true }
      } else { window.forward = true }
      window.visible[id] = index
    } else if window.visible.removeValue(forKey: id) == nil { return }

    let loader = app.artwork
    guard let first = window.visible.values.min(), let last = window.visible.values.max(),
      let shelf = app.shelf
    else {
      loader.prefetch([], owner: window.owner)
      return
    }
    var assets = [Artwork]()
    func add(_ i: Int) {
      guard rows.indices.contains(i), assets.count < 18 else { return }
      let tile = rows[i]
      if kind == "Authors" {
        assets.append(.portrait(tile.id))
      } else {
        let ids = kind == "Books" ? [tile.ID] : (tile.Covers ?? [])
        for id in ids.prefix(3) {
          if let b = shelf.book(id) { assets.append(Artwork(b, in: shelf, filters: filters)) }
        }
      }
    }
    for offset in 1...ahead { add(window.forward ? last + offset : first - offset) }
    // A short reverse margin helps at rest and during direction changes.
    for offset in 1...min(3, ahead) { add(window.forward ? first - offset : last + offset) }
    loader.prefetch(assets, owner: window.owner)
  }
}

struct Portrait: View {
  @EnvironmentObject var app: Library
  @Environment(\.palette) var palette
  let id, name: String
  var body: some View {
    ZStack {
      Circle().fill(palette.wash)
      ArtworkImage(art: .portrait(id)) {
        Text(name.split(separator: " ").prefix(2).map { String($0.prefix(1)) }.joined()).font(
          .heading(26))
      }
    }.aspectRatio(1, contentMode: .fit).clipShape(Circle())
  }
}
struct Browser: View {
  @EnvironmentObject var app: Library
  @Environment(\.palette) var palette
  let s: Shelf
  @Binding var tab: String
  @State private var homeVisit = 0
  var body: some View {
    VStack(spacing: 0) {
      Directory(s: s, kind: tab == "Collections" ? "Collections" : "Books",
                initial: tab == "Home" ? Filters() : app.libraryFilters, home: tab == "Home")
        .id(tab).id(homeVisit)
      // A safe-area inset outside the navigation stack would cover the tab
      // bar. Reserve the player's height in the same layout as the tabs.
      MiniPlayer(s: s, audio: app.audio)
      let tabs = app.offline && app.savedAt == 0
        ? ["Home", "Library"] : ["Home", "Library", "Collections"]
      ViewThatFits(in: .horizontal) {
        navigation(tabs, labels: true)
        navigation(tabs, labels: false)
      }.background(palette.paper).overlay(alignment: .top) { Divider() }
    }.background(palette.paper)
  }

  private func navigation(_ tabs: [String], labels: Bool) -> some View {
    HStack(spacing: 0) {
        ForEach(tabs, id: \.self) { title in
          let icon = [
            "Home": "house", "Library": "books", "Collections": "shelves",
          ][title]!
          Button {
            if title == "Home" && tab == title { homeVisit += 1 }
            tab = title
          } label: {
            ActionIcon(
              title: title, icon: icon, side: 24, labels: labels,
              indicator: tab == title ? palette.wash : .clear
            )
            .foregroundStyle(tab == title ? palette.spruce : palette.ink.opacity(0.72))
          }.buttonStyle(.plain).accessibilityLabel(title)
            .accessibilityAddTraits(tab == title ? .isSelected : [])
            .contextMenu { Button(title, icon: icon) { tab = title } }
        }
    }
  }
}
private struct ActivityButton: View {
  @EnvironmentObject var app: Library
  @Environment(\.horizontalSizeClass) var size
  @Environment(\.dynamicTypeSize) var typeSize
  private func open() {
    if app.path.isEmpty && !app.offline { app.path.append(.activity(UUID())) }
  }
  var body: some View {
    if !app.offline {
      Button(action: open) {
        HStack(spacing: 8) {
          Image(decorative: "activity").renderingMode(.template).resizable()
            .frame(width: 24, height: 24)
          if size == .regular && !typeSize.isAccessibilitySize {
            Text("Activity").font(.subheadline).fixedSize()
          }
        }.frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
      }.accessibilityLabel("Activity").contextMenu { Button("Activity", icon: "activity", action: open) }
    }
  }
}

// Said once, where the reader starts. Nothing on the books repeats it.
struct OfflineLine: View {
  @EnvironmentObject var app: Library
  static func day(_ seconds: Int64, now: Date = .now, calendar: Calendar = .current) -> String {
    let at = Date(timeIntervalSince1970: Double(seconds))
    let days = calendar.dateComponents(
      [.day], from: calendar.startOfDay(for: at), to: calendar.startOfDay(for: now)).day
    let time = at.formatted(date: .omitted, time: .shortened)
    switch days {
    case 0: return "today, " + time
    case 1: return "yesterday, " + time
    default: return at.formatted(.dateTime.month(.abbreviated).day()) + ", " + time
    }
  }
  var body: some View {
    if app.offline {
      let layout = ViewThatFits(in: .horizontal) {
        HStack(spacing: 12) { content }.fixedSize(horizontal: true, vertical: false)
        VStack(alignment: .leading, spacing: 0) { content }
      }
      layout.font(.subheadline)
    }
  }
  @ViewBuilder private var content: some View {
    Text(app.connecting ? "Connecting…"
         : app.savedAt == 0 ? "Offline. Downloads only."
         : "Offline. Library from \(Self.day(app.savedAt)).")
      .foregroundStyle(.secondary)
    Button(app.reconnectLabel) { app.reconnect() }.fontWeight(.medium).frame(minHeight: 44)
      .disabled(app.connecting || app.busy)
  }
}

struct Masthead: View {
  @EnvironmentObject var app: Library
  var body: some View {
    HStack(spacing: 0) {
      Image("Hound").resizable().frame(width: 38, height: 38).clipShape(.rect(cornerRadius: 9))
        .accessibilityHidden(true).padding(.trailing, 8)
      ViewThatFits(in: .horizontal) {
        Text("Pagehound").font(.heading(27)).fixedSize()
        Text("Pagehound").font(.heading(21)).fixedSize()
        Color.clear.frame(width: 0, height: 0)
      }.layoutPriority(-1)
      Spacer(minLength: 0)
      ActivityButton()
      AccountAvatar()
    }
  }
}

private struct AccountAvatar: View {
  @EnvironmentObject var app: Library
  @EnvironmentObject private var appearance: Appearance
  var body: some View {
    Button {
      app.path.append(.account)
    } label: {
      Image(systemName: "person.crop.circle").font(.system(size: 22)).frame(width: 44, height: 44)
    }
    .accessibilityLabel("Account").accessibilityValue(appearance.themeName)
  }
}
private struct LibraryKinds: View {
  @Environment(\.palette) private var palette
  @Binding var selection: String
  private let kinds = [
    ("Books", "volume"), ("Authors", "author"), ("Series", "series"), ("Genres", "genre"),
  ]

  var body: some View {
    HStack(spacing: 0) {
      ViewThatFits(in: .horizontal) {
        row
        categoryMenu
      }.frame(maxWidth: .infinity, alignment: .leading)
      ActivityButton()
      AccountAvatar()
    }
  }

  private var categoryMenu: some View {
    Menu {
      Picker("Browse", selection: $selection) {
        ForEach(kinds, id: \.0) { title, icon in Label(title, image: icon).tag(title) }
      }.pickerStyle(.inline)
    } label: {
      HStack(spacing: 8) {
        if let icon = kinds.first(where: { $0.0 == selection })?.1 {
          Image(decorative: icon).renderingMode(.template).resizable().frame(width: 24, height: 24)
        }
        Text(selection).font(.heading(26)).foregroundStyle(palette.ink)
        Image(systemName: "chevron.down").font(.subheadline.weight(.medium))
      }.frame(minHeight: 48).contentShape(Rectangle())
    }.accessibilityLabel("Choose category").accessibilityValue(selection)
  }

  private var row: some View {
    HStack(spacing: 0) {
      ForEach(kinds, id: \.0) { title, icon in
        let selected = title == selection
        Button {
          selection = title
        } label: {
          HStack(spacing: 8) {
            Image(decorative: icon).renderingMode(.template).resizable().frame(width: 24, height: 24)
            Text(title).font(.subheadline.weight(.semibold)).fixedSize()
          }
          .foregroundStyle(selected ? palette.spruce : palette.ink.opacity(0.78))
          .padding(.horizontal, 12).frame(maxWidth: .infinity, minHeight: 48)
          .background(selected ? palette.paper : .clear, in: Capsule())
          .contentShape(Rectangle())
        }.buttonStyle(.plain).accessibilityLabel(title)
          .accessibilityAddTraits(selected ? .isSelected : [])
          .contextMenu { Button(title, icon: icon) { selection = title } }
      }
    }.padding(3).background(palette.ink.opacity(0.06), in: Capsule()).padding(.trailing, 10)
  }
}

struct Directory: View {
  @Environment(\.openServerTools) private var openServerTools
  @Environment(\.startBookUpload) private var startBookUpload
  @EnvironmentObject var app: Library
  @Environment(\.palette) var palette
  @Environment(\.horizontalSizeClass) var size
  @Environment(\.dynamicTypeSize) var typeSize
  let s: Shelf
  let group, heading: String
  let home: Bool
  @State private var kind: String
  @State private var filters: Filters
  @State private var list = false
  @State private var columnCount = 2
  @State private var profile = ""
  @State private var rows: [Tile]?
  @State private var displayed: Filters?
  @State private var current: [Tile] = []
  @State private var newest: [Tile] = []
  @State private var showFilters = false
  @State private var choosing = false
  @State private var naming = false
  @State private var deleting = false
  @State private var name = ""
  @Environment(\.dismiss) private var dismiss
  @FocusState private var searching: Bool
  private let continuing: Bool
  init(
    s: Shelf, kind: String, group: String = "", heading: String = "", initial: Filters = Filters(),
    home: Bool = false
  ) {
    self.s = s
    self.group = group
    self.heading = heading
    self.home = home
    _kind = State(initialValue: kind)
    continuing = initial.status == "continue"
    var refinements = initial
    if continuing { refinements.status = "" }
    _filters = State(initialValue: refinements)
  }
  var showHome: Bool { home && filters.showsHomeShelves }
  var library: Bool { !home && heading.isEmpty && kind != "Collections" }
  var directory: Bool { group.isEmpty && kind != "Books" }
  var listMode: Bool { list && !showHome }
  var columns: [GridItem] {
    [
      GridItem(
        listMode ? .flexible() : .adaptive(minimum: size == .regular ? 154 : 133), spacing: 20,
        alignment: .topLeading)
    ]
  }
  var collection: CollectionEntry? {
    guard kind == "Collections", !group.isEmpty else { return nil }
    return s.Collections?.first { $0.ID == group }
  }
  @State private var window = ArtworkWindow()
  @State private var top = 0
  @ScaledMetric(relativeTo: .body) private var plusSize: CGFloat = 20
  private func addAction(_ title: String, action: @escaping () -> Void) -> some View {
    let size = min(plusSize, 40)
    let halfCap = plusSize * 0.3
    return Button(action: action) {
      HStack(alignment: .firstTextBaseline, spacing: 8) {
        Image(decorative: "add").resizable().frame(width: size, height: size)
          .alignmentGuide(.firstTextBaseline) { $0.height / 2 + halfCap }
        Text(title).fontWeight(.medium).multilineTextAlignment(.leading)
      }.frame(minHeight: 44).contentShape(Rectangle())
    }.foregroundStyle(palette.spruce)
  }
  @ViewBuilder private var collectionControls: some View {
    if group.isEmpty {
      let layout = typeSize > .large
        ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8))
        : AnyLayout(HStackLayout(spacing: 12))
      layout {
        Text("Collections").font(.heading(26))
        if typeSize <= .large { Spacer(minLength: 0) }
        if !app.offline {
          addAction("New collection") {
            name = ""
            naming = true
          }
        }
      }
    } else if let collection {
      if collection.Shared {
        Text("Shared collection").foregroundStyle(.secondary)
      } else if !app.offline {
        addAction("Add books") { choosing = true }
      }
    }
  }
  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 16) {
        // One row, so the list below keeps its place when this changes.
        VStack(alignment: .leading, spacing: 16) {
          if library {
            LibraryKinds(selection: $kind).onChange(of: kind) { _, _ in
              filters = filters.audience
              rows = nil
            }
          } else if heading.isEmpty {
            Masthead()
          } else {
            Text(collection?.Name ?? heading).font(.heading(29))
          }
          if heading.isEmpty { OfflineLine() }
          if kind == "Authors" && !group.isEmpty { author }
          if kind == "Collections" { collectionControls }
          if kind == "Series", !group.isEmpty, !group.hasPrefix("name:"),
            !app.offline, s.PrivateLibrariesV1 == true, s.UploadOptions?.shared.isEmpty == false,
            s.Items.contains(where: { book in
              book.personal && filters.includes(book.Visibility, library: book.Library)
                && (book.SharingActions?.contains("share") ?? true)
                && book.SeriesList?.contains(where: { $0.ID == group }) == true
            }) {
            Button("Share series", icon: "share") {
              app.path.append(.sharing(SharingRequest(action: .share, series: group, seriesName: heading)))
            }.buttonStyle(.bordered).controlSize(.large).foregroundStyle(palette.spruce)
              .disabled(app.busy || app.blocked || !app.pendingDecision.isEmpty)
          }
          search
        }.frame(maxWidth: .infinity, alignment: .leading)
        if rows == nil || app.busy && !app.offline || displayed != filters { ProgressView().frame(maxWidth: .infinity) }
        if showHome && displayed == filters {
          homeShelves
        } else if let rows, displayed == filters {
          if filters.scoped || !rows.isEmpty && (filters.refined || !filters.query.isEmpty) {
            Text(filters.resultCount(rows.count, kind: directory ? kind : "Books",
                                     libraryName: s.branches.first { $0.ID == filters.branch }?.Name ?? "Unavailable library"))
              .font(.subheadline).foregroundStyle(palette.ink.opacity(0.78))
          }
          if rows.isEmpty {
            if collection != nil && !filters.applied && filters.query.isEmpty {
              Text("No books in this collection.")
            } else if s.Items.isEmpty {
              Text("No books yet. Add a book on Pagehound and refresh.")
            } else {
              if !filters.scoped { Text("No matches.") }
              if filters.refined {
                Button("Clear filters") { filters.clearRefinements() }
              }
            }
          }
          grid(rows)
        }
      }.frame(maxWidth: 1080, alignment: .leading).padding(.horizontal, 20).padding(.vertical, 10)
        .frame(maxWidth: .infinity)
    }.id(top).scrollDismissesKeyboard(.interactively).background(palette.paper)
      .environment(\.browseFilters, filters.audience)
      .onChange(of: filters.audience) { _, audience in
        if library { app.libraryFilters = audience }
      }
      .onChange(of: app.libraryFilters.branch) { _, branch in
        // That library is gone after a reconnection.
        if library && branch.isEmpty { filters.branch = "" }
      }
      .sheet(isPresented: $showFilters) { filterSheet }
      .sheet(isPresented: $choosing) {
        if let collection, !collection.Shared {
          SelectBooks(collectionID: collection.ID, filters: filters.audience)
        }
      }
      .alert(group.isEmpty ? "New collection" : "Rename collection", isPresented: $naming) {
        TextField("Collection name", text: $name)
        Button("Save") {
          if group.isEmpty {
            app.manage("create", "", name, "", 0)
          } else if let collection, !collection.Shared {
            app.manage("rename", collection.ID, name, "", collection.Revision)
          }
        }.disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        Button("Cancel", role: .cancel) {}
      }
      .alert("Delete “\(collection?.Name ?? heading)”?", isPresented: $deleting) {
        Button("Cancel", role: .cancel) {}
        if let collection, !collection.Shared {
          Button("Delete collection", role: .destructive) {
            app.manage("delete", collection.ID, "", "", collection.Revision) { dismiss() }
          }
        }
      } message: {
        Text("The books stay in your library.")
      }
      .task(id: Request(filters: filters, kind: kind, revision: app.revision)) { await refresh() }
  }
  struct Request: Hashable {
    let filters: Filters
    let kind: String
    let revision: Int
  }
  func refresh() async {
    guard let c = app.client else { return }
    let f = filters
    let k = kind
    let g = group
    let h = showHome
    let onlyUnfinished = continuing
    let result = await Task.detached(priority: .userInitiated) { () -> ([Tile], [Tile], [Tile]) in
      func load(_ name: String, _ group: String, _ args: Filters) -> [Tile] {
        let value = c.browseScoped(
          name, group: group, search: args.query, format: args.format, state: args.status,
          order: args.order, branch: args.branch, scope: args.scope)
        return (try? JSONDecoder().decode([Tile].self, from: Data(value.utf8))) ?? []
      }
      if h {
        let active = load("Books", "", Filters(status: "continue", order: "recent"))
        return (
          [], active,
          Array(
            load("Books", "", Filters(status: active.isEmpty ? "" : "new", order: "added")).prefix(
              8))
        )
      }
      var query = f
      if onlyUnfinished { query.status = "continue" }
      return (load(k, g, query), [], [])
    }.value
    guard !Task.isCancelled, app.client === c else { return }
    // A shorter library can end above the rows on screen. SwiftUI would stay
    // there, below the last book.
    if let first = window.visible.values.min(), first > 0, first >= (h ? result.2 : result.0).count {
      window = ArtworkWindow()
      top += 1
    }
    displayed = f
    (rows, current, newest) = result
  }
  var search: some View {
    HStack(spacing: 4) {
      HStack {
        Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
        TextField(
          "Search",
          text: $filters.query
        ).focused($searching).autocorrectionDisabled().accessibilityLabel(
          home ? "Search your library" : "Search " + (directory ? kind.lowercased() : "books"))
        if !filters.query.isEmpty {
          Button {
            filters.query = ""
          } label: {
            Image(systemName: "xmark.circle.fill").frame(width: 36, height: 44)
          }.accessibilityLabel("Clear search")
        }
      }.padding(.horizontal, 12).frame(minHeight: 46).background(
        palette.ink.opacity(0.06), in: .rect(cornerRadius: 12))
      let filtered = filters.refined || filters.scoped
      Button {
        searching = false
        showFilters = true
      } label: {
        Image("filters").frame(width: 44, height: 44)
          .foregroundStyle(filtered ? palette.paper : palette.spruce)
          .background(filtered ? palette.spruce : Color.clear, in: Circle())
      }.accessibilityLabel("Filter library")
        .accessibilityValue(filtered ? "Filters active" : "")
      if !app.offline && s.canUpload(from: filters) {
        Button { startBookUpload(filters.audience) } label: {
          Image("upload").frame(width: 44, height: 44)
        }.accessibilityLabel("Upload book")
          .disabled(app.busy || app.blocked || !app.pendingDecision.isEmpty)
      }
      if !showHome || !app.offline {
        Menu {
          if let collection, !collection.Shared, !app.offline {
            Button("Rename", icon: "edit") {
              name = collection.Name
              naming = true
            }
          }
          if !showHome {
            Button(list ? "Show covers" : "Show list", icon: list ? "covers" : "contents") {
              list.toggle()
            }
          }
          if !app.offline {
            Button("Refresh library", icon: "refresh") { app.reload() }.disabled(app.busy)
            if let title = app.client?.serverToolsTitle(), !title.isEmpty {
              Button(title, icon: "server_tools") { app.path.append(.administration) }
            }
          }
          if collection?.Shared == false && !app.offline {
            Divider()
            Button("Delete", icon: "trash", role: .destructive) { deleting = true }
          }
        } label: {
          Image(systemName: "ellipsis.circle")
            .font(.system(size: 22)).frame(width: 44, height: 44)
        }.accessibilityLabel(collection?.Shared == false && !app.offline ? "Collection options" : "View options")
      }
    }
  }
  var filterSheet: some View {
    NavigationStack {
      Form {
        if s.hasScopes || !filters.scope.isEmpty {
          Picker("Scope", selection: Binding(get: { filters.scope }, set: { filters.selectScope($0) })) {
            Text("All books").tag("")
            Text("Shared").tag("shared")
            Text("Private").tag("private")
          }
        }
        if filters.scope != "private" && (!filters.branch.isEmpty ||
            (s.branches.count > 1 && (!s.hasScopes || filters.scope == "shared"))) {
          Picker("Library", selection: $filters.branch) {
            Text("All libraries").tag("")
            ForEach(s.branches) { Text($0.Name).tag($0.ID) }
            if !filters.branch.isEmpty && !s.branches.contains(where: { $0.ID == filters.branch }) {
              Text("Unavailable library").tag(filters.branch)
            }
          }.accessibilityIdentifier("filter-library")
        }
        Picker("Format", selection: $filters.format) {
          Text("All formats").tag("")
          Text("Ebooks").tag("epub")
          Text("Audiobooks").tag("audio")
          Text("Both formats").tag("both")
          Text("Missing ebook").tag("missing_epub")
          Text("Missing audiobook").tag("missing_audio")
        }.accessibilityIdentifier("filter-format")
        if !continuing {
          Picker("Progress", selection: $filters.status) {
            Text("Any progress").tag("")
            Text("Not started").tag("new")
            Text("In progress").tag("current")
            Text("Finished").tag("finished")
          }
        }
        if !directory {
          Picker("Sort by", selection: $filters.order) {
            if kind == "Series" || kind == "Collections" {
              Text(kind == "Series" ? "Series order" : "Collection order").tag("")
              Text("Title").tag("title")
            } else {
              Text("Title").tag("")
            }
            Text("Author").tag("author")
            Text("Last opened").tag("recent")
            Text("Date added").tag("added")
          }.accessibilityIdentifier("filter-sort")
        }
        if filters.refined {
          Button("Clear filters") { filters.clearRefinements() }
        }
      }.navigationTitle("Filters").navigationBarTitleDisplayMode(.inline).toolbar {
        ToolbarItem(placement: .confirmationAction) { Button("Done") { showFilters = false } }
      }
    }.presentationDetents([.large])
  }
  var author: some View {
    HStack(alignment: .top, spacing: 16) {
      Portrait(id: group, name: heading).frame(width: 98, height: 98)
      VStack(alignment: .leading) {
        if !profile.isEmpty { Text(profile).font(.custom("Literata-Regular", size: 16)) }
        if s.NativeManage && s.Metadata && !group.hasPrefix("name:") {
          Button("Change portrait", icon: "artwork") { openServerTools("/portraits/" + group) }
        }
      }
    }.task(id: [String(app.clientEpoch), group]) {
      guard let c = app.client else { return }
      let text = await Task.detached {
        var error: NSError?
        return c.biography(group, error: &error)
      }.value
      if app.client === c { profile = text }
    }
  }
  @ViewBuilder var homeShelves: some View {
    let projected = s.scoped(filters)
    if let r = current.first, let b = projected.book(r.id) {
      let recent = projected.book(r.RecentID) ?? b
      let stacked = typeSize.isAccessibilitySize
      let layout =
        stacked
        ? AnyLayout(VStackLayout(alignment: .leading, spacing: 16))
        : AnyLayout(HStackLayout(spacing: 20))
      let cover = Button {
        app.path.append(.detail(b.id, filters.audience))
      } label: {
        Cover(b: b).frame(width: size == .regular ? 176 : 116)
      }.accessibilityLabel(b.Title)
      let summary = VStack(alignment: .leading, spacing: 12) {
        Button {
          app.path.append(.detail(b.id, filters.audience))
        } label: {
          VStack(alignment: .leading, spacing: 4) {
            Text(b.Title).font(.heading(size == .regular ? 36 : 27))
              .fixedSize(horizontal: false, vertical: true)
            Text(b.byline).font(.subheadline).foregroundStyle(.secondary)
          }.multilineTextAlignment(.leading)
        }.buttonStyle(.plain).accessibilityLabel(b.Title)
        VStack(alignment: .leading, spacing: 4) {
          if recent.audio {
            if let ch = recent.chapter(recent.resumeTime), ch != recent.Title {
              Text(ch).font(.subheadline)
            }
            Wave(book: recent, progress: recent.duration > 0 ? recent.resumeTime / recent.duration : 0)
              .frame(height: 32)
          }
          Text(recent.location).font(.subheadline).monospacedDigit().foregroundStyle(
            palette.spruce)
        }
      }.frame(maxWidth: .infinity, alignment: .leading)
      // Move the cover around the summary while keeping a single, stable
      // presenter for the Read Along position choice across size classes.
      layout {
        if size == .regular { cover }
        VStack(alignment: .leading, spacing: size == .regular ? 12 : 24) {
          if size == .regular {
            summary
          } else {
            layout {
              cover
              summary
            }
          }
          BookButtons(s: projected, b: b, recent: recent)
        }.frame(maxWidth: .infinity, alignment: .leading)
      }.padding(.top, 8).padding(.bottom, size == .regular ? 8 : 0)
    }
    if current.count > 1 {
      shelfHeading("Continue", "continue", "recent")
      ScrollView(.horizontal, showsIndicators: false) {
        LazyHStack(spacing: 16) {
          ArtworkTiles(rows: Array(current.dropFirst().prefix(8))) { item in
            if let b = s.book(item.id) {
              BookRow(s: projected, item: item, kind: "Books", directory: false, list: true,
                      filters: Filters(status: "continue")).frame(
                width: 232
              ).accessibilityLabel(b.Title)
            }
          }
        }
      }
    }
    if !newest.isEmpty {
      shelfHeading("Recently added", "", "added")
      grid(newest)
    }
    if rows != nil && s.Items.isEmpty {
      Text("No books yet. Add a book on Pagehound and refresh.")
    }
  }
  func shelfHeading(_ name: String, _ status: String, _ order: String) -> some View {
    HStack {
      Text(name).font(.heading(24))
      Spacer()
      Button("See all") {
        app.path.append(.group("Books", "", name, Filters(status: status, order: order, branch: filters.branch, scope: filters.scope)))
      }.frame(
        minHeight: 44)
    }
  }
  func grid(_ rows: [Tile]) -> some View {
    let context = continuing ? Filters(query: filters.query, format: filters.format, status: "continue",
      order: filters.order, branch: filters.branch, scope: filters.scope) : filters
    return LazyVGrid(columns: columns, alignment: .leading, spacing: 20) {
      ArtworkTiles(rows: rows, kind: directory ? kind : "Books",
                   ahead: listMode ? 5 : 2 * columnCount, shared: window) { row in
        BookRow(s: s.scoped(filters), item: row, kind: kind, directory: directory, list: listMode, filters: context)
      }
    }.onGeometryChange(for: Int.self) { proxy in
      max(1, min(6, Int((proxy.size.width + 20) / (size == .regular ? 174 : 153))))
    } action: { columnCount = $0 }
  }
}
private struct BookRow: View {
  @EnvironmentObject var app: Library
  @Environment(\.palette) var palette
  let s: Shelf, item: Tile, kind: String, directory: Bool, list: Bool
  var filters = Filters()
  var b: Book? { directory ? nil : s.book(item.ID) }
  private var centered: Bool { directory && !list }
  @ViewBuilder var art: some View {
    if let b {
      Color.clear.aspectRatio(2 / 3, contentMode: .fit).overlay(alignment: .bottom) {
        Cover(b: b)
      }
    } else {
      // A stack's measured size must not depend on its front jacket or title.
      Color.clear.aspectRatio(1.2, contentMode: .fit).overlay {
        if kind == "Authors" {
          Portrait(id: item.id, name: item.Name)
        } else {
          let books = (item.Covers ?? []).compactMap { s.book($0) }.prefix(3)
          if books.isEmpty {
            Image(systemName: "rectangle.stack.badge.plus").font(.largeTitle).foregroundStyle(
              palette.spruce)
          } else {
            GeometryReader { bounds in
              let width = bounds.size.width
              ZStack {
                ForEach(Array(books.indices.reversed()), id: \.self) { i in
                  let book = books[i]
                  let side: CGFloat =
                    books.count == 2 ? (i == 0 ? -1 : 1) : (i == 0 ? 0 : i == 1 ? -1 : 1)
                  let shift: CGFloat = books.count == 2 ? 0.11 : 0.18
                  let inset: CGFloat = book.audio ? 0.03 : 0
                  Cover(b: book)
                    .frame(width: width * (book.audio ? 0.55 : 0.46))
                    .rotationEffect(.degrees(Double(side) * 8))
                    .offset(x: side * width * (shift - inset))
                    .shadow(color: .black.opacity(0.16), radius: width * 0.012, y: 1)
                }
              }.frame(width: width, height: bounds.size.height)
            }
          }
        }
      }
    }
  }
  var info: some View {
    VStack(alignment: centered ? .center : .leading, spacing: 4) {
      Text((item.Number.isEmpty ? "" : item.Number + ". ") + item.Name).font(.heading(19))
        .lineLimit(2)
      if let b {
        BookByline(tile: item, text: b.byline)
        if item.Status == "Finished" && filters.status != "continue" {
          Text("Finished").font(.footnote).foregroundStyle(.secondary)
        } else if let last = s.book(item.RecentID) {
          Text(last.location).font(.footnote).monospacedDigit().foregroundStyle(palette.spruce)
        } else if item.Status == "In progress" {
          Text(item.Status).font(.footnote).foregroundStyle(palette.spruce)
        }
      } else {
        Text(
          (item.Shared ? "Shared, " : "") + "\(item.Count) " + (item.Count == 1 ? "book" : "books")
        ).font(.subheadline).foregroundStyle(.secondary)
      }
    }
    .multilineTextAlignment(centered ? .center : .leading)
    .frame(maxWidth: .infinity, alignment: centered ? .center : .leading)
  }
  private var spokenDetail: String {
    guard let b else { return "\(item.Count) books" }
    let progress = item.Status == "Finished" && filters.status != "continue"
      ? item.Status : s.book(item.RecentID)?.location ?? item.Status
    return [item.formats, b.byline, progress].filter { !$0.isEmpty }.joined(separator: ", ")
  }
  var body: some View {
    Button {
      if directory {
        app.path.append(
          .group(
            kind, item.ID, item.Name,
            Filters(
              query: filters.query, format: filters.format, status: filters.status,
              branch: filters.branch, scope: filters.scope)))
      } else {
        app.path.append(.detail(item.ID, filters.audience))
      }
    } label: {
      if list {
        HStack(spacing: 14) {
          art.frame(width: directory ? 78 : 60)
          info
          Image(systemName: "chevron.right").font(.footnote).foregroundStyle(.secondary)
        }.contentShape(Rectangle())
      } else {
        VStack(alignment: .leading, spacing: 8) {
          art
          info
        }.contentShape(Rectangle())
      }
    }.buttonStyle(.plain).accessibilityLabel(item.Name).accessibilityValue(spokenDetail)
  }
}
