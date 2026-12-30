import Mobile
import SwiftUI

struct ActivityJob: Decodable, Identifiable {
  let ID, Item, Ebook, Kind, State: String
  let Progress: Int
  let Cause: String?
  let Revision: Int64?
  let Expired: Bool
  let Refresh: Bool
  var id: String { self.ID }
}

// Grouping, order and wording come from the shared client (wavestatus.go).
struct ActivityView: Decodable {
  struct Summary: Decodable {
    let Ready, Detail: String
    let Meter: Double
  }
  struct Wave: Decodable {
    let Heading, Label, Text: String
    let Retry, First: Bool
  }
  struct Failures: Decodable {
    let Title, Text: String
    let Items: [String]
    let Retry: Bool
  }
  struct Entry: Decodable, Identifiable {
    let Key, Item: String
    let Jobs: [ActivityJob]
    let Wave: Wave?
    let Failures: Failures?
    var id: String { Key }
  }
  let Summary: Summary?
  let Entries: [Entry]
  let Empty: String
  let Every: Int
  var refresh: [String] {
    var ids: [String] = []
    for job in Entries.flatMap(\.Jobs) where job.Refresh && !ids.contains(job.Ebook) { ids.append(job.Ebook) }
    return Array(ids.prefix(4))
  }
}

struct WaveNoteText: Decodable, Equatable {
  let Ready: Bool
  let Text: String
  let Link, Poll: Bool
}

// A refresh loop runs only while its own screen is in front. A pushed
// screen, another app or a manual refresh starts a new one.
private struct Refresh: Hashable {
  let visible: Bool
  let count: Int
}

struct Activity: View {
  @Environment(\.palette) private var palette
  @Environment(\.openServerTools) private var openServerTools
  @EnvironmentObject var app: Library
  let s: Shelf
  let visit: UUID
  @State private var visible = false
  @State private var view: ActivityView?
  @State private var shown = ""
  @State private var counter = 0
  @State private var paths: Int64 = 0
  @State private var retrying = false

  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 20) {
        HStack {
          Text("Activity").font(.heading(28))
          Spacer()
          Button("Refresh") { counter += 1 }
        }
        if let view {
          if let summary = view.Summary { WaveSummary(row: summary) }
          if !view.Empty.isEmpty { Text(view.Empty) }
          ForEach(view.Entries) { entry in
            if let failures = entry.Failures {
              WaveFailures(s: s, row: failures, busy: retrying) { retry("") }
            } else if let b = s.book(entry.Item) {
              work(entry, b)
            }
          }
        } else {
          ProgressView()
        }
      }.padding(20).frame(maxWidth: 960)
    }
    .background(palette.paper)
    .onAppear { visible = true }.onDisappear { visible = false }
    // A waveform that arrives by a catalog check is worth one more look
    // even when nothing is polled.
    .onReceive(app.waveChecks) {
      if visible, let c = app.client, c.wavePaths() != paths { counter += 1 }
    }
    .task(id: Refresh(visible: visible && app.inFront, count: counter)) { await load() }
  }

  private func load() async {
    guard visible, app.inFront, let c = app.client else { return }
    while !Task.isCancelled {
      let reading = app.readingItem, playing = app.audio.current
      do {
        let text = try await Task.detached {
          var e: NSError?
          let value = c.activity(reading, playing: playing, error: &e)
          if let e { throw e }
          return value
        }.value
        guard app.client === c, !Task.isCancelled, !app.recheckAccess(c) else { return }
        // An unchanged answer must not redraw or be read out again.
        if text != shown {
          view = try JSONDecoder().decode(ActivityView.self, from: Data(text.utf8))
          shown = text
        }
        paths = c.wavePaths()
        view?.refresh.forEach { app.poll($0) }
        guard let every = view?.Every, every > 0 else { return }
        try await Task.sleep(for: .seconds(every))
      } catch {
        if !Task.isCancelled { app.fail(c, error) }
        return
      }
    }
  }

  private func retry(_ item: String) {
    guard let c = app.client, !retrying else { return }
    retrying = true
    Task {
      do { try await Task.detached { try c.retryWaveforms(item) }.value } catch { app.fail(c, error) }
      retrying = false
      counter += 1
    }
  }

  private func open(_ b: Book) { app.path.append(.detail((s.ebook(b) ?? b).ID)) }

  private func work(_ entry: ActivityView.Entry, _ b: Book) -> some View {
    HStack(alignment: .top, spacing: 16) {
      // The title is the spoken link.
      Button { open(b) } label: { Cover(b: s.ebook(b) ?? b).frame(width: 80) }
        .buttonStyle(.plain).accessibilityHidden(true)
      VStack(alignment: .leading, spacing: 12) {
        Button { open(b) } label: {
          Text(b.Title).font(.heading(23)).multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
        }.buttonStyle(.plain)
        if let wave = entry.Wave, wave.First { WaveTask(row: wave, busy: retrying) { retry(b.ID) } }
        ForEach(entry.Jobs) { job($0, b) }
        if let wave = entry.Wave, !wave.First { WaveTask(row: wave, busy: retrying) { retry(b.ID) } }
      }
    }
  }

  @ViewBuilder private func job(_ j: ActivityJob, _ b: Book) -> some View {
    VStack(alignment: .leading, spacing: 4) {
      Button {
        let cover = s.ebook(b) ?? b
        if j.Kind == "align" {
          app.poll(cover.ID) {
            if visible && app.path.last == .activity(visit) { app.path.append(.detail(cover.ID)) }
          }
        } else if !s.NativeManage {
          app.path.append(.detail(cover.ID))
        } else {
          openServerTools("/activity?job=" + j.ID)
        }
      } label: {
        VStack(alignment: .leading, spacing: 4) {
          Text(j.Kind == "align" ? "Read Along analysis" : "Convert to " + j.Kind.uppercased())
            .foregroundStyle(.secondary)
          Text(j.Expired ? "Expired" : j.Kind == "align"
               ? analysisStatus(j.State, cause: j.Cause) : j.State.capitalized)
          if ["running", "paused", "queued"].contains(j.State) {
            ProgressView(value: Double(j.Progress), total: 100)
          }
        }.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
      }.buttonStyle(.plain)
      if j.Kind == "align", !j.Expired, let e = s.ebook(b), let a = s.audio(b),
         a.ID == j.Item, e.ID == j.Ebook, e.Pair == a.ID, a.Pair == e.ID,
         let revision = j.Revision, let current = e.Analysis, !j.ID.isEmpty,
         current.ID == j.ID, current.Revision == revision, current.State == j.State {
        AnalysisCommands(s: s, e: e, a: a, compact: true)
      }
    }
  }
}

private struct WaveSummary: View {
  let row: ActivityView.Summary
  var body: some View {
    VStack(alignment: .leading, spacing: 8) {
      ViewThatFits(in: .horizontal) {
        HStack(alignment: .firstTextBaseline) {
          title
          Spacer(minLength: 16)
          count
        }
        VStack(alignment: .leading, spacing: 4) {
          title
          count
        }
      }
      if row.Meter >= 0 { WaveMeter(progress: row.Meter).frame(height: 32) }
      if !row.Detail.isEmpty { Text(row.Detail).font(.subheadline).foregroundStyle(.secondary) }
      Divider().padding(.top, 8)
    }.accessibilityElement(children: .combine)
  }
  private var title: some View { Text("Audiobook waveforms").font(.headline) }
  private var count: some View { Text(row.Ready).font(.subheadline).foregroundStyle(.secondary) }
}

private struct WaveFailures: View {
  @EnvironmentObject private var app: Library
  let s: Shelf
  let row: ActivityView.Failures
  let busy: Bool
  let retry: () -> Void
  @State private var open = false
  var body: some View {
    let books = row.Items.compactMap(s.book)
    VStack(alignment: .leading, spacing: 8) {
      Text(row.Title).font(.heading(23)).accessibilityAddTraits(.isHeader)
      Text(row.Text)
      if row.Retry { Button("Try all again", icon: "retry", action: retry).frame(minHeight: 44).disabled(busy) }
      if !books.isEmpty {
        Button(open ? "Hide books" : "Show books") { open.toggle() }.frame(minHeight: 44)
        if open {
          ForEach(books) { b in
            Button { app.path.append(.detail((s.ebook(b) ?? b).ID)) } label: {
              Text(b.Title).multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading).contentShape(Rectangle())
            }.buttonStyle(.plain)
          }
        }
      }
    }
  }
}

private struct WaveTask: View {
  let row: ActivityView.Wave
  let busy: Bool
  let retry: () -> Void
  var body: some View {
    if row.Heading.isEmpty {
      Text(row.Label).font(.subheadline).foregroundStyle(.secondary)
    } else {
      VStack(alignment: .leading, spacing: 4) {
        VStack(alignment: .leading, spacing: 4) {
          Text(row.Heading).foregroundStyle(.secondary)
          Text(row.Label)
          if !row.Text.isEmpty { Text(row.Text).font(.subheadline).foregroundStyle(.secondary) }
        }.accessibilityElement(children: .combine)
        if row.Retry { Button("Try again", icon: "retry", action: retry).frame(minHeight: 44).disabled(busy) }
      }
    }
  }
}

/// Says why the player has an even line. Show it only while it does.
struct WaveNote: View {
  @EnvironmentObject private var app: Library
  let book: Book
  @State private var visible = false
  @State private var note: WaveNoteText?
  @State private var counter = 0
  @State private var paths: Int64 = 0

  var body: some View {
    VStack(spacing: 0) {
      if let note, !note.Text.isEmpty {
        Text(note.Text).font(.subheadline).foregroundStyle(.secondary).multilineTextAlignment(.center)
        if note.Link {
          Button("See progress") { app.path.append(.activity(UUID())) }.frame(minHeight: 44)
        }
      }
    }
    .frame(maxWidth: .infinity)
    .onAppear { visible = true }.onDisappear { visible = false }
    .onReceive(app.waveChecks) {
      if visible, let c = app.client, c.wavePaths() != paths { counter += 1 }
    }
    .task(id: Refresh(visible: visible && app.inFront, count: counter)) { await load() }
  }

  private func load() async {
    guard visible, app.inFront, let c = app.client else { return }
    while !Task.isCancelled {
      var poll = true
      let reading = app.readingItem, playing = app.audio.current
      let text = try? await Task.detached {
        var e: NSError?
        let value = c.waveformNote(book.ID, generation: book.Generation, reading: reading, playing: playing, error: &e)
        if let e { throw e }
        return value
      }.value
      guard app.client === c, !Task.isCancelled else { return }
      if c.closed() {
        app.logout("Your session ended. Sign in again.")
        return
      }
      if app.recheckAccess(c) { return }
      paths = c.wavePaths()
      if let text, let next = try? JSONDecoder().decode(WaveNoteText.self, from: Data(text.utf8)) {
        if next.Ready {
          note = nil
          app.waveChecks.send()
          return
        }
        if next != note {
          if !next.Text.isEmpty && next.Text != note?.Text {
            UIAccessibility.post(notification: .announcement, argument: NSAttributedString(
              string: next.Text, attributes: [.accessibilitySpeechQueueAnnouncement: true]))
          }
          note = next
        }
        poll = next.Poll
      }
      guard poll, (try? await Task.sleep(for: .seconds(10))) != nil else { return }
    }
  }
}
