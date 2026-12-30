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
