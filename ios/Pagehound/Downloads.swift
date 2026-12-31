import Foundation
import Mobile
import Network
import SwiftUI

// This directory (including the manifest) is private to Pagehound and
// excluded from backups. Background audio can read it after first unlock.
enum DeviceStorage {
  static let root = URL.applicationSupportDirectory.appending(
    path: "Pagehound", directoryHint: .isDirectory)
  static func prepare() throws -> String {
    var url = root
    try FileManager.default.createDirectory(
      at: url, withIntermediateDirectories: true,
      attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
    var flags = URLResourceValues()
    flags.isExcludedFromBackup = true
    try url.setResourceValues(flags)
    return url.path
  }
  static func summary() async -> (Int, Int) {
    await Task.detached { (MobileSavedCount(root.path), MobileUnsyncedCount(root.path)) }.value
  }
}

private struct Downloads: Decodable {
  struct Preferences: Decodable { let EPUB, Audio, Timing: Bool }
  struct Asset: Decodable, Identifiable {
    let Key, Title, State, Reason: String
    let Size, Received: Int64
    var id: String { Key }
  }
  let Settings: Preferences
  let Assets: [Asset]?
  let Pending: [DownloadComparison]?
  let Notice: String
  let Count, TimingCount: Int
  let Until, Bytes: Int64
  let Offline: Bool
}

struct DownloadPanel: View {
  @EnvironmentObject var app: Library
  @Environment(\.browseFilters) private var filters
  @Environment(\.palette) var palette
  let id: String
  @State private var status: Downloads?
  @State private var decision: Downloads.Asset?
  @State private var failure = ""
  @State private var reset = false
  @State private var paused = false
  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      if paused || app.client?.storagePaused() == true {
        Text(
          "Downloads are paused. Free up space and sign in again. If the problem continues you can remove the local copies."
        )
        Button("Remove downloads", role: .destructive) { reset = true }
          .confirmationDialog(
            "Remove all downloads and unsynced places from this device and sign out?",
            isPresented: $reset, titleVisibility: .visible
          ) {
            Button("Remove downloads and sign out", role: .destructive) { app.logout(erase: true) }
          }
      } else if let d = status {
        if id.isEmpty { preferences(d) } else { Text("On this device").font(.heading(22)) }
        if !d.Notice.isEmpty { Text(d.Notice).foregroundStyle(.secondary) }
        if !failure.isEmpty { Text(failure).foregroundStyle(.red) }
        ForEach(visibleAssets(d)) { asset in
          assetRow(asset, offline: d.Offline)
        }
      }
    }.frame(maxWidth: .infinity, alignment: .leading)
      .task(id: [String(app.clientEpoch), id]) {
        guard let c = app.client else { return }
        while !Task.isCancelled && app.client === c {
          await refresh(c)
          try? await Task.sleep(for: .seconds(1))
        }
      }
      .confirmationDialog(
        decision.map { prompt($0) } ?? "Download",
        isPresented: Binding(get: { decision != nil }, set: { if !$0 { decision = nil } }),
        titleVisibility: .visible, presenting: decision
      ) { a in
        let remove = a.State == "Downloaded" || a.State == "Downloading" || a.State == "Queued"
        Button(
          remove ? (a.State == "Downloaded" ? "Remove download" : "Cancel download") : "Download",
          role: remove ? .destructive : nil
        ) {
          app.download(a.Key, save: !remove)
        }
        Button("Cancel", role: .cancel) {}
      }
  }
  private func visibleAssets(_ summary: Downloads) -> [Downloads.Asset] {
    let assets = summary.Assets ?? []
    guard !id.isEmpty && filters.scoped else { return assets }
    guard let s = app.shelf?.scoped(filters), let book = s.book(id) else { return [] }
    // Read Along timing and the second format require a visible companion.
    return s.book(book.Pair) == nil ? assets.filter { $0.Key == id } : assets
  }

  func bytes(_ n: Int64) -> String {
    ByteCountFormatter.string(fromByteCount: n, countStyle: .file)
  }
  private func prompt(_ a: Downloads.Asset) -> String {
    let amount = a.Size > 0 ? " (\(bytes(a.Size)))" : ""
    if a.State == "Downloaded" {
      return a.Key.hasPrefix("timing:")
        ? "Remove Read Along timing from this device?"
        : "Remove \(a.Title) and its Read Along timing from this device?"
    }
    if a.State == "Downloading" || a.State == "Queued" { return "Stop downloading \(a.Title)?" }
    return "Download \(a.Title)\(amount) over the current connection?"
  }
  @ViewBuilder private func assetRow(_ a: Downloads.Asset, offline: Bool) -> some View {
    VStack(alignment: .leading, spacing: 4) {
      HStack(spacing: 12) {
        VStack(alignment: .leading, spacing: 4) {
          Text(a.Title)
          let note = [a.Size > 0 ? bytes(a.Size) : "", a.Reason.isEmpty ? a.State : a.Reason].filter
          { !$0.isEmpty }.joined(separator: " · ")
          if !note.isEmpty { Text(note).font(.footnote).foregroundStyle(palette.ink.opacity(0.78)) }
        }
        Spacer()
        if !offline {
          let verb =
            a.State == "Downloaded"
            ? "Remove" : ["Downloading", "Queued"].contains(a.State) ? "Cancel" : "Download"
          Button(verb) { decision = a }.frame(minHeight: 44).disabled(
            a.Reason.hasPrefix("Requires")
          )
          .accessibilityLabel("\(verb) \(a.Title)")
        }
      }
      if a.State == "Downloading" && a.Size > 0 {
        ProgressView(value: Double(a.Received), total: Double(a.Size)).accessibilityLabel(a.Title)
      }
    }
  }
  @ViewBuilder private func preferences(_ d: Downloads) -> some View {
    let date = Date(timeIntervalSince1970: TimeInterval(d.Until))
    Text("\(bytes(d.Bytes)) saved on this device").foregroundStyle(
      .secondary)
    Text("Offline access until \(date.formatted(date: .abbreviated, time: .shortened)).")
      .font(.footnote)
    Text("Automatic downloads").font(.heading(22)).padding(.top, 8)
    setting("EPUBs", "epub", d.Settings.EPUB)
    setting("Audiobooks", "audio", d.Settings.Audio)
    setting("Read Along timing", "timing", d.Settings.Timing)
    Text(
      "Automatic downloads run while Pagehound is open and idle on unmetered Wi-Fi. Read Along timing also needs both files and a charger."
    ).font(.footnote).foregroundStyle(palette.ink.opacity(0.78))
    Text(
      "Turn a switch off to use the server on demand. Saved copies stay on this device until you remove them from the book."
    ).font(.footnote).foregroundStyle(palette.ink.opacity(0.78))
    if let pending = d.Pending, !pending.isEmpty {
      Divider()
      Text("Places on this device").font(.heading(22))
      ForEach(pending) { p in
        Text(p.Title).font(.headline)
        if let label = p.progressLabel, d.Offline || p.localAction != "device" { Text(label) }
        LabeledContent("This device", value: p.Device)
        if !d.Offline && p.Unavailable == true {
          Button("Discard device place", role: .destructive) {
            app.resolve(p.ID, choice: "server", review: p.Review)
          }
        } else if !d.Offline {
          LabeledContent(p.Uncertain ? "Last confirmed" : "Pagehound", value: p.Server)
          if p.Held == true {
            Text("Pagehound can’t apply this change to the current editions. Your saved change stays on this device until you discard it.")
          } else if p.PairChanged {
            Text("The matching edition changed. Your device place will stay here unless you discard it.")
          } else if p.AudienceChanged {
            Text("The book changed libraries. Review both places before saving.")
          } else if p.Uncertain {
            Text(
              p.Later
                ? "Retry the first save, then review your newer place."
                : "The last save is unconfirmed. Retry sends the same save.")
          } else if p.Changed {
            Text("The server place changed. Choose which place to keep.")
          }
          if let action = p.localAction {
            Button(p.Uncertain ? "Retry same save" : p.progressLabel ?? "Use device place") {
              app.resolve(p.ID, choice: action, review: p.Review)
            }
          }
          Button(p.Held == true ? "Discard device change" :
                   (p.PairChanged || p.Uncertain ? "Discard device place" : "Keep server place")) {
            app.resolve(p.ID, choice: "server", review: p.Review)
          }
        }
      }
    }
    if d.Offline {
      Button(app.reconnectLabel) { app.reconnect() }.disabled(app.connecting)
    } else if d.Count > 0 {
      Button("Open offline library") { app.useDownloads() }
    }
  }
  private func setting(_ label: String, _ kind: String, _ value: Bool) -> some View {
    Toggle(
      label,
      isOn: Binding(
        get: { value },
        set: { flag in
          guard let c = app.client else { return }
          Task {
            do {
              try await Task.detached { try c.setAutomatic(kind, on: flag) }.value
              await refresh(c)
            } catch { failure = error.localizedDescription }
          }
        })
    ).tint(palette.spruce).frame(minHeight: 44)
  }
  private func refresh(_ c: MobileClient) async {
    let key = id
    let data = await Task.detached { c.downloads(key) }.value
    if app.client === c {
      paused = c.storagePaused()
      status = try? JSONDecoder().decode(Downloads.self, from: Data(data.utf8))
    }
  }
}
struct DownloadSettings: View {
  @Environment(\.palette) var palette
  var body: some View {
    ScrollView { DownloadPanel(id: "").padding(20).frame(maxWidth: 700, alignment: .leading) }
      .frame(maxWidth: .infinity).background(palette.paper).navigationTitle("Downloads")
  }
}

final class DownloadWorker {
  private let monitor = NWPathMonitor()
  private var loop: Task<Void, Never>?
  init() {
    monitor.pathUpdateHandler = { path in
      guard path.status == .satisfied else { return }
      DispatchQueue.main.async { Library.shared.nudge() }
    }
    monitor.start(queue: DispatchQueue(label: "codes.noli.pagehound.network"))
  }
  @MainActor func update(_ app: Library, active: Bool) {
    loop?.cancel()
    guard active, let client = app.client else { return }
    UIDevice.current.isBatteryMonitoringEnabled = true
    loop = Task {
      while !Task.isCancelled && app.client === client {
        if app.recheckAccess(client) { return }
        app.pollAccess(client)
        let path = monitor.currentPath
        let wifi =
          path.status == .satisfied && path.usesInterfaceType(.wifi) && !path.isExpensive
          && !path.isConstrained
        let charging = [UIDevice.BatteryState.charging, .full].contains(
          UIDevice.current.batteryState)
        let reading = app.path.contains {
          if case .reader = $0 { return true }
          return false
        }
        let idle = !reading && !app.audio.playing && !app.busy && app.grant == nil
        do {
          let more = try await Task.detached(priority: .utility) {
            try client.checkAccess()
            return client.runDownloads(wifi, charging: charging, idle: idle)
          }.value
          if app.recheckAccess(client) { return }
          if client.closed() {
            if app.client === client { app.logout("Your session ended. Sign in again.") }
            return
          }
          try await Task.sleep(for: more ? .milliseconds(40) : .milliseconds(1500))
        } catch is CancellationError { return } catch {
          guard app.client === client else { return }
          if app.recheckAccess(client) { return }
          if client.accessEnded() {
            if !app.busy {
              app.leaveDownloads(expired: true)
              return
            }
          } else {
            app.error = error.localizedDescription
          }
          try? await Task.sleep(for: .seconds(2))
        }
      }
    }
  }
}
