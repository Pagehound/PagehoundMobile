import Mobile
import SwiftUI

struct Paint: Decodable {
  let Background, Text, Accent: String
  var paper: Color { Color(rgb: Background) }
  var ink: Color { Color(rgb: Text) }
  var spruce: Color { Color(rgb: Accent) }
  var wash: Color {
    let bg = Int(Background.dropFirst(), radix: 16) ?? 0
    let fg = Int(Accent.dropFirst(), radix: 16) ?? 0
    func blend(_ shift: Int) -> Double {
      Double(((bg >> shift) & 255) * 9 + ((fg >> shift) & 255)) / 2550
    }
    return Color(red: blend(16), green: blend(8), blue: blend(0))
  }
  static let day = Paint(Background: "#fcfbf8", Text: "#272722", Accent: "#23594a")
  static let night = Paint(Background: "#211f1c", Text: "#f6f2e9", Accent: "#a8d9c4")
  static let contrast = Paint(Background: "#ffffff", Text: "#000000", Accent: "#002c84")
}
extension Color {
  fileprivate init(rgb: String) {
    let n = Int(rgb.dropFirst(), radix: 16) ?? 0
    self.init(
      red: Double(n >> 16) / 255, green: Double((n >> 8) & 255) / 255, blue: Double(n & 255) / 255)
  }
}
private struct PaletteKey: EnvironmentKey { static let defaultValue = Paint.day }
extension EnvironmentValues {
  var palette: Paint {
    get { self[PaletteKey.self] }
    set { self[PaletteKey.self] = newValue }
  }
}
struct Theme: Decodable {
  let ID, Name: String
  let Light, Dark: Paint
}
struct Choice: Equatable {
  let revision: String
  var mode, theme, night: String
}
struct Look: Decodable {
  let Revision, Mode, ThemeName, Night, DefaultTheme: String
  let Conflict, Unsupported: Bool
  let Themes: [Theme]
  enum CodingKeys: String, CodingKey {
    case Revision, Mode, Night, DefaultTheme, Themes, Conflict, Unsupported
    case ThemeName = "Theme"
  }
  var choice: Choice { Choice(revision: Revision, mode: Mode, theme: ThemeName, night: Night) }
  func sample(_ draft: Choice, _ dark: Bool) -> Paint {
    let id = dark && draft.night != "same" ? draft.night : draft.theme
    let selected = Themes.first { $0.ID == id } ?? Themes.first { $0.ID == DefaultTheme }
    return dark ? selected?.Dark ?? .night : selected?.Light ?? .day
  }
}

final class Appearance: ObservableObject {
  @Published var current: Look?
  @Published var draft: Choice?
  @Published var saving = false
  @Published var error = ""
  @Published var now = Date()
  private let queue = DispatchQueue(label: "codes.noli.pagehound.appearance")
  private var refreshCount = 0

  func dark(_ system: ColorScheme) -> Bool {
    switch current?.Mode {
    case "light", "contrast": return false
    case "dark": return true
    case "day":
      let zone = TimeZone.autoupdatingCurrent
      return MobileIsNight(
        zone.identifier, Int64(now.timeIntervalSince1970), Int64(zone.secondsFromGMT(for: now) / 60)
      )
    default: return system == .dark
    }
  }
  var override: ColorScheme? {
    guard let current, !current.Unsupported, current.Mode != "system" else { return nil }
    return dark(.light) ? .dark : .light
  }

  var themeName: String {
    guard let current, !current.Unsupported else { return "" }
    let key = current.ThemeName.isEmpty ? current.DefaultTheme : current.ThemeName
    return current.Themes.first { $0.ID == key }?.Name ?? ""
  }

  func palette(_ dark: Bool) -> Paint {
    guard let current else { return dark ? .night : .day }
    return current.Mode == "contrast" ? .contrast : current.sample(current.choice, dark)
  }

  func refresh(explicit: Bool = false, save: Choice? = nil) {
    let app = Library.shared
    now = Date()
    guard let c = app.client, self === app.appearance, !saving,
      explicit || save != nil || (current?.Unsupported != true && refreshCount == 0)
    else { return }
    if save != nil { saving = true } else { refreshCount += 1 }
    queue.async {
      let result = Result { () throws -> Look in
        var issue: NSError?
        let json = c.appearance(
          save?.revision ?? "", mode: save?.mode ?? "", main: save?.theme ?? "",
          night: save?.night ?? "", error: &issue)
        if let issue { throw issue }
        return try JSONDecoder().decode(Look.self, from: Data(json.utf8))
      }
      DispatchQueue.main.async {
        guard app.client === c else { return }
        if save != nil { self.saving = false } else { self.refreshCount -= 1 }
        switch result {
        case .success(let next):
          self.current = next
          self.error = ""
          if next.Unsupported || (save != nil && !next.Conflict) { self.draft = nil }
        case .failure(let err):
          if c.closed() {
            app.fail(c, err)
          } else {
            self.error = "Couldn’t update appearance. Try again."
          }
        }
      }
    }
  }
}

struct AppearanceScreen: View {
  @ObservedObject var appearance: Appearance
  @Environment(\.palette) private var palette
  var body: some View {
    ScrollView {
      VStack(alignment: .leading, spacing: 20) {
        Text("Appearance").font(.heading(32))
        if !appearance.error.isEmpty {
          Text(appearance.error)
          Button("Retry") { appearance.refresh(explicit: true) }
        }
        if let current = appearance.current {
          if current.Unsupported {
            Text("Update Pagehound on your server to sync themes.")
          } else {
            controls(current)
          }
        } else if appearance.error.isEmpty {
          ProgressView()
        }
      }.frame(maxWidth: 640, alignment: .leading).padding(20)
    }.frame(maxWidth: .infinity).background(palette.paper)
      .onAppear { appearance.refresh(explicit: true) }
  }

  @ViewBuilder func controls(_ look: Look) -> some View {
    let choice = appearance.draft ?? look.choice
    let stale = choice.revision != look.Revision
    let key: (WritableKeyPath<Choice, String>) -> Binding<String> = { path in
      Binding(
        get: { (appearance.draft ?? look.choice)[keyPath: path] },
        set: { value in
          var change = appearance.draft ?? look.choice
          change[keyPath: path] = value
          appearance.draft = change
        })
    }
    VStack(spacing: 16) {
      LabeledContent("Style") {
        Picker("Style", selection: key(\.mode)) {
          Text("System").tag("system")
          Text("Light").tag("light")
          Text("Dark").tag("dark")
          Text("Day & Night").tag("day")
          Text("High contrast").tag("contrast")
        }.labelsHidden().accessibilityLabel("Style").accessibilityIdentifier("appearance-style")
      }
      themePicker("Main theme", look, key(\.theme), night: false)
      themePicker("Dark theme", look, key(\.night), night: true)
    }.disabled(appearance.saving)
    if choice.mode == "contrast" {
      Text("High contrast uses black text on white instead of theme colors.")
    }
    HStack(spacing: 12) {
      ForEach([false, true], id: \.self) { dark in
        let paint = look.sample(choice, dark)
        VStack(alignment: .leading, spacing: 8) {
          Text(dark ? "Dark" : "Light").foregroundStyle(paint.spruce)
          Text("Pagehound").font(.heading(20)).minimumScaleFactor(0.7).foregroundStyle(paint.ink)
        }.frame(maxWidth: .infinity, alignment: .leading).padding(16).background(
          paint.paper, in: .rect(cornerRadius: 12)
        )
        .overlay(RoundedRectangle(cornerRadius: 12).stroke(palette.ink.opacity(0.18)))
      }
    }
    if stale {
      Text("Appearance changed on another device. Review the latest settings before saving.")
      Button("Show latest settings") { appearance.draft = nil }
    } else {
      Button(appearance.saving ? "Saving…" : "Save appearance") { appearance.refresh(save: choice) }
        .buttonStyle(.borderedProminent).foregroundStyle(
          choice == look.choice ? palette.ink : palette.paper
        )
        .disabled(appearance.saving || choice == look.choice)
    }
  }

  func themePicker(_ title: String, _ look: Look, _ key: Binding<String>, night: Bool) -> some View
  {
    LabeledContent(title) {
      Picker(title, selection: key) {
        if night { Text("Same as main").tag("same") }
        Text("Server default").tag("")
        ForEach(look.Themes, id: \.ID) { theme in Text(theme.Name).tag(theme.ID) }
        if !key.wrappedValue.isEmpty && key.wrappedValue != "same"
          && !look.Themes.contains(where: { $0.ID == key.wrappedValue })
        {
          Text("Unavailable").tag(key.wrappedValue)
        }
      }.labelsHidden().accessibilityLabel(title)
    }
  }
}
