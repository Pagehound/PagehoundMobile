import Mobile
import SwiftUI

struct SelectBooks: View {
  @EnvironmentObject var app: Library
  @Environment(\.dismiss) var dismiss
  let collectionID: String
  let filters: Filters
  @State private var q = ""
  @State private var removal: Book?
  var body: some View {
    NavigationStack {
      if let s = app.shelf?.scoped(filters), let entry = s.Collections?.first(where: { $0.ID == collectionID }),
        !entry.Shared
      {
        List {
          if !app.error.isEmpty { Text(app.error).foregroundStyle(.red) }
          ForEach(
            s.works.filter {
              q.isEmpty || $0.Title.localizedCaseInsensitiveContains(q)
                || $0.byline.localizedCaseInsensitiveContains(q)
            }.sorted { $0.Title < $1.Title }
          ) { b in
            HStack {
              Cover(b: b).frame(width: 38)
              Text(b.Title)
              Spacer()
              if entry.includes(b, in: s) {
                Button("Remove") { removal = b }
              } else {
                Button("Add") { app.manage("add", entry.ID, "", b.ID, entry.Revision, filters: filters) }
              }
            }.buttonStyle(.borderless)
          }
        }.environment(\.browseFilters, filters).searchable(text: $q, prompt: "Find a book")
          .navigationTitle(entry.Name).navigationBarTitleDisplayMode(.inline)
          .toolbar { Button("Done") { dismiss() } }
          .confirmationDialog(
            "Remove this book from \(entry.Name)?",
            isPresented: Binding(get: { removal != nil }, set: { if !$0 { removal = nil } }),
            titleVisibility: .visible, presenting: removal
          ) { b in
            Button("Remove", role: .destructive) {
              app.manage("remove", entry.ID, "", b.ID, entry.Revision, filters: filters)
            }
          }
      }
    }
  }
}
struct NoteActions: View {
  @EnvironmentObject var app: Library
  let book: Book, m: Mark, notes: Bool
  @State private var edit = false
  @State private var remove = false
  @State private var label = ""
  @State private var revision: Int64 = 0
  var body: some View {
    if notes {
      Button {
        label = m.Label
        revision = book.BookmarksRevision
        edit = true
      } label: {
        Image("edit").frame(width: 44, height: 44)
      }.accessibilityLabel("Edit bookmark note")
        .alert("Edit bookmark", isPresented: $edit) {
          TextField("Private note", text: $label)
          Button("Save") { app.manage("bookmarkNote", book.ID, m.ID, label, revision) }.disabled(
            label.utf8.count > 300)
          Button("Cancel", role: .cancel) {}
        }
    }
    Button {
      remove = true
    } label: {
      Image("trash").frame(width: 44, height: 44)
    }.accessibilityLabel("Remove bookmark")
      .confirmationDialog(
        notes ? "Remove this bookmark?" : "Permanently delete this bookmark?", isPresented: $remove,
        titleVisibility: .visible
      ) {
        Button("Remove", role: .destructive) {
          if notes {
            app.manage("removeBookmark", book.ID, m.ID, "", book.BookmarksRevision)
          } else {
            app.edit(book, "unbookmark", m.ID)
          }
        }
      }
  }
}
struct UndoMark: View {
  @EnvironmentObject var app: Library
  let book: Book
  var body: some View {
    if let m = book.Removed, m.Revision == book.BookmarksRevision {
      TimelineView(.periodic(from: .now, by: 1)) { context in
        if context.date.timeIntervalSince1970 * 1000 < Double(m.Until) {
          Button("Undo bookmark removal") {
            app.manage("restoreBookmark", book.ID, m.Mark.ID, "", m.Revision)
          }
        }
      }
    }
  }
}
private struct MetadataEditor: View {
  @EnvironmentObject var app: Library
  @Environment(\.dismiss) var dismiss
  let b: Book
  let original: [String: String]
  @State var draft: [String: String]
  init(b: Book) {
    self.b = b
    let values = [
      "title": b.Title, "author": (b.Contributors ?? []).map { $0.Name }.joined(separator: "; "),
      "series": b.Series, "number": b.Number, "genres": (b.Genres ?? []).joined(separator: ", "),
      "description": b.Description,
    ]
    original = values
    _draft = State(initialValue: values)
  }
  var body: some View {
    NavigationStack {
      Form {
        if !app.error.isEmpty { Text(app.error).foregroundStyle(.red) }
        input("Title", "title")
        input("Authors separated by semicolons", "author")
        input("Primary series", "series")
        input("Series number", "number")
        input("Genres separated by commas", "genres")
        input("Description", "description")
      }.navigationTitle("Edit metadata").navigationBarTitleDisplayMode(.inline)
        .toolbar {
          ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
          ToolbarItem(placement: .confirmationAction) {
            Button("Save changes") {
              let delta = draft.filter { original[$0.key] != $0.value }
              if let data = try? JSONEncoder().encode(delta) {
                app.manage(
                  "metadata", b.ID, String(decoding: data, as: UTF8.self), "", b.MetadataRevision
                ) { dismiss() }
              }
            }.disabled(draft == original || draft["title"]?.isEmpty == true)
          }
        }
    }
  }
  func input(_ label: String, _ key: String) -> some View {
    VStack(alignment: .leading) {
      Text(label).font(.footnote).foregroundStyle(.secondary)
      TextField(
        label, text: Binding(get: { draft[key] ?? "" }, set: { draft[key] = $0 }), axis: .vertical
      ).lineLimit(key == "description" ? 3...10 : 1...3)
    }
  }
}
private struct CollectionLinks: View {
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book
  @State private var name = ""
  @State private var naming = false
  @State private var remove: CollectionEntry?
  var body: some View {
    DisclosureGroup {
      ForEach((s.Collections ?? []).filter {
        !$0.Shared || ($0.Items ?? []).contains { id in
          (id == b.ID || id == b.Pair) && s.book(id)?.personal == false
        }
      }) { entry in
        HStack {
          Text(entry.Name)
          Spacer()
          if entry.Shared {
            Text("Shared").foregroundStyle(.secondary)
          } else if entry.includes(b, in: s) {
            Button("Remove") { remove = entry }
          } else {
            Button("Add") { app.manage("add", entry.ID, "", b.ID, entry.Revision, filters: s.filters) }
          }
        }.frame(minHeight: 44)
      }
      Button("Create and add", icon: "add") {
        name = ""
        naming = true
      }
    } label: {
      Label("Collections", image: "shelves")
    }.alert("Create and add", isPresented: $naming) {
      TextField("Collection name", text: $name)
      Button("Save") { app.manage("create", "", name, b.ID, filters: s.filters) }.disabled(name.isEmpty)
      Button("Cancel", role: .cancel) {}
    }.confirmationDialog(
      "Remove this book from the collection?",
      isPresented: Binding(get: { remove != nil }, set: { if !$0 { remove = nil } }),
      titleVisibility: .visible, presenting: remove
    ) { entry in
      Button("Remove", role: .destructive) {
        app.manage("remove", entry.ID, "", b.ID, entry.Revision, filters: s.filters)
      }
    }
  }
}
struct PlaceDecision: View {
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book
  var body: some View {
    let editions = [s.ebook(b), s.audio(b)].compactMap { $0 }
    ForEach(editions) { ed in
      if let h = ed.Held?.first {
        Text("Where should listening resume?").font(.heading(20))
        HStack {
          Button("Keep " + clock(ed.Place.Seconds)) {
            app.manage("keep", ed.ID, h.ID, "", h.Revision, observed: ed)
          }
          Button("Use " + clock(h.Seconds)) {
            app.manage("accept", ed.ID, h.ID, "", h.Revision, observed: ed)
          }
        }
      }
    }

  }
}
struct Organize: View {
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book
  let actions: [String: [SharingAction]]
  var editions: [Book] { [s.ebook(b), s.audio(b)].compactMap { $0 } }
  var people: [Named] {
    var seen = Set<String>()
    return editions.flatMap { $0.Contributors ?? [] }.filter { seen.insert($0.Name).inserted }
  }
  var series: [SeriesEntry] {
    var seen = Set<String>()
    return editions.flatMap { $0.SeriesList ?? [] }.filter {
      seen.insert($0.ID.isEmpty ? $0.Name : $0.ID).inserted
    }
  }
  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      if let narrators = s.audio(b)?.Narrators, !narrators.isEmpty {
        Text("Narrated by " + narrators.joined(separator: ", ")).foregroundStyle(.secondary)
      }
      if !app.offline { CollectionLinks(s: s, b: b) }
      DisclosureGroup {
        ForEach(editions) { book in
          EditionActions(s: s, b: book, actions: actions[book.ID] ?? [])
        }
        if let ebook = s.ebook(b), let audio = s.audio(b),
           ebook.Pair == audio.ID, audio.Pair == ebook.ID {
          ProgressControls(s: s, b: ebook, both: true)
        }
      } label: {
        Label("Manage editions", image: "editions")
      }
      ScrollView(.horizontal, showsIndicators: false) {
        HStack(spacing: 16) {
          ForEach(people) { a in
            Button(a.Name) {
              app.path.append(
                .group("Authors", a.ID.isEmpty ? "name:" + a.Name : a.ID, a.Name, s.filters))
            }
          }
          ForEach(series.indices, id: \.self) { i in
            let r = series[i]
            Button(r.Name + " " + r.Number) {
              app.path.append(
                .group(
                  "Series", r.ID.isEmpty ? "name:" + r.Name : r.ID, r.Name, s.filters))
            }
          }
          ForEach(Set(editions.flatMap { $0.Genres ?? [] }).sorted(), id: \.self) { g in
            Button(g) { app.path.append(.group("Genres", g, g, s.filters)) }
          }
        }.frame(minHeight: 44)
      }
    }
  }
}
private struct EditionActions: View {
  @Environment(\.openServerTools) private var openServerTools
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book, actions: [SharingAction]
  @State private var editing = false
  var details: [String] {
    [
      b.Subtitle, b.personal ? "" : s.name(of: b), b.Publisher,
      b.PublishedYear, b.Language, b.ISBN.isEmpty ? "" : "ISBN " + b.ISBN,
      b.ASIN.isEmpty ? "" : "ASIN " + b.ASIN, (b.Tags ?? []).joined(separator: ", "),
    ].filter { !$0.isEmpty }
  }
  var body: some View {
    VStack(alignment: .leading, spacing: 14) {
      Divider()
      Text(b.format + ", " + b.Title).font(.heading(21))
      if b.personal { Label("Private", image: "lock").accessibilityLabel("Private") }
      if b.Place.Finished {
        Text("Finished")
      } else if b.Place.started {
        Text(b.audio ? clock(b.Place.Seconds) + " of " + clock(b.duration)
             : "Section \((b.Place.Spine ?? 0)+1), paragraph \(b.Place.Paragraph+1)")
      }
      if !details.isEmpty { Text(details.joined(separator: "\n")).foregroundStyle(.secondary) }
      ProgressControls(s: s, b: b, both: false)
      if !app.offline {
        SharingCommands(book: b, actions: actions)
        if s.hasScopes {
          MatchingEditions(s: s, b: b, paired: !b.audio && s.book(b.Pair) != nil)
        }
      }
      if s.Metadata {
        Button("Edit metadata", icon: "edit") { editing = true }
        if s.NativeManage {
          Button("Change cover", icon: "artwork") { openServerTools("/covers/" + b.ID) }
          Button("Match or restore metadata", icon: "lookup") { openServerTools("/edit/" + b.ID) }
        }
      }
      if b.audio && s.NativeManage && s.Convert {
        Button("Convert audio", icon: "convert") { openServerTools("/convert/" + b.ID) }
      }
    }.frame(maxWidth: .infinity, alignment: .leading).sheet(isPresented: $editing) {
      MetadataEditor(b: b)
    }
  }
}
private struct ProgressControls: View {
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book, both: Bool
  @State private var confirmation: ProgressRequest?
  @State private var restore: Book?
  private var mate: Book? { s.Items.book(b.Pair) }
  private var modern: Bool { b.supportsProgress(with: mate) }
  private func action(_ action: ProgressAction) -> some View {
    let request = ProgressRequest(edition: b, companion: mate, action: action, both: both)
    let icon: String
    switch action {
    case .finish: icon = "finished"
    case .unfinished: icon = "unfinished"
    case .reset: icon = "reset_progress"
    }
    return Button(request.label, icon: icon) {
      if action == .reset || !modern || both { confirmation = request }
      else { app.progress(request) }
    }.frame(minHeight: 44).disabled(app.busy || app.blocked)
  }
  @ViewBuilder private var progress: some View {
    if (b.audio || s.Download) && b.compatibleProgress(with: mate) && !b.held &&
        mate?.held != true && (modern || !app.offline && (b.Pair.isEmpty || s.book(b.Pair) != nil)) {
      if !both {
        if modern || b.audio || b.Place.Spine != nil {
          action(b.Place.Finished ? .unfinished : .finish)
        }
        if (modern || b.Pair.isEmpty) && (b.Place.started || b.Place.Finished) {
          action(.reset)
        }
      } else if s.Download, let mate {
        Divider()
        if !b.Place.Finished && !mate.Place.Finished && (modern || b.Place.Spine != nil) {
          action(.finish)
        } else if modern && b.Place.Finished && mate.Place.Finished {
          action(.unfinished)
        }
        if b.Place.started || b.Place.Finished || mate.Place.started || mate.Place.Finished {
          action(.reset)
        }
      }
    }
    if !both && !app.offline && (b.audio || s.Download) && b.Previous != nil {
      Button("Restore previous place", icon: "restore") { restore = b }.frame(minHeight: 44)
        .confirmationDialog("Restore the previous saved place?",
          isPresented: Binding(get: { restore != nil }, set: { if !$0 { restore = nil } }),
          titleVisibility: .visible, presenting: restore
        ) { book in
          Button("Restore previous place") {
            app.manage("return", book.ID, "", "", book.Previous?.Place.Revision ?? 0, observed: book)
          }
        }
    }
  }
  var body: some View {
    VStack(alignment: .leading, spacing: 0) { progress }
    .alert(
      confirmation?.question ?? "",
      isPresented: Binding(get: { confirmation != nil }, set: { if !$0 { confirmation = nil } }),
      presenting: confirmation
    ) { request in
      Button("Cancel", role: .cancel) {}
      Button(request.label, role: request.action == .reset ? .destructive : nil) {
        app.progress(request)
      }
    } message: { request in
      if let consequence = request.consequence { Text(consequence) }
    }
  }
}
private struct MatchingEditions: View {
  @EnvironmentObject private var app: Library
  @Environment(\.palette) private var palette
  let s: Shelf, b: Book, paired: Bool
  @State private var query = ""
  @State private var choosing = false
  @State private var selected: Book?
  @State private var separating = false

  private func eligible(_ other: Book) -> Bool {
    guard other.audio != b.audio, b.Pair != other.ID, s.includes(other) else { return false }
    return b.personal || other.personal || (s.Manage && b.Pair.isEmpty && other.Pair.isEmpty)
  }

  private var question: String {
    guard let other = selected, !b.Pair.isEmpty || !other.Pair.isEmpty else { return "Join editions?" }
    return "Use \(other.Title) from \(s.name(of: other)) instead?"
  }

  var body: some View {
    if s.Items.contains(where: eligible) {
      DisclosureGroup(isExpanded: $choosing) {
        if choosing {
          VStack(alignment: .leading, spacing: 12) {
            TextField("Find an edition", text: $query).textFieldStyle(.roundedBorder)
            ForEach(Array(s.Items.lazy.filter { other in
              eligible(other) && (query.isEmpty || other.Title.localizedCaseInsensitiveContains(query)
                || other.byline.localizedCaseInsensitiveContains(query))
            }.prefix(30))) { other in
              Button { selected = other } label: {
                VStack(alignment: .leading, spacing: 4) {
                  Text(other.Title)
                  Text(other.byline)
                  Text(s.name(of: other)).font(.subheadline).foregroundStyle(palette.ink.opacity(0.78))
                }.multilineTextAlignment(.leading)
                  .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                  .contentShape(Rectangle())
              }
            }
          }
        }
      } label: {
        Label(b.Pair.isEmpty ? "Join editions" : "Change match", image: "link_editions")
      }.alert(
        question, isPresented: Binding(get: { selected != nil }, set: { if !$0 { selected = nil } }),
        presenting: selected
      ) { other in
        Button("Cancel", role: .cancel) {}
        Button(b.Pair.isEmpty && other.Pair.isEmpty ? "Join editions" : "Change match") {
          choosing = false
          app.edit(b, "join", other.ID, companion: other)
        }
      } message: { other in
        if !b.Pair.isEmpty || !other.Pair.isEmpty {
          Text("Other readers keep their matches.")
        } else if b.personal || other.personal {
          Text("Only you will see these editions together.")
        } else {
          Text("Readers with access to both editions will see one book unless they chose a different match.")
        }
      }
    }
    if paired, let mate = s.book(b.Pair), b.personal || mate.personal || s.Manage {
      Button("Separate editions", icon: "unlink_editions") { separating = true }
        .confirmationDialog(
          b.personal || mate.personal ? "Separate these editions for you?"
            : "Separate these editions for the whole library?",
          isPresented: $separating, titleVisibility: .visible
        ) {
          Button("Separate editions", role: .destructive) { app.edit(b, "separate") }
        }
    }
  }
}

private struct AccountButton: View {
  let title: String
  let icon: String
  var opensPage = true
  let action: () -> Void

  var body: some View {
    Button(action: action) {
      HStack(spacing: 12) {
        Image(decorative: icon).renderingMode(.template).resizable().frame(width: 24, height: 24)
        Text(title).multilineTextAlignment(.leading)
        Spacer(minLength: 0)
        if opensPage {
          Image(systemName: "chevron.right").font(.footnote).foregroundStyle(.secondary)
        }
      }.frame(minHeight: 48).contentShape(Rectangle())
    }.accessibilityLabel(title)
  }
}

private struct AccountLink: View {
  let title: String
  let destination: String
  let icon: String
  @Environment(\.openServerTools) private var open
  init(_ title: String, _ destination: String, icon: String) {
    self.title = title
    self.destination = destination
    self.icon = icon
  }
  var body: some View {
    AccountButton(title: title, icon: icon) { open(destination) }
  }
}
struct Administration: View {
  @EnvironmentObject var app: Library
  @Environment(\.palette) var palette
  @Environment(\.dismiss) var dismiss
  let s: Shelf
  var body: some View {
    let title = app.client?.serverToolsTitle() ?? ""
    ScrollView {
      VStack(alignment: .leading, spacing: 6) {
        if !title.isEmpty {
          Text(title).font(.heading(30))
          if s.canUpload(from: Filters()) || s.Convert {
            Text("Books").font(.heading(22)).padding(.top, 16)
            if s.canUpload(from: Filters()) {
              AccountLink("Upload book", "/upload", icon: "upload").disabled(!app.pendingDecision.isEmpty)
            }
            if s.Convert { AccountLink("Convert to EPUB", "/epub", icon: "convert") }
          }
          if s.Invite && !s.Admin {
            Text("People").font(.heading(22)).padding(.top, 16)
            AccountLink("Add reader", "/add-reader", icon: "add_reader")
          }
          if s.Admin || s.Install {
            Text("Server").font(.heading(22)).padding(.top, 16)
            if s.Admin { AccountLink("Server settings and readers", "/admin", icon: "server_tools") }
            if s.Install { AccountLink("Install a theme", "/themes", icon: "appearance") }
          }
        }
      }.frame(maxWidth: 700, alignment: .leading).padding(20)
    }.frame(maxWidth: .infinity).background(palette.paper)
      .task(id: title) { if title.isEmpty { dismiss() } }
  }
}
struct Account: View {
  @EnvironmentObject var app: Library
  @Environment(\.palette) var palette
  let s: Shelf
  var body: some View {
    ScrollView {
      VStack(alignment: .leading, spacing: 20) {
        Text("Account").font(.heading(30))
        Text(s.Username)
        Text(app.client?.server() ?? "").textSelection(.enabled)
        VStack(spacing: 0) {
          if s.Download || app.client?.storagePaused() == true {
            AccountButton(title: "Downloads", icon: "downloads") { app.path.append(.downloads) }
          }
          if app.offline {
            AccountButton(title: app.reconnectLabel, icon: "reconnect", opensPage: false) {
              app.leaveDownloads()
            }
          } else {
            AccountButton(title: "Appearance", icon: "appearance") { app.path.append(.appearance) }
          }
          AccountButton(title: "Sign out", icon: "sign_out", opensPage: false) { app.requestExit() }
        }
        PrivacyPolicyLink(inAccount: true)
        if !app.offline {
          Text("Read Along").font(.heading(22))
          if let pref = app.preferences {
            FollowPicker(
              title: "Account default",
              selection: Binding(
                get: { pref.Follow }, set: { app.changePreferences($0, pref.Highlight) })
            )
            Toggle(
              "Mark the narrated paragraph",
              isOn: Binding(
                get: { pref.Highlight }, set: { app.changePreferences(pref.Follow, $0) }))
          }
          Toggle(
            "Mark the ebook finished when I finish listening",
            isOn: Binding(
              get: { s.MarkRead },
              set: { app.manage("finishPreference", "", String($0), "", s.FinishRevision) }))
          if let choices = s.UploadOptions, choices.Enabled, let usage = choices.usage {
            Text(usage).foregroundStyle(palette.ink.opacity(0.78))
          }
          if let libraries = s.Libraries, !libraries.isEmpty {
            DisclosureGroup {
              ForEach(libraries) { lib in
                Text(lib.Name).frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
              }
            } label: {
              HStack(spacing: 12) {
                Image(decorative: "books").renderingMode(.template).frame(width: 24, height: 24)
                Text("Libraries")
              }.frame(minHeight: 44)
            }
          }
          if s.NativeManage {
            AccountLink("Account preferences and sessions", "/settings", icon: "account_settings")
          } else {
            Text("Update Pagehound on the server and sign in again for account management.").font(
              .footnote)
          }
        }
      }.padding(20).frame(maxWidth: 700, alignment: .leading)
    }.frame(maxWidth: .infinity).background(palette.paper)
  }
}
struct ActivityJob: Decodable, Identifiable {
  let ID, Item, Ebook, Kind, State: String
  let Progress: Int
  let Cause: String?
  let Revision: Int64?
  let Expired: Bool
  let Refresh: Bool
  var id: String { self.ID }
}
struct Activity: View {
  @Environment(\.openServerTools) private var openServerTools
  @EnvironmentObject var app: Library
  let s: Shelf
  let visit: UUID
  @State private var visible = false
  @State var jobs: [ActivityJob]?
  @State private var counter = 0
  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 20) {
        HStack {
          Text("Activity").font(.heading(28))
          Spacer()
          Button("Refresh") { counter += 1 }
        }
        if jobs == nil { ProgressView() }
        if jobs?.isEmpty == true { Text("No jobs yet.") }
        ForEach(jobs ?? []) { j in
          if let b = s.book(j.Item) {
            let cover = s.ebook(b) ?? b
            Button {
              if j.Kind == "align" {
                app.poll(cover.ID) {
                  if visible && app.path.last == .activity(visit) {
                    app.path.append(.detail(cover.ID))
                  }
                }
              } else if !s.NativeManage {
                app.path.append(.detail(cover.ID))
              } else {
                openServerTools("/activity?job=" + j.ID)
              }
            } label: {
              HStack(spacing: 16) {
                Cover(b: cover).frame(width: 80)
                VStack(alignment: .leading, spacing: 6) {
                  Text(
                    j.Kind == "align" ? "Read Along analysis" : "Convert to " + j.Kind.uppercased()
                  ).foregroundStyle(.secondary)
                  Text(b.Title).font(.heading(23))
                  Text(j.Expired ? "Expired" : j.Kind == "align"
                       ? analysisStatus(j.State, cause: j.Cause) : j.State.capitalized)
                  if ["running", "paused", "queued"].contains(j.State) {
                    ProgressView(value: Double(j.Progress), total: 100)
                  }
                }.frame(maxWidth: .infinity, alignment: .leading)
              }.contentShape(Rectangle())
            }.buttonStyle(.plain)
            if j.Kind == "align", !j.Expired, let e = s.ebook(b), let a = s.audio(b),
               a.ID == j.Item, e.ID == j.Ebook, e.Pair == a.ID, a.Pair == e.ID,
               let revision = j.Revision, let current = e.Analysis, !j.ID.isEmpty,
               current.ID == j.ID, current.Revision == revision, current.State == j.State {
              AnalysisCommands(s: s, e: e, a: a, compact: true)
            }
          }
        }
      }.padding(20).frame(maxWidth: 960)
    }.onAppear { visible = true }.onDisappear { visible = false }.task(id: counter) {
      guard let c = app.client else { return }
      while !Task.isCancelled {
        do {
          let data = try await Task.detached {
            var e: NSError?
            let value = c.activity(&e)
            if let e { throw e }
            return try JSONDecoder().decode([ActivityJob].self, from: Data(value.utf8))
          }.value
          guard app.client === c, !Task.isCancelled else { return }
          jobs = data
          var checked = Set<String>()
          for job in data where job.Refresh && checked.insert(job.Ebook).inserted {
            app.poll(job.Ebook)
            if checked.count == 4 { break }
          }
          try await Task.sleep(for: .seconds(12))
        } catch {
          if !Task.isCancelled { app.fail(c, error) }
          return
        }
      }
    }
  }
}
