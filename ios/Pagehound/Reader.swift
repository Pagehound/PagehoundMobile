import Mobile
import SwiftUI

struct Wave: View {
  @Environment(\.palette) private var palette
  let progress: Double
  var body: some View {
    Canvas { context, size in
      let count = max(1, Int(size.width / 4))
      for i in 0..<count {
        let x = (Double(i) + 0.5) * size.width / Double(count)
        let sample = abs(sin(Double(i) * 0.18) + 0.37 * cos(Double(i) * 0.41))
        let height =
          (0.11 + 0.54 * sample * (0.6 + 0.4 * abs(sin(Double(i) * 0.76)))) * size.height / 2
        var path = Path()
        path.move(to: CGPoint(x: x, y: size.height / 2 - height))
        path.addLine(to: CGPoint(x: x, y: size.height / 2 + height))
        let amount = Double(i) < progress * Double(count) ? 1.0 : 0.25
        context.stroke(
          path, with: .color(palette.spruce.opacity(amount)),
          style: StrokeStyle(lineWidth: 2, lineCap: .round))
      }
    }.accessibilityHidden(true)
  }
}

private struct TransportButtons: View {
  @Environment(\.palette) private var palette
  @ObservedObject var audio: Audio
  var body: some View {
    Button {
      audio.skip(-15)
    } label: {
      Image(systemName: "gobackward.15").frame(width: 44, height: 44)
    }.accessibilityLabel("Back 15 seconds")
    Button {
      audio.toggle()
    } label: {
      Image(systemName: audio.playing ? "pause.fill" : "play.fill").frame(width: 48, height: 48)
        .foregroundStyle(palette.paper).background(palette.spruce, in: Circle())
    }.accessibilityLabel(audio.playing ? "Pause" : "Play")
    Button {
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
  var body: some View {
    if let b = s.book(audio.current) {
      HStack(spacing: 8) {
        Button {
          app.path.append(.player)
        } label: {
          VStack(alignment: .leading, spacing: 4) {
            Text(b.Title).font(.heading(17)).lineLimit(1)
            Text(clock(audio.at) + " of " + clock(b.duration)).font(.footnote).foregroundStyle(
              .secondary)
          }.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
        }.buttonStyle(.plain)
        TransportButtons(audio: audio)
      }.padding(.horizontal, 20).padding(.vertical, 8).background(palette.wash)
    }
  }
}

struct PlayerScreen: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let s: Shelf
  @ObservedObject var audio: Audio
  @State private var drag: Double?
  var body: some View {
    GeometryReader { geo in
      if let b = s.book(audio.current) {
        ScrollView {
          let wide = geo.size.width >= 740
          let layout =
            wide
            ? AnyLayout(HStackLayout(alignment: .top, spacing: 40))
            : AnyLayout(VStackLayout(spacing: 24))
          layout {
            deck(b)
            LazyVStack(alignment: .leading, spacing: 8) {
              if !(b.Chapters ?? []).isEmpty { Text("Chapters").font(.heading(26)) }
              ForEach(b.Chapters ?? [], id: \.Start) { chapter in
                Button {
                  audio.seek(chapter.Start)
                } label: {
                  HStack {
                    Text(chapter.Title).multilineTextAlignment(.leading)
                    Spacer()
                    Text(clock(chapter.Start)).font(.footnote)
                  }.padding(12).contentShape(Rectangle())
                }.buttonStyle(.plain).background(
                  b.chapter(audio.at) == chapter.Title ? palette.wash : Color.clear,
                  in: .rect(cornerRadius: 8))
              }
            }.frame(maxWidth: .infinity)
          }.frame(maxWidth: 1080).padding(20)
        }.frame(maxWidth: .infinity)
      }
    }.background(palette.paper).toolbar {
      Button("Close player") {
        audio.pause()
        audio.clear()
        app.path.removeAll { $0 == .player }
      }
    }
  }
  func deck(_ b: Book) -> some View {
    VStack(spacing: 16) {
      Cover(b: b).frame(maxWidth: 320).padding(.horizontal, 20)
      Text(b.Title).font(.heading(28)).multilineTextAlignment(.center)
      Text(b.Author).foregroundStyle(.secondary)
      if let ch = b.chapter(audio.at), ch != b.Title { Text(ch) }
      VStack(spacing: 4) {
        GeometryReader { box in
          Wave(progress: drag ?? audio.at / b.duration).contentShape(Rectangle())
            .gesture(
              DragGesture(minimumDistance: 0).onChanged {
                drag = min(1, max(0, $0.location.x / box.size.width))
              }
              .onEnded { _ in
                if let drag { audio.seek(drag * b.duration) }
                drag = nil
              })
        }.frame(height: 56)
          .accessibilityElement().accessibilityLabel("Playback position").accessibilityValue(
            clock(audio.at)
          )
          .accessibilityAdjustableAction { audio.skip($0 == .increment ? 15 : -15) }
        HStack {
          Text(clock(audio.at))
          Spacer()
          Text("−" + clock(b.duration - audio.at))
        }.font(.footnote)
      }
      HStack(spacing: 8) {
        Menu {
          ForEach([0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3], id: \.self) { rate in
            Button("\(rate.formatted())×") { audio.rate(Float(rate)) }
          }
        } label: {
          Text("\(audio.speed.formatted())×").frame(minWidth: 44, minHeight: 44)
        }.accessibilityLabel("Playback speed")
        Spacer()
        TransportButtons(audio: audio)
        Spacer()
        Button {
          app.edit(b, "bookmark", time: audio.at)
        } label: {
          Image(systemName: "bookmark").frame(width: 44, height: 44)
        }
        .accessibilityLabel("Bookmark position")
      }.font(.title3)
      if let e = s.ebook(b), s.Download {
        Narration(e: e, a: b, switching: true)
      }
    }.frame(maxWidth: .infinity)
  }
}

struct Narration: View {
  @EnvironmentObject var app: Library
  let e: Book, a: Book, switching: Bool
  @State private var choosing = false
  var body: some View {
    Button(switching ? "Switch to reading" : "Read with narration") {
      guard app.client?.canFollow(e.id) == true else {
        app.read(e)
        return
      }
      if !e.Tied && e.Place.Revision > 0 && e.Place.Spine != nil && !e.Place.Finished
        && !a.Place.Finished
      {
        choosing = true
      } else {
        app.read(e, along: true)
        if !switching { app.listen(a, show: false) }
      }
    }.confirmationDialog(
      "Where should narration start?", isPresented: $choosing, titleVisibility: .visible
    ) {
      Button("Start at reading position") {
        app.startAlong(e.id, fromText: true, switching: switching)
      }
      Button("Start at listening position") {
        app.startAlong(e.id, fromText: false, switching: switching)
      }
    } message: {
      Text("Pagehound will move the other edition to the matching passage.")
    }
  }
}

struct Reader: View {
  @Environment(\.palette) private var palette
  @EnvironmentObject var app: Library
  let b: Book
  @ObservedObject var audio: Audio
  let c: MobileClient
  @State var index: Int
  @State var paragraph: Int
  @State var saveJump: Bool
  @State private var page: Page?
  @State private var visible: Int?
  @State private var manual = false
  @State private var failed = false
  @State private var retry = 0
  @State private var options = false
  @State private var pending: Task<Void, Never>?
  private var cue: Int {
    guard audio.playing, c.canFollow(b.id), audio.current == b.Pair else { return -1 }
    return Int(c.cue(b.Pair, seconds: audio.at))
  }
  private var requestID: String { "\(b.MapID)-\(index)-\(retry)" }
  var body: some View {
    Group {
      if let page {
        ScrollView {
          LazyVStack(alignment: .leading, spacing: 16) {
            ForEach(page.Rows.indices, id: \.self) { i in
              Text(page.Rows[i]).font(app.type.font(page.Publisher)).lineSpacing(
                app.type.wide ? 14 : 8
              )
              .frame(maxWidth: .infinity, alignment: .leading).padding(.leading, 12)
              .overlay(alignment: .leading) {
                if app.marker && page.Ready && cue == index * 100001 + i {
                  Rectangle().fill(palette.spruce).frame(width: 3)
                }
              }.id(i)
            }
          }.scrollTargetLayout()
          footer(page)
        }
        .scrollPosition(id: $visible, anchor: .top)
        .simultaneousGesture(DragGesture().onChanged { _ in manual = true })
        .onChange(of: visible) { _, next in
          guard manual, let next, page.Rows.indices.contains(next) else { return }
          paragraph = next
          scheduleSave()
        }
        .onChange(of: cue, initial: true) { _, value in
          guard page.Ready, value >= 0 else { return }
          let spine = value / 100001
          let row = value % 100001
          manual = false
          paragraph = row
          if spine != index {
            self.page = nil
            index = spine
          } else if page.Rows.indices.contains(row) {
            visible = row
          }
        }.frame(maxWidth: CGFloat(app.type.width)).padding(.horizontal, 20)
      } else if failed {
        Button("Retry") { retry += 1 }
      } else {
        ProgressView()
      }
    }
    .frame(maxWidth: .infinity, maxHeight: .infinity).background(palette.paper)
    .sheet(isPresented: $options) {
      if let page {
        ReaderOptions(page: page, b: b, index: index) { part, row in
          pending?.cancel()
          audio.pause()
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
    .toolbar {
      Button {
        options = true
      } label: {
        Image(systemName: "textformat.size")
      }.accessibilityLabel("Reading options").disabled(page == nil)
      if c.canFollow(b.id) {
        Button(app.marker ? "Hide marker" : "Show marker") { app.marker.toggle() }
      }
      Button {
        app.edit(b, "bookmark", spine: index, paragraph: paragraph)
      } label: {
        Image(systemName: "bookmark")
      }
      .accessibilityLabel("Bookmark page").disabled(page == nil)
    }
    .task(id: requestID) {
      failed = false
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
        guard !Task.isCancelled else { return }
        failed = true
        app.fail(c, error)
      }
    }
  }
  func scheduleSave() {
    pending?.cancel()
    let s = index
    let p = paragraph
    pending = Task {
      do { try await Task.sleep(for: .milliseconds(450)) } catch { return }
      if app.client === c { app.edit(b, "place", spine: s, paragraph: p) }
    }
  }
  func footer(_ page: Page) -> some View {
    VStack(spacing: 16) {
      Text("Section \(index+1) of \(page.Count)").font(.footnote)
      if page.Ready && c.canFollow(b.id) {
        Button("Use this reading position") {
          pending?.cancel()
          audio.pause()
          app.edit(b, "place", "consent", spine: index, paragraph: paragraph)
        }
      }
      HStack {
        if index > 0 { Button("Previous section") { move(index - 1) } }
        Spacer()
        if index + 1 < page.Count {
          Button("Next section") { move(index + 1) }
        } else {
          Button("Finish book") {
            pending?.cancel()
            app.edit(b, "place", "finished", spine: index, paragraph: max(0, page.Rows.count - 1))
            app.path.removeLast()
          }
        }
      }
    }.padding(.vertical, 24)
  }
  func move(_ next: Int) {
    pending?.cancel()
    audio.pause()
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
struct ReaderOptions: View {
  @EnvironmentObject var app: Library
  @Environment(\.dismiss) var dismiss
  let page: Page, b: Book, index: Int
  let select: (Int, Int) -> Void
  @State private var query = ""
  @State private var tab = "Contents"
  var results: [Int] {
    Array(
      page.Rows.indices.filter { page.Rows[$0].localizedCaseInsensitiveContains(query) }.prefix(40))
  }
  var body: some View {
    NavigationStack {
      VStack {
        Picker("Reading options", selection: $tab) {
          ForEach(["Contents", "Find", "Text", "Bookmarks"], id: \.self) { Text($0).tag($0) }
        }.pickerStyle(.segmented).padding(.horizontal, 14)
        List {
          switch tab {
          case "Contents":
            ForEach(page.Titles.indices, id: \.self) { i in
              Button {
                dismiss()
                select(i, 0)
              } label: {
                HStack {
                  Text(page.Titles[i].isEmpty ? "Section \(i+1)" : page.Titles[i])
                  Spacer()
                  if i == index { Image(systemName: "checkmark") }
                }
              }
            }
          case "Find":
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
          case "Text":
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
            ).lineSpacing(app.type.wide ? 14 : 7)
          default:
            if (b.Bookmarks ?? []).isEmpty { Text("No bookmarks yet.") }
            ForEach(b.Bookmarks ?? [], id: \.ID) { mark in
              if let spine = mark.Spine {
                Button(mark.label) {
                  dismiss()
                  select(spine, mark.Paragraph)
                }
              }
            }
          }
        }
      }.navigationTitle("Reading options").navigationBarTitleDisplayMode(.inline).toolbar {
        Button("Done") { dismiss() }
      }
    }
  }
}
