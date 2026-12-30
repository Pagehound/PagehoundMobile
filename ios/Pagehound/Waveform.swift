import SwiftUI

// The web, Android, iPhone and desktop players draw the same bars. Keep
// these numbers in step with Waveform.kt.
enum WaveShape {
  static let count = 96
  static let muted = 0.19

  /// No height yet means a low, even line.
  static func bar(_ i: Int, value: Double, width: Double, area: Double) -> CGRect {
    let pitch = width / Double(count)
    let bar = pitch * 0.58
    let height = max(0.92 * area * value, bar, 2)
    return CGRect(x: Double(i) * pitch + (pitch - bar) / 2, y: (area - height) / 2, width: bar, height: height)
  }

  /// The web's drawing for job progress. It stands for no recording.
  static let decoration: [Double] = {
    let peaks: [(height: Double, center: Double, width: Double)] = [
      (25, 0.01, 0.039), (8, 0.085, 0.043), (27, 0.236, 0.048), (6, 0.35, 0.032), (30, 0.48, 0.06),
      (7, 0.59, 0.034), (20, 0.724, 0.05), (8, 0.83, 0.035), (27, 0.946, 0.05),
    ]
    return (0..<count).map { i in
      let x = Double(i) / Double(count)
      let sum = peaks.reduce(0.0) { $0 + $1.height * exp(-pow((x - $1.center) / $1.width, 2)) }
      return (3 + sum * (0.88 + 0.12 * sin(x * 398))) / 33
    }
  }()

  static func played(_ i: Int, progress: Double) -> Bool { Double(i) / Double(count) < progress }

  /// Chapter marks that fit without touching. The start needs no mark.
  static func marks(_ starts: [Double], duration: Double, width: Double) -> [Double] {
    guard duration > 0 else { return [] }
    var last = -Double.infinity
    return starts.filter { $0 > 0 }.map { $0 / duration * width }.filter { x in
      guard x - last >= 8, x <= width - 3 else { return false }
      last = x
      return true
    }
  }

  static func parse(_ text: String) -> [Double] {
    let heights = (try? JSONDecoder().decode([Double].self, from: Data(text.utf8))) ?? []
    return heights.count == count ? heights : []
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
  let Paths: Int64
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
  let Paths: Int64
}
