import Mobile
import SwiftUI

/// A recording's measured loudness. The player adds chapter marks in their
/// own strip above the bars, and a line at the exact position.
struct Wave: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject private var app: Library
  let book: Book
  let progress: Double
  var player = false
  /// Learns whether there was anything to draw.
  var plain: (Bool) -> Void = { _ in }
  @State private var loaded: (key: Key, heights: [Double])?
  @State private var attempt = 0

  private struct Key: Hashable {
    let client: ObjectIdentifier?
    let book, generation: String
  }
  private struct Request: Hashable {
    let key: Key
    let attempt: Int
  }

  var body: some View {
    let key = Key(client: app.client.map(ObjectIdentifier.init), book: book.ID, generation: book.Generation)
    let heights = loaded?.key == key ? loaded?.heights ?? [] : []
    Canvas { context, size in
      let top = player ? 8.0 : 0
      let area = size.height - top
      context.bars(heights, progress: progress, size: size, top: top, palette: palette)
      guard player else { return }
      let starts = (book.Chapters ?? []).map(\.Start)
      for x in WaveShape.marks(starts, duration: book.duration, width: size.width) {
        context.fill(
          Path(ellipseIn: CGRect(x: x - 1.5, y: 1, width: 3, height: 3)),
          with: .color(palette.ink.opacity(0.55)))
      }
      let x = min(size.width - 1, max(1, size.width * progress))
      context.fill(
        Path(roundedRect: CGRect(x: x - 1, y: top, width: 2, height: area), cornerRadius: 1),
        with: .color(palette.spruce))
    }
    .accessibilityHidden(true)
    .task(id: Request(key: key, attempt: attempt)) {
      guard heights.isEmpty, let client = app.client else { return }
      let text = await Task.detached { client.waveform(book.ID, generation: book.Generation) }.value
      guard !Task.isCancelled, app.client === client else { return }
      if client.closed() {
        app.logout("Your session ended. Sign in again.")
      } else {
        let heights = WaveShape.parse(text)
        if !heights.isEmpty { loaded = (key, heights) }
        plain(heights.isEmpty)
      }
    }
    // The server can finish measuring while this is on screen. Ask again
    // after each catalog check, but only until there is something to draw.
    .onReceive(app.waveChecks) { if heights.isEmpty { attempt += 1 } }
  }
}

private extension GraphicsContext {
  func bars(_ heights: [Double], progress: Double, size: CGSize, top: Double = 0, palette: Paint) {
    for i in 0..<WaveShape.count {
      let bar = WaveShape.bar(i, value: heights.isEmpty ? 0 : heights[i], width: size.width, area: size.height - top)
        .offsetBy(dx: 0, dy: top)
      fill(
        Path(roundedRect: bar, cornerRadius: bar.width / 2),
        with: .color(WaveShape.played(i, progress: progress) ? palette.spruce : palette.ink.opacity(WaveShape.muted)))
    }
  }
}

/// Library progress. The counts beside it are what a screen reader needs.
struct WaveMeter: View {
  @Environment(\.palette) private var palette
  let progress: Double
  var body: some View {
    Canvas { context, size in
      context.bars(WaveShape.decoration, progress: progress, size: size, palette: palette)
    }.accessibilityHidden(true)
  }
}

private struct TransportButtons: View {
  @Environment(\.palette) private var palette
  @ObservedObject var audio: Audio
  var expanded = false
  var touched: () -> Void = {}
  var body: some View {
    Button {
      touched()
      audio.skip(-15)
    } label: {
      Image(systemName: "gobackward.15").frame(width: 44, height: 44)
    }.accessibilityLabel("Back 15 seconds")
    Button {
      touched()
      audio.toggle()
    } label: {
      Image(systemName: audio.wantsPlay ? "pause.fill" : "play.fill")
        .font(expanded ? .title2 : .body).frame(
          width: expanded ? 56 : 48, height: expanded ? 56 : 48
        )
        .foregroundStyle(palette.paper).background(palette.spruce, in: Circle())
    }.accessibilityLabel(audio.wantsPlay ? "Pause" : "Play")
    Button {
      touched()
      audio.skip(15)
    } label: {
      Image(systemName: "goforward.15").frame(width: 44, height: 44)
    }.accessibilityLabel("Forward 15 seconds")
  }
}

struct MiniPlayer: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  @ObservedObject var audio: Audio
  var bookAudio: String?
  var silent = false
  var touched: () -> Void = {}
  var body: some View {
    let unrelated = bookAudio != nil && audio.current != bookAudio
    if let b = s.book(audio.current), audio.wantsPlay || (!unrelated && !silent) {
      HStack(spacing: 8) {
        Button {
          touched()
          if case .reader = app.path.last {
            app.path[app.path.count - 1] = .player
          } else if app.path.dropLast().last == .player {
            app.path.removeLast()
          } else { app.path.append(.player) }
        } label: {
          VStack(alignment: .leading, spacing: 4) {
            Text(b.Title).font(.heading(17)).lineLimit(1)
            if audio.at > 0 {
              Text(clock(audio.at) + " of " + clock(b.duration)).font(.footnote).monospacedDigit()
                .foregroundStyle(.secondary)
            }
          }.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
        }.buttonStyle(.plain)
        if unrelated {
          Button {
            touched()
            audio.pause()
          } label: {
            Image(systemName: "pause.fill").frame(width: 44, height: 44)
          }.accessibilityLabel("Pause").accessibilityHint(b.Title)
        } else {
          TransportButtons(audio: audio, touched: touched)
        }
      }.padding(.horizontal, 20).padding(.vertical, 8).background(palette.wash)
    }
  }
}

private struct LibraryShortcut: View {
  @Environment(\.openLibrary) private var openLibrary
  @EnvironmentObject private var app: Library
  var body: some View {
    Button(action: openLibrary) {
      Image("books").frame(width: 44, height: 44).contentShape(Rectangle())
    }.accessibilityLabel("Library").disabled(app.busy)
  }
}

struct PlayerScreen: View {
  @Environment(\.dynamicTypeSize) private var typeSize
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  @ObservedObject var audio: Audio
  @State private var drag: Double?
  @State private var bookmarks: Book?
  @State private var plain: String?
  var body: some View {
    GeometryReader { geo in
      if let b = s.book(audio.current) {
        ScrollView {
          let wide = geo.size.width >= 740
          let current = b.chapterAt((drag.map { $0 * b.duration }) ?? audio.at)?.Start
          let layout =
            wide
            ? AnyLayout(HStackLayout(alignment: .top, spacing: 40))
            : AnyLayout(VStackLayout(spacing: 24))
          layout {
            deck(b, height: geo.size.height)
            LazyVStack(alignment: .leading, spacing: 8) {
              if !(b.Chapters ?? []).isEmpty { Text("Chapters").font(.heading(26)) }
              ForEach(b.Chapters ?? [], id: \.Start) { chapter in
                Button {
                  audio.seek(chapter.Start)
                } label: {
                  HStack {
                    if current == chapter.Start {
                      Image(systemName: "waveform").foregroundStyle(palette.spruce)
                        .accessibilityHidden(true)
                    }
                    Text(chapter.Title).multilineTextAlignment(.leading)
                    Spacer()
                    Text(clock(chapter.Start)).font(.footnote).monospacedDigit()
                  }.padding(12).contentShape(Rectangle())
                }.buttonStyle(.plain).background(
                  current == chapter.Start ? palette.wash : Color.clear,
                  in: .rect(cornerRadius: 8)
                )
                .accessibilityAddTraits(current == chapter.Start ? .isSelected : [])
              }
            }.frame(maxWidth: .infinity)
          }.frame(maxWidth: 1080).padding(20)
        }.frame(maxWidth: .infinity)
          .toolbar {
            ToolbarItem(placement: .topBarLeading) { LibraryShortcut() }
            ToolbarItem(placement: .topBarTrailing) {
              if geo.size.width <= 375 || typeSize > .xLarge {
                Menu {
                  Button("Stop listening", icon: "stop_analysis", action: stop)
                } label: {
                  Image(systemName: "ellipsis").frame(width: 44, height: 44)
                }.accessibilityLabel("Player options")
              } else {
                Button("Stop listening", action: stop)
              }
            }
          }
      }
    }.background(palette.paper)
    .sheet(item: $bookmarks) { book in
      NavigationStack {
        List {
          BookmarkRows(book: book) {
            if audio.current == book.ID { app.edit(book, "bookmark", time: audio.at) }
          } select: { mark in
            if audio.current == book.ID && app.samePair(book) { audio.seek(mark.Seconds) }
          }
        }.navigationTitle("Bookmarks").navigationBarTitleDisplayMode(.inline)
          .toolbar { Button("Done") { bookmarks = nil } }
      }.presentationDetents([.medium, .large])
    }
  }
  private func stop() {
    audio.pause()
    audio.clear()
    app.path.removeAll { $0 == .player }
  }
  func deck(_ b: Book, height: CGFloat) -> some View {
    let at = drag.map { $0 * b.duration } ?? audio.at
    // Two libraries can hold copies of one recording.
    let recording = b.ID + "\n" + b.Generation
    return VStack(spacing: 16) {
      Cover(b: b).frame(maxWidth: min(288, max(144, height * 0.35))).padding(.horizontal, 24)
      VStack(spacing: 4) {
        Text(b.Title).font(.heading(28))
        Text(b.Author).foregroundStyle(.secondary)
        if let ch = b.chapter(at), !ch.isEmpty, ch != b.Title {
          Text(ch).font(.subheadline).foregroundStyle(palette.spruce)
        }
      }.multilineTextAlignment(.center)
      VStack(spacing: 4) {
        GeometryReader { box in
          Wave(book: b, progress: b.duration > 0 ? min(1, max(0, at / b.duration)) : 0, player: true) {
            plain = $0 ? recording : nil
          }
            .contentShape(Rectangle())
            .gesture(
              DragGesture(minimumDistance: 0).onChanged {
                drag = min(1, max(0, $0.location.x / box.size.width))
              }
              .onEnded { _ in
                if let drag { audio.seek(drag * b.duration) }
                drag = nil
              })
        }.frame(height: 64)
          .accessibilityElement().accessibilityLabel("Playback position").accessibilityValue(
            clock(at)
          )
          .accessibilityAdjustableAction { audio.skip($0 == .increment ? 15 : -15) }
        HStack {
          Text(clock(at))
          Spacer()
          Text("−" + clock(b.duration - at))
        }.font(.footnote).monospacedDigit()
        if plain == recording, !app.offline { WaveNote(book: b).id(recording) }
      }
      HStack(spacing: 4) {
        Menu {
          ForEach([0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3], id: \.self) { rate in
            let selected = Float(rate) == audio.speed
            Button { audio.rate(Float(rate)) } label: {
              if selected { Label("\(rate.formatted())×", systemImage: "checkmark") }
              else { Text("\(rate.formatted())×") }
            }.accessibilityAddTraits(selected ? .isSelected : [])
          }
        } label: {
          Text("\(audio.speed.formatted())×").frame(minWidth: 44, minHeight: 44)
        }.accessibilityLabel("Playback speed")
        Spacer()
        TransportButtons(audio: audio, expanded: true)
        Spacer()
        if !app.offline {
          Button {
            bookmarks = b
          } label: {
            Image("bookmark").frame(width: 44, height: 44)
          }.accessibilityLabel("Bookmarks")
        }
      }.font(.title3)
      BookButtons(s: s, b: b, active: .listen)
    }.frame(maxWidth: .infinity)
  }
}

private struct BookmarkRows: View {
  @Environment(\.dismiss) private var dismiss
  let book: Book
  let add: () -> Void
  let select: (Mark) -> Void
  var body: some View {
    Button("Add bookmark here", icon: "add") {
      add()
      dismiss()
    }.frame(minHeight: 44)
    ForEach(book.Bookmarks ?? [], id: \.ID) { mark in
      if book.audio || mark.Spine != nil {
        Button {
          select(mark)
          dismiss()
        } label: {
          VStack(alignment: .leading, spacing: 4) {
            if book.audio {
              if !mark.Label.isEmpty { Text(mark.Label) }
              Text(clock(mark.Seconds)).monospacedDigit()
            } else { Text(mark.label) }
          }.frame(maxWidth: .infinity, minHeight: 44, alignment: .leading).contentShape(Rectangle())
        }
      }
    }
  }
}

private enum ReadingPanel: String, Identifiable {
  case text, contents, find, bookmarks
  var id: String { rawValue }
}

struct Reader: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
  @Environment(\.accessibilitySwitchControlEnabled) private var switchControl
  @Environment(\.dismiss) private var dismiss
  @Environment(\.layoutDirection) private var direction
  @State private var waiting = false
  @State private var comfortable: Set<Int> = []
  @State private var keyboard = false
  @State private var showing = false
  @State private var interaction = 0
  let s: Shelf
  let b: Book
  @ObservedObject var audio: Audio
  let c: MobileClient
  let along: Bool
  @State var index: Int
  @State var paragraph: Int
  @State var saveJump: Bool
  @State private var page: Page?
  @State private var visible: Int?
  @State private var manual = false
  @State private var loadError: String?
  @State private var retry = 0
  @State private var options: ReadingPanel?
  @State private var pending: Task<Void, Never>?
  @State private var pendingPlace: (book: Book, section: Int, row: Int)?
  private var cue: Int {
    guard along, audio.playing, c.canFollow(b.id), audio.current == b.Pair else { return -1 }
    return Int(c.cue(b.Pair, seconds: audio.at))
  }
  private var pinned: Bool { voiceOver || switchControl || keyboard }
  private var controls: Bool { showing || pinned || loadError != nil || (page == nil && waiting) }
  private var hideAfter: Int? {
    showing && !pinned && options == nil && along && audio.current == b.Pair &&
      audio.playing && loadError == nil ? interaction : nil
  }
  private func touch() { interaction += 1 }
  private func toggleControls() {
    app.noteUse()
    if voiceOver || switchControl { return }
    if keyboard {
      keyboard = false
      showing = false
      return
    }
    showing.toggle()
    touch()
  }
  private var requestID: String { "\(b.MapID)-\(index)-\(retry)" }
  var body: some View {
    GeometryReader { size in
      ZStack {
        palette.paper.ignoresSafeArea()
        if let page {
          text(page, size: size.size)
        } else if let loadError {
          ScrollView {
            VStack(spacing: 12) {
              Text(loadError).multilineTextAlignment(.center)
              Button("Retry") { retry += 1 }.frame(minHeight: 44)
            }.frame(maxWidth: .infinity).padding(.horizontal, 24)
          }.defaultScrollAnchor(.center, for: .alignment).padding(.top, 56).padding(.bottom, 80)
        } else {
          ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            .contentShape(Rectangle()).onTapGesture { toggleControls() }
        }
      }
      .overlay(alignment: .top) {
        if controls {
          tools(width: size.size.width).accessibilityElement(children: .contain)
            .accessibilitySortPriority(2)
        }
      }
      .overlay(alignment: .bottom) {
        if controls {
          VStack(spacing: 0) {
            BookButtons(s: s, b: b, active: along && audio.current == b.Pair ? .along : .read,
                        prepare: flushSave)
              .padding(.horizontal, 16).padding(.vertical, 8)
            MiniPlayer(s: s, audio: audio, bookAudio: b.Pair, silent: !along, touched: touch)
          }.frame(maxWidth: .infinity).background(palette.paper)
            .accessibilityElement(children: .contain).accessibilitySortPriority(1)
        }
      }
      // A hidden navigation bar disables the standard leading-edge swipe.
      .simultaneousGesture(
        DragGesture(minimumDistance: 24).onEnded { drag in
          let rtl = direction == .rightToLeft
          let start = rtl ? size.size.width - drag.startLocation.x : drag.startLocation.x
          let travel = drag.translation.width * (rtl ? -1 : 1)
          guard start <= 24, travel > max(64, size.size.width * 0.18),
            abs(drag.translation.height) < travel * 0.55, case .reader = app.path.last
          else { return }
          dismiss()
        })
    }
    .task(id: page == nil) {
      waiting = false
      guard page == nil else { return }
      do { try await Task.sleep(for: .milliseconds(400)) } catch { return }
      if !Task.isCancelled { waiting = true }
    }
    .toolbar(.hidden, for: .navigationBar)
    .onKeyPress { key in
      if key.key == .escape {
        dismiss()
        return .handled
      }
      keyboard = true
      return .ignored
    }
    .task(id: hideAfter) {
      guard hideAfter != nil else { return }
      do { try await Task.sleep(for: .seconds(5)) } catch { return }
      if !Task.isCancelled && hideAfter != nil { showing = false }
    }
    .onDisappear { flushSave() }
    .sheet(item: $options) { selection in
      if let page {
        ReaderOptions(page: page, b: b, index: index, paragraph: paragraph, tab: selection) {
          cancelSave()
          if audio.current == b.Pair { audio.pause() }
          app.edit(b, "place", "consent", spine: index, paragraph: paragraph)
        } select: { part, row in
          cancelSave()
          if audio.current == b.Pair { audio.pause() }
          manual = false
          paragraph = row
          if part == index {
            visible = row
            app.edit(b, "place", spine: part, paragraph: row)
          } else {
            self.page = nil
            index = part
            saveJump = true
          }
        }
      }
    }
    .task(id: requestID) {
      loadError = nil
      manual = false
      let target = index
      let id = b.id
      let client = c
      do {
        let data = try await Task.detached {
          var issue: NSError?
          let json = client.section(id, index: target, error: &issue)
          if let issue { throw issue }
          return try JSONDecoder().decode(Page.self, from: Data(json.utf8))
        }.value
        guard !Task.isCancelled, app.client === c else { return }
        paragraph = min(max(0, paragraph), max(0, data.Rows.count - 1))
        visible = paragraph
        page = data
        // Wait for the destination fingerprint and exact server word cue.
        // Narration and passive opens never own this flag.
        if saveJump {
          saveJump = false
          app.edit(b, "place", spine: target, paragraph: paragraph)
        }
      } catch {
        guard !Task.isCancelled, app.client === c else { return }
        if c.closed() {
          app.fail(c, error)
          return
        }
        // A timing refresh can fail while the previous page is still visible.
        options = nil
        page = nil
        loadError = error.localizedDescription
      }
    }
  }
  private func tools(width: CGFloat) -> some View {
    HStack(spacing: width >= 312 ? 4 : 0) {
      Button {
        dismiss()
      } label: {
        Image(systemName: "chevron.backward").frame(width: 44, height: 44)
      }.accessibilityLabel("Back")
      LibraryShortcut()
      Spacer(minLength: 0)
      Button {
        touch()
        options = .contents
      } label: {
        Image("contents").frame(width: 44, height: 44)
      }.accessibilityLabel("Contents").disabled(page == nil)
      Button {
        touch()
        options = .text
      } label: {
        Image(systemName: "textformat.size").frame(width: 44, height: 44)
      }.accessibilityLabel("Reading options").disabled(page == nil)
      if along && c.canFollow(b.id) {
        Button {
          touch()
          app.marker.toggle()
        } label: {
          HStack(spacing: 3) {
            Rectangle().frame(width: 2, height: 18).opacity(app.marker ? 1 : 0)
            Image(systemName: "text.alignleft").font(.system(size: 16))
          }.frame(width: 44, height: 44)
        }.accessibilityLabel(app.marker ? "Hide marker" : "Show marker")
      }
      if !app.offline {
        Button {
          touch()
          options = .bookmarks
        } label: {
          Image("bookmark").frame(width: 44, height: 44)
        }.accessibilityLabel("Bookmarks").disabled(page == nil)
      }
    }.font(.system(size: 20)).padding(.horizontal, min(12, max(0, (width - 264) / 2))).frame(height: 56)
      .background(palette.paper)
  }

  // Both scroll restoration and the first visible row use the same inset.
  // The toolbar and transport overlay this viewport and never resize it.
  private func text(_ page: Page, size: CGSize) -> some View {
    let clearance = 56 + CGFloat(app.type.size) * (app.type.wide ? 1.95 : 1.6)
    let narrated = along && audio.current == b.Pair && c.canFollow(b.id)
    let bottom: CGFloat = narrated ? 152 : 88
    let preferred = narrated ? max(clearance, min(180, size.height * 0.18)) : clearance
    let line = min(preferred, max(56, size.height * 0.35))
    let section = index
    let active = page.Ready ? cue : -1
    return ScrollView {
      VStack(spacing: 0) {
        LazyVStack(alignment: .leading, spacing: 16) {
          ForEach(page.Rows.indices, id: \.self) { i in
            Text(page.Rows[i]).font(app.type.font(page.Publisher)).lineSpacing(
              app.type.wide ? 14 : 8
            )
            .frame(maxWidth: .infinity, alignment: .leading).padding(.leading, 12)
            .overlay(alignment: .leading) {
              if app.marker && active == index * 100001 + i {
                Rectangle().fill(palette.spruce).frame(width: 3).accessibilityIdentifier(
                  "Current paragraph")
              }
            }
            // Leave nearby dialogue in place until the next cue needs more room.
            .onGeometryChange(for: Bool.self) { proxy in
              let rect = proxy.frame(in: .scrollView)
              return rect.minY >= line - 1 && rect.minY <= line + (size.height - line) / 5
                && rect.maxY <= size.height - bottom
            } action: { fits in
              let id = section * 100001 + i
              if fits { comfortable.insert(id) } else { comfortable.remove(id) }
            }
            .onDisappear { comfortable.remove(section * 100001 + i) }
            .id(i)
          }
        }.scrollTargetLayout()
          .contentShape(Rectangle()).onTapGesture { toggleControls() }
          .accessibilityActions {
            if !voiceOver && !switchControl {
              Button(controls ? "Hide controls" : "Show controls") { toggleControls() }
            }
          }
        footer(page)
      }
      .frame(maxWidth: CGFloat(app.type.width)).padding(.horizontal, 20)
      .frame(maxWidth: .infinity, minHeight: max(0, size.height - line - bottom), alignment: .top)
      .background { Color.clear.contentShape(Rectangle()).onTapGesture { toggleControls() } }
    }
    .focusable()
    .contentMargins(.top, line, for: .scrollContent)
    .contentMargins(.bottom, bottom, for: .scrollContent)
    .scrollPosition(id: $visible, anchor: .top)
    .onScrollPhaseChange { _, phase in
      if phase == .interacting {
        manual = true
        showing = false
      } else if phase == .idle && manual && section == index {
        app.noteUse()
        finishDrag()
      }
    }
    .onChange(of: options != nil ? -1 : active, initial: true) { _, value in
      guard value >= 0, !manual else { return }
      let spine = value / 100001
      let row = value % 100001
      paragraph = row
      if spine != index {
        savePending()
        self.page = nil
        index = spine
      } else if page.Rows.indices.contains(row), visible != row, !comfortable.contains(value) {
        visible = row
      }
    }
  }

  private func cancelSave() {
    pending?.cancel()
    pending = nil
    pendingPlace = nil
  }
  // A narration cue can change paragraph during the debounce. Only the
  // observed row from the drag belongs to a manual reading receipt.
  private func finishDrag() {
    guard manual else { return }
    manual = false
    guard let page, let visible, page.Rows.indices.contains(visible), visible != paragraph else { return }
    cancelSave()
    paragraph = visible
    pendingPlace = (b, index, visible)
    pending = Task {
      do { try await Task.sleep(for: .milliseconds(450)) } catch { return }
      savePending()
    }
  }
  private func savePending() {
    guard let place = pendingPlace else { return }
    cancelSave()
    guard app.client === c, place.section == index,
      let current = app.shelf?.book(place.book.id),
      current.MapID == place.book.MapID, current.binding == place.book.binding else { return }
    app.edit(place.book, "place", spine: place.section, paragraph: place.row)
  }
  private func flushSave() {
    touch()
    finishDrag()
    savePending()
  }
  func footer(_ page: Page) -> some View {
    VStack(spacing: 16) {
      Text("Section \(index+1) of \(page.Count)").font(.footnote)
      HStack {
        if index > 0 { Button("Previous section") { move(index - 1) } }
        Spacer()
        if index + 1 < page.Count {
          Button("Next section") { move(index + 1) }
        } else if index == page.Count - 1 && !page.Rows.isEmpty {
          Button("Finish book") {
            guard !app.busy, !app.blocked, app.samePair(b), case .reader = app.path.last else { return }
            manual = false
            cancelSave()
            if audio.current == b.Pair { audio.pause() }
            // Reading the last paragraph is a natural completion, distinct
            // from changing the completion flag under Manage editions.
            app.edit(b, "place", "finished", spine: index, paragraph: page.Rows.count - 1)
            app.path.removeLast()
          }
        }
      }
    }.padding(.vertical, 24)
  }
  func move(_ next: Int) {
    app.noteUse()
    cancelSave()
    if audio.current == b.Pair { audio.pause() }
    manual = false
    page = nil
    index = next
    paragraph = 0
    saveJump = true
  }
}

struct TextOptions {
  var face = "Literata", size = 21, wide = false, width = 720
  func font(_ family: String) -> Font {
    let points = CGFloat(size)
    switch face {
    case "Source Serif": return .custom("SourceSerif4Roman-Regular", size: points)
    case "Atkinson": return .custom("AtkinsonHyperlegibleNext-Regular", size: points)
    case "System sans": return .system(size: points)
    case "Book’s own":
      if let native = UIFont(name: family, size: points) { return Font(native) }
      return .system(size: points, design: .serif)
    default: return .custom("Literata-Regular", size: points)
    }
  }
}
private struct ReaderOptions: View {
  @EnvironmentObject var app: Library
  @Environment(\.dismiss) var dismiss
  let page: Page, b: Book, index: Int, paragraph: Int
  @State var tab: ReadingPanel
  let moveAudio: () -> Void
  let select: (Int, Int) -> Void
  @State private var query = ""
  var results: [Int] {
    Array(
      page.Rows.indices.filter { page.Rows[$0].localizedCaseInsensitiveContains(query) }.prefix(40))
  }
  var body: some View {
    NavigationStack {
      if tab == .text {
        Form {
          Picker("Typeface", selection: $app.type.face) {
            ForEach(
              ["Literata", "Source Serif", "Atkinson", "System sans", "Book’s own"], id: \.self
            ) { Text($0).tag($0) }
          }
          Stepper("Text size \(app.type.size)", value: $app.type.size, in: 10...32)
          Toggle("Wide line spacing", isOn: $app.type.wide)
          Picker("Page width", selection: $app.type.width) {
            Text("Narrow").tag(510)
            Text("Standard").tag(720)
            Text("Wide").tag(920)
          }
          Text(String((page.Rows.first ?? b.Title).prefix(160))).font(
            app.type.font(page.Publisher)
          ).lineSpacing(app.type.wide ? 14 : 8)
        }.navigationTitle("Reading options").navigationBarTitleDisplayMode(.inline)
          .toolbar { Button("Done") { dismiss() } }
      } else {
        VStack(spacing: 0) {
          Picker("Navigate", selection: $tab) {
            Text("Contents").tag(ReadingPanel.contents)
            Text("Find").tag(ReadingPanel.find)
            if !app.offline { Text("Bookmarks").tag(ReadingPanel.bookmarks) }
          }.pickerStyle(.segmented).padding(.horizontal, 16).padding(.bottom, 8)
          List {
            switch tab {
            case .contents:
              if !app.offline && page.Ready && app.client?.canFollow(b.id) == true {
                Button("Move audio to this passage", icon: "narration_menu") {
                  moveAudio()
                  dismiss()
                }.frame(minHeight: 44).disabled(app.busy || app.blocked)
              }
              ForEach(page.Titles.indices, id: \.self) { i in
                Button {
                  dismiss()
                  select(i, 0)
                } label: {
                  HStack {
                    Text(page.Titles[i].isEmpty ? "Section \(i+1)" : page.Titles[i])
                    Spacer()
                    if i == index { Image(systemName: "checkmark") }
                  }.frame(minHeight: 44).contentShape(Rectangle())
                }.accessibilityAddTraits(i == index ? .isSelected : [])
              }
            case .find:
              TextField("Find in section", text: $query).autocorrectionDisabled()
              if !query.isEmpty {
                if results.isEmpty { Text("No matches in this section.") }
                ForEach(results, id: \.self) { i in
                  Button(String(page.Rows[i].prefix(140))) {
                    dismiss()
                    select(index, i)
                  }
                }
              }
            case .bookmarks:
              BookmarkRows(book: b) {
                app.edit(b, "bookmark", spine: index, paragraph: paragraph)
              } select: { mark in
                if let part = mark.Spine { select(part, mark.Paragraph) }
              }
            case .text: EmptyView()
            }
          }
        }.navigationBarTitleDisplayMode(.inline).toolbar { Button("Done") { dismiss() } }
      }
    }
  }
}
