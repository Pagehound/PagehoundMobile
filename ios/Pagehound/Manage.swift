import Mobile
import SwiftUI

struct CollectionControls: View {
  @EnvironmentObject var app: Library
  @Environment(\.dismiss) var dismiss
  let s: Shelf, entry: CollectionEntry?
  @State private var name = ""
  @State private var naming = false
  @State private var deleting = false
  @State private var choosing = false
  var body: some View {
    Group {
      if let entry {
        if entry.Shared {
          Text("Shared collection").foregroundStyle(.secondary)
        } else {
          HStack {
            Button("Add books") { choosing = true }.buttonStyle(.bordered)
            Spacer()
            Button("Rename") {
              name = entry.Name
              naming = true
            }
            Button("Delete", role: .destructive) { deleting = true }
          }.sheet(isPresented: $choosing) { SelectBooks(collectionID: entry.ID) }
            .confirmationDialog(
              "Delete “\(entry.Name)”? The books stay in your library.", isPresented: $deleting,
              titleVisibility: .visible
            ) {
              Button("Delete collection", role: .destructive) {
                app.manage("delete", entry.ID, "", "", entry.Revision) { dismiss() }
              }
            }
        }
      } else {
        HStack {
          Text("Collections").font(.heading(26))
          Spacer()
          Button("New collection") {
            name = ""
            naming = true
          }
        }
      }
    }.alert(entry == nil ? "New collection" : "Rename collection", isPresented: $naming) {
      TextField("Collection name", text: $name)
      Button("Save") {
        app.manage(
          entry == nil ? "create" : "rename", entry?.ID ?? "", name, "", entry?.Revision ?? 0)
      }.disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
      Button("Cancel", role: .cancel) {}
    }
  }
}
private struct SelectBooks: View {
  @EnvironmentObject var app: Library
  @Environment(\.dismiss) var dismiss
  let collectionID: String
  @State private var q = ""
  @State private var removal: Book?
  var body: some View {
    NavigationStack {
      if let s = app.shelf, let entry = s.Collections?.first(where: { $0.ID == collectionID }),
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
              if entry.includes(b) {
                Button("Remove") { removal = b }
              } else {
                Button("Add") { app.manage("add", entry.ID, "", b.ID, entry.Revision) }
              }
            }.buttonStyle(.borderless)
          }
        }.searchable(text: $q, prompt: "Find a book")
          .navigationTitle(entry.Name).navigationBarTitleDisplayMode(.inline)
          .toolbar { Button("Done") { dismiss() } }
          .confirmationDialog(
            "Remove this book from \(entry.Name)?",
            isPresented: Binding(get: { removal != nil }, set: { if !$0 { removal = nil } }),
            titleVisibility: .visible, presenting: removal
          ) { b in
            Button("Remove", role: .destructive) {
              app.manage("remove", entry.ID, "", b.ID, entry.Revision)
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
        Image(systemName: "pencil").frame(width: 44, height: 44)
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
      Image(systemName: "trash").frame(width: 44, height: 44)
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
    DisclosureGroup("Collections") {
      ForEach((s.Collections ?? []).filter { !$0.Shared || $0.includes(b) }) { entry in
        HStack {
          Text(entry.Name)
          Spacer()
          if entry.Shared {
            Text("Shared").foregroundStyle(.secondary)
          } else if entry.includes(b) {
            Button("Remove") { remove = entry }
          } else {
            Button("Add") { app.manage("add", entry.ID, "", b.ID, entry.Revision) }
          }
        }.frame(minHeight: 44)
      }
      Button("Create and add") {
        name = ""
        naming = true
      }
    }.alert("Create and add", isPresented: $naming) {
      TextField("Collection name", text: $name)
      Button("Save") { app.manage("create", "", name, b.ID) }.disabled(name.isEmpty)
      Button("Cancel", role: .cancel) {}
    }.confirmationDialog(
      "Remove this book from the collection?",
      isPresented: Binding(get: { remove != nil }, set: { if !$0 { remove = nil } }),
      titleVisibility: .visible, presenting: remove
    ) { entry in
      Button("Remove", role: .destructive) {
        app.manage("remove", entry.ID, "", b.ID, entry.Revision)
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
            app.manage("keep", ed.ID, h.ID, "", h.Revision)
          }
          Button("Use " + clock(h.Seconds)) { app.manage("accept", ed.ID, h.ID, "", h.Revision) }
        }
      }
    }

  }
}
struct Organize: View {
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book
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
      CollectionLinks(s: s, b: b)
      DisclosureGroup("Manage editions") {
        ForEach(editions) { book in
          EditionActions(
            s: s, b: book,
            paired: book.ID == editions.first?.ID && editions.count == 2
              && !editions.contains {
                $0.MigrationHeld || $0.ListeningHeld || !($0.Held ?? []).isEmpty
              })
        }
      }
      ScrollView(.horizontal, showsIndicators: false) {
        HStack(spacing: 16) {
          ForEach(people) { a in
            Button(a.Name) {
              app.path.append(
                .group("Authors", a.ID.isEmpty ? "name:" + a.Name : a.ID, a.Name, Filters()))
            }
          }
          ForEach(series.indices, id: \.self) { i in
            let r = series[i]
            Button(r.Name + " " + r.Number) {
              app.path.append(
                .group(
                  "Series", r.ID.isEmpty ? "name:" + r.Name : r.ID, r.Name, Filters()))
            }
          }
          ForEach(Set(editions.flatMap { $0.Genres ?? [] }).sorted(), id: \.self) { g in
            Button(g) { app.path.append(.group("Genres", g, g, Filters())) }
          }
        }.frame(minHeight: 44)
      }
    }
  }
}
private struct EditionActions: View {
  @Environment(\.openServerTools) private var openServerTools
  @EnvironmentObject var app: Library
  let s: Shelf, b: Book, paired: Bool
  @State private var editing = false
  @State private var op = ""
  var details: [String] {
    [
      b.Subtitle, s.Libraries?.first { $0.ID == b.Library }?.Name ?? "", b.Publisher,
      b.PublishedYear, b.Language, b.ISBN.isEmpty ? "" : "ISBN " + b.ISBN,
      b.ASIN.isEmpty ? "" : "ASIN " + b.ASIN, (b.Tags ?? []).joined(separator: ", "),
    ].filter { !$0.isEmpty }
  }
  var question: String {
    switch op {
    case "reset": return "Reset this edition on every device? Bookmarks will stay."
    case "return": return "Restore the previous saved place?"
    case "finishBoth": return "Mark both editions finished?"
    case "resetBoth": return "Reset both editions on every device?"
    default: return op == "finish" ? "Mark this edition finished?" : "Mark this edition unfinished?"
    }
  }
  var body: some View {
    VStack(alignment: .leading, spacing: 14) {
      Divider()
      Text((b.audio ? "Audiobook, " : "Ebook, ") + b.Title).font(.heading(21))
      Text(
        b.Place.Finished
          ? "Finished"
          : b.audio
            ? clock(b.Place.Seconds) + " of " + clock(b.duration)
            : "Section \((b.Place.Spine ?? 0)+1), paragraph \(b.Place.Paragraph+1)")
      Text(details.joined(separator: "\n")).foregroundStyle(.secondary)
      if b.audio || s.Download {
        Button(b.Place.Finished ? "Mark unfinished" : "Mark finished") {
          op = b.Place.Finished ? "unfinished" : "finish"
        }
        if b.Place.Revision > 0 { Button("Mark unread") { op = "reset" } }
        if b.Previous != nil { Button("Restore previous place") { op = "return" } }
      }
      if paired && s.Download {
        Button("Finish both") { op = "finishBoth" }
        Button("Reset both") { op = "resetBoth" }
      }
      if s.Metadata {
        Button("Edit metadata") { editing = true }
        if s.NativeManage {
          Button("Change cover") { openServerTools("/covers/" + b.ID) }
          Button("Match or restore metadata") { openServerTools("/edit/" + b.ID) }
        }
      }
      if b.audio && s.NativeManage && s.Convert {
        Button("Convert audio") { openServerTools("/convert/" + b.ID) }
      }
    }.frame(maxWidth: .infinity, alignment: .leading).sheet(isPresented: $editing) {
      MetadataEditor(b: b)
    }
    .confirmationDialog(
      question, isPresented: Binding(get: { !op.isEmpty }, set: { if !$0 { op = "" } }),
      titleVisibility: .visible, presenting: op
    ) { action in
      Button("Confirm", role: .destructive) {
        app.manage(action, b.ID, "", "", b.Previous?.Place.Revision ?? 0)
      }
    }
  }
}
private struct AccountButton: View {
  let title: String
  var icon: String?
  var opensPage = true
  let action: () -> Void

  var body: some View {
    Button(action: action) {
      HStack(spacing: 12) {
        if let icon {
          Image(decorative: icon).renderingMode(.template).resizable().frame(width: 24, height: 24)
        }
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
  let icon: String?
  @Environment(\.openServerTools) private var open
  init(_ title: String, _ destination: String, icon: String? = nil) {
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
          if s.Upload || s.Convert {
            Text("Books").font(.heading(22)).padding(.top, 16)
            if s.Upload { AccountLink("Upload to Pagehound", "/upload") }
            if s.Convert { AccountLink("Convert to EPUB", "/epub") }
          }
          if s.Invite && !s.Admin {
            Text("People").font(.heading(22)).padding(.top, 16)
            AccountLink("Add reader", "/add-reader")
          }
          if s.Admin || s.Install {
            Text("Server").font(.heading(22)).padding(.top, 16)
            if s.Admin { AccountLink("Server settings and readers", "/admin") }
            if s.Install { AccountLink("Install a theme", "/themes") }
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
        PrivacyPolicyLink()
        if !app.offline {
          Text("Read Along").font(.heading(22))
          if let pref = app.preferences {
            Text("When switching formats")
            Picker(
              "When switching formats",
              selection: Binding(
                get: { pref.Follow }, set: { app.changePreferences($0, pref.Highlight) })
            ) {
              Text("Ask me").tag("ask")
              Text("Together").tag("together")
              Text("Separate").tag("apart")
            }.pickerStyle(.segmented)
            Toggle(
              "Mark the narrated paragraph",
              isOn: Binding(
                get: { pref.Highlight }, set: { app.changePreferences(pref.Follow, $0) }))
          }
          Toggle(
            "Mark the ebook as read when I finish listening",
            isOn: Binding(
              get: { s.MarkRead },
              set: { app.manage("finishPreference", "", String($0), "", s.FinishRevision) }))
          if let libraries = s.Libraries, !libraries.isEmpty {
            DisclosureGroup("Libraries") {
              ForEach(libraries) { lib in
                Text(lib.Name).frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
              }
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
  let Expired: Bool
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
        if jobs?.isEmpty == true { Text("No jobs yet. Open a book to request analysis.") }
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
                  Text(j.Expired ? "Expired" : j.State.capitalized)
                  if ["running", "paused", "queued"].contains(j.State) {
                    ProgressView(value: Double(j.Progress), total: 100)
                  }
                }.frame(maxWidth: .infinity, alignment: .leading)
              }.contentShape(Rectangle())
            }.buttonStyle(.plain)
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
          try await Task.sleep(for: .seconds(12))
        } catch {
          if !Task.isCancelled { app.fail(c, error) }
          return
        }
      }
    }
  }
}
