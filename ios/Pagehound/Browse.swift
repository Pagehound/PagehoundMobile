import Mobile
import SwiftUI

struct Tile: Decodable, Identifiable {
  let ID, Name, Status, Number, RecentID: String
  let Covers: [String]?
  let Count: Int
  let Shared: Bool
  var id: String { self.ID }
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
@MainActor private final class ArtworkWindow {
  let owner = UUID()
  var visible: [String: Int] = [:]
  var forward = true
}

struct ArtworkTiles<Content: View>: View {
  @EnvironmentObject private var app: Library
  @State private var window = ArtworkWindow()
  let rows: [Tile]
  var kind = "Books"
  var ahead = 3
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
          if let b = shelf.book(id) { assets.append(Artwork(b, in: shelf)) }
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
  @State private var tab = "Home"
  var body: some View {
    VStack(spacing: 0) {
      Directory(s: s, kind: tab == "Collections" ? "Collections" : "Books", home: tab == "Home")
        .id(tab)
      let tabs = app.offline ? ["Home", "Library"] : ["Home", "Library", "Collections"]
      HStack(spacing: 0) {
        ForEach(tabs, id: \.self) { title in
          let icon = [
            "Home": "house", "Library": "books", "Collections": "shelves",
          ][title]!
          Button {
            tab = title
          } label: {
            ActionIcon(
              title: title, icon: icon, side: 24, indicator: tab == title ? palette.wash : .clear
            )
            .foregroundStyle(tab == title ? palette.spruce : palette.ink.opacity(0.72))
          }.buttonStyle(.plain).accessibilityLabel(title)
            .accessibilityAddTraits(tab == title ? .isSelected : [])
            .contextMenu { Button(title) { tab = title } }
        }
      }.environment(\.actionColumns, tabs.count)
        .background(palette.paper).overlay(alignment: .top) { Divider() }
    }.background(palette.paper)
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
    if app.offline {
      Text("Offline").font(.footnote)
    } else {
      Button(action: open) {
        HStack(spacing: 8) {
          Image(decorative: "activity").renderingMode(.template).resizable()
            .frame(width: 24, height: 24)
          if size == .regular && !typeSize.isAccessibilitySize {
            Text("Activity").font(.subheadline).fixedSize()
          }
        }.frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
      }.accessibilityLabel("Activity").contextMenu { Button("Activity", action: open) }
    }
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
        EmptyView()
      }.layoutPriority(-1)
      Spacer(minLength: 0)
      ActivityButton()
      if !app.offline {
        Button {
          app.reload()
        } label: {
          Image(systemName: "arrow.clockwise").frame(width: 44, height: 44)
        }.accessibilityLabel("Refresh library").disabled(app.busy)
      }
      if let title = app.client?.serverToolsTitle(), !title.isEmpty {
        Button {
          app.path.append(.administration)
        } label: {
          Image("server_tools").renderingMode(.template).resizable().frame(width: 23, height: 23)
            .frame(width: 44, height: 44)
        }.accessibilityLabel(title).contextMenu {
          Button(title) { app.path.append(.administration) }
        }
      }
      AccountMenu()
    }
  }
}

private struct AccountMenu: View {
  @EnvironmentObject var app: Library
  @EnvironmentObject private var appearance: Appearance
  var body: some View {
    Menu {
      Button { app.path.append(.account) } label: {
        Label("Account settings", image: "account_settings")
      }
      if app.shelf?.Download == true {
        Button { app.path.append(.downloads) } label: { Label("Downloads", image: "downloads") }
      }
      if app.offline {
        Button { app.leaveDownloads() } label: { Label(app.reconnectLabel, image: "reconnect") }
      } else {
        Button { app.path.append(.appearance) } label: { Label("Appearance", image: "appearance") }
      }
      Button { app.requestExit() } label: { Label("Sign out", image: "sign_out") }
    } label: {
      Image(systemName: "person.crop.circle").font(.title2).frame(width: 44, height: 44)
    }
    .accessibilityLabel("Account").accessibilityValue(appearance.themeName)
  }
}
struct Filters: Hashable {
  var query = "", format = "", status = "", order = "", branch = ""
  var applied: Bool { !(format + status + order + branch).isEmpty }
}
private struct LibraryKinds: View {
  @Environment(\.palette) private var palette
  @ScaledMetric(relativeTo: .subheadline) private var titleWidth: CGFloat = 70
  @Binding var selection: String
  private let kinds = [
    ("Books", "volume"), ("Authors", "author"), ("Series", "series"), ("Genres", "genre"),
  ]

  var body: some View {
    HStack(spacing: 0) {
      ViewThatFits(in: .horizontal) {
        row.frame(minWidth: max(512, (titleWidth + 56) * CGFloat(kinds.count)))
        categoryMenu
      }.frame(maxWidth: .infinity, alignment: .leading)
      ActivityButton()
      AccountMenu()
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
          .frame(minWidth: 0, maxWidth: .infinity, minHeight: 48)
          .background(selected ? palette.paper : .clear, in: Capsule())
          .contentShape(Rectangle())
        }.buttonStyle(.plain).accessibilityLabel(title)
          .accessibilityAddTraits(selected ? .isSelected : [])
          .contextMenu { Button(title) { selection = title } }
      }
    }.padding(3).background(palette.ink.opacity(0.06), in: Capsule()).padding(.trailing, 10)
  }
}

struct Directory: View {
  @Environment(\.openServerTools) private var openServerTools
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
  @State private var current: [Tile] = []
  @State private var newest: [Tile] = []
  @State private var showFilters = false
  init(
    s: Shelf, kind: String, group: String = "", heading: String = "", initial: Filters = Filters(),
    home: Bool = false
  ) {
    self.s = s
    self.group = group
    self.heading = heading
    self.home = home
    _kind = State(initialValue: kind)
    _filters = State(initialValue: initial)
  }
  var showHome: Bool { home && filters.query.isEmpty }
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
  var collection: CollectionEntry? { s.Collections?.first { $0.ID == group } }
  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 16) {
        if library {
          LibraryKinds(selection: $kind).onChange(of: kind) { _, _ in
            filters = Filters()
            rows = nil
          }
        } else if heading.isEmpty {
          Masthead()
        } else {
          Text(collection?.Name ?? heading).font(.heading(29))
        }
        if kind == "Authors" && !group.isEmpty { author }
        if kind == "Collections" { CollectionControls(s: s, entry: collection) }
        search
        if rows == nil || app.busy { ProgressView().frame(maxWidth: .infinity) }
        if showHome {
          homeShelves
        } else if let rows {
          if !rows.isEmpty && (filters.applied || !filters.query.isEmpty) {
            Text(
              "\(rows.count) "
                + (directory
                  ? (rows.count == 1 && kind != "Series"
                    ? String(kind.lowercased().dropLast()) : kind.lowercased())
                  : (rows.count == 1 ? "book" : "books"))
            ).font(.subheadline).foregroundStyle(.secondary)
          }
          if rows.isEmpty {
            if collection != nil && !filters.applied && filters.query.isEmpty {
              Text("No books in this collection.")
            } else if s.Items.isEmpty {
              Text("No books yet. Add a book on Pagehound and refresh.")
            } else {
              Text("No matches.")
              if filters.applied {
                Button("Clear filters") { filters = Filters(query: filters.query) }
              }
            }
          }
          grid(rows)
        }
      }.frame(maxWidth: 1080, alignment: .leading).padding(.horizontal, 20).padding(.vertical, 10)
        .frame(maxWidth: .infinity)
    }.scrollDismissesKeyboard(.interactively).background(palette.paper)
      .sheet(isPresented: $showFilters) { filterSheet }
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
    let result = await Task.detached(priority: .userInitiated) { () -> ([Tile], [Tile], [Tile]) in
      func load(_ name: String, _ group: String, _ args: Filters) -> [Tile] {
        let value = c.browse(
          name, group: group, search: args.query, format: args.format, state: args.status,
          order: args.order, branch: args.branch)
        return (try? JSONDecoder().decode([Tile].self, from: Data(value.utf8))) ?? []
      }
      if h {
        let active = load("Books", "", Filters(status: "current", order: "recent"))
        return (
          [], active,
          Array(
            load("Books", "", Filters(status: active.isEmpty ? "" : "new", order: "added")).prefix(
              8))
        )
      }
      return (load(k, g, f), [], [])
    }.value
    guard !Task.isCancelled, app.client === c else { return }
    (rows, current, newest) = result
  }
  var search: some View {
    HStack(spacing: 4) {
      HStack {
        Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
        TextField(
          home ? "Search your library" : "Search " + (directory ? kind.lowercased() : "books"),
          text: $filters.query
        ).autocorrectionDisabled()
        if !filters.query.isEmpty {
          Button {
            filters.query = ""
          } label: {
            Image(systemName: "xmark.circle.fill")
          }.accessibilityLabel("Clear search")
        }
      }.padding(.horizontal, 12).frame(minHeight: 46).background(
        palette.ink.opacity(0.06), in: .rect(cornerRadius: 12))
      if library {
        Menu {
          Button("Filter library") { showFilters = true }
          if filters.applied {
            Button("Clear filters") { filters = Filters(query: filters.query) }
          }
          Button(list ? "Show covers" : "Show list") { list.toggle() }
          if !app.offline {
            Divider()
            Button("Refresh library") { app.reload() }.disabled(app.busy)
            if let title = app.client?.serverToolsTitle(), !title.isEmpty {
              Button { app.path.append(.administration) } label: { Label(title, image: "server_tools") }
            }
          }
        } label: {
          Image(systemName: filters.applied ? "ellipsis.circle.fill" : "ellipsis.circle")
            .font(.title2).frame(width: 44, height: 44)
        }.accessibilityLabel("View options").accessibilityValue(filters.applied ? "Filtered" : "")
      } else if !showHome {
        Button {
          showFilters = true
        } label: {
          Image(
            systemName: filters.applied
              ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle"
          ).font(.title2).frame(width: 44, height: 44)
        }.accessibilityLabel("Filter library")
        Button {
          list.toggle()
        } label: {
          Image(systemName: list ? "square.grid.2x2" : "list.bullet").font(.title3).frame(
            width: 44, height: 44)
        }.accessibilityLabel(list ? "Show covers" : "Show list")
      }
    }
  }
  var filterSheet: some View {
    NavigationStack {
      Form {
        Picker("Format", selection: $filters.format) {
          Text("All formats").tag("")
          Text("Ebooks").tag("epub")
          Text("Audiobooks").tag("audio")
          Text("Read and listen").tag("both")
        }
        Picker("Progress", selection: $filters.status) {
          Text("Any progress").tag("")
          Text("In progress").tag("current")
          Text("Not started").tag("new")
          Text("Finished").tag("finished")
        }
        if !directory {
          Picker("Sort by", selection: $filters.order) {
            Text("Default").tag("")
            Text("Title").tag("title")
            Text("Author").tag("author")
            Text("Last opened").tag("recent")
            Text("Date added").tag("added")
          }
        }
        if let libs = s.Libraries, libs.count > 1 {
          Picker("Library", selection: $filters.branch) {
            Text("All libraries").tag("")
            ForEach(libs) { Text($0.Name).tag($0.ID) }
          }
        }
        Button("Clear filters") { filters = Filters(query: filters.query) }
      }.navigationTitle("Filter library").navigationBarTitleDisplayMode(.inline).toolbar {
        Button("Done") { showFilters = false }
      }
    }.presentationDetents([.medium, .large])
  }
  var author: some View {
    HStack(alignment: .top, spacing: 16) {
      Portrait(id: group, name: heading).frame(width: 98, height: 98)
      VStack(alignment: .leading) {
        if !profile.isEmpty { Text(profile).font(.custom("Literata-Regular", size: 16)) }
        if s.NativeManage && s.Metadata && !group.hasPrefix("name:") {
          Button("Change portrait") { openServerTools("/portraits/" + group) }
        }
      }
    }.task(id: group) {
      guard let c = app.client else { return }
      let text = await Task.detached {
        var error: NSError?
        return c.biography(group, error: &error)
      }.value
      if app.client === c { profile = text }
    }
  }
  @ViewBuilder var homeShelves: some View {
    if let r = current.first, let b = s.book(r.id) {
      let recent = s.book(r.RecentID) ?? b
      let stacked = typeSize.isAccessibilitySize
      let layout =
        stacked
        ? AnyLayout(VStackLayout(alignment: .leading, spacing: 16))
        : AnyLayout(HStackLayout(spacing: 20))
      let cover = Button {
        app.path.append(.detail(b.id))
      } label: {
        Cover(b: b).frame(width: size == .regular ? 176 : 116)
      }.accessibilityLabel(b.Title)
      let summary = VStack(alignment: .leading, spacing: 12) {
        Button {
          app.path.append(.detail(b.id))
        } label: {
          VStack(alignment: .leading, spacing: 4) {
            Text(b.Title).font(.heading(size == .regular ? 36 : 27))
              .fixedSize(horizontal: false, vertical: true)
            Text(b.byline).font(.subheadline).foregroundStyle(.secondary)
          }.multilineTextAlignment(.leading)
        }.buttonStyle(.plain).accessibilityLabel(b.Title)
        VStack(alignment: .leading, spacing: 4) {
          if recent.audio {
            if let ch = recent.chapter(recent.Place.Seconds), ch != recent.Title {
              Text(ch).font(.subheadline)
            }
            Wave(progress: recent.Place.Seconds / recent.duration).frame(height: 32)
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
          BookButtons(s: s, b: b, recent: recent)
        }.frame(maxWidth: .infinity, alignment: .leading)
      }.padding(.top, 8).padding(.bottom, size == .regular ? 8 : 0)
    }
    if current.count > 1 {
      shelfHeading("In progress", "current", "recent")
      ScrollView(.horizontal, showsIndicators: false) {
        LazyHStack(spacing: 16) {
          ArtworkTiles(rows: Array(current.dropFirst().prefix(8))) { item in
            if let b = s.book(item.id) {
              BookRow(s: s, item: item, kind: "Books", directory: false, list: true).frame(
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
    if rows != nil && s.Items.isEmpty { Text("No books yet. Add a book on Pagehound and refresh.") }
  }
  func shelfHeading(_ name: String, _ status: String, _ order: String) -> some View {
    HStack {
      Text(name).font(.heading(24))
      Spacer()
      Button("See all") {
        app.path.append(.group("Books", "", name, Filters(status: status, order: order)))
      }.frame(
        minHeight: 44)
    }
  }
  func grid(_ rows: [Tile]) -> some View {
    LazyVGrid(columns: columns, alignment: .leading, spacing: 20) {
      ArtworkTiles(rows: rows, kind: directory ? kind : "Books",
                   ahead: listMode ? 5 : 2 * columnCount) { row in
        BookRow(s: s, item: row, kind: kind, directory: directory, list: listMode, filters: filters)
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
      Cover(b: b).aspectRatio(2 / 3, contentMode: .fit)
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
        Text(b.byline).font(.subheadline).foregroundStyle(.secondary).lineLimit(2)
        if let last = s.book(item.RecentID) {
          Text(last.location).font(.footnote).monospacedDigit().foregroundStyle(palette.spruce)
        } else if item.Status == "Finished" || !b.Pair.isEmpty {
          Text(item.Status == "Finished" ? "Finished" : "Read and listen")
            .font(.footnote).foregroundStyle(.secondary)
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
  var body: some View {
    Button {
      if directory {
        app.path.append(
          .group(
            kind, item.ID, item.Name,
            Filters(
              query: filters.query, format: filters.format, status: filters.status,
              branch: filters.branch)))
      } else {
        app.path.append(.detail(item.ID))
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
    }.buttonStyle(.plain).accessibilityLabel(item.Name).accessibilityValue(
      directory ? "\(item.Count) books" : s.book(item.RecentID)?.location ?? item.Status)
  }
}
