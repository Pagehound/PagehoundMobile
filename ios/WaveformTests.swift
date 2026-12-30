import CryptoKit
import Mobile
import XCTest

final class WaveformTests: XCTestCase {
  // Matches WaveformTest.kt. One unit is one point or dp.
  func testBars() {
    let full = WaveShape.bar(0, value: 1, width: 480, area: 56)
    XCTAssertEqual(full.width, 2.9, accuracy: 0.001)
    XCTAssertEqual(full.minX, 1.05, accuracy: 0.001)
    XCTAssertEqual(full.height, 51.52, accuracy: 0.001)
    XCTAssertEqual(full.midY, 28, accuracy: 0.001)
    XCTAssertEqual(WaveShape.bar(95, value: 1, width: 480, area: 56).minX, 476.05, accuracy: 0.001)
    XCTAssertEqual(WaveShape.bar(0, value: 0, width: 480, area: 56).height, 2.9, accuracy: 0.001)
    XCTAssertEqual(WaveShape.bar(0, value: 0, width: 192, area: 32).height, 2, accuracy: 0.001)
  }

  func testPosition() {
    for (progress, played) in [(0, 0), (0.5, 48), (0.501, 49), (1, 96)] {
      XCTAssertEqual((0..<96).filter { WaveShape.played($0, progress: progress) }.count, played)
    }
  }

  func testChapters() {
    XCTAssertEqual(WaveShape.marks([0, 10, 12, 20, 90, 99], duration: 100, width: 100), [10, 20, 90])
    XCTAssertEqual(WaveShape.marks([1], duration: 0, width: 100), [])
  }

  // The web's shape for job progress, never for a recording.
  func testDecoration() {
    XCTAssertEqual(WaveShape.decoration.count, 96)
    for (i, value) in [(0, 0.7194), (46, 0.9781), (95, 0.3857)] {
      XCTAssertEqual(WaveShape.decoration[i], value, accuracy: 0.0001)
    }
  }

  func testActivityDecoding() throws {
    let jobs = [("1", "1"), ("2", "1"), ("3", "2"), ("4", "3"), ("5", "4"), ("6", "5")].map {
      #"{"ID":"\#($0.0)","Item":"a","Ebook":"e\#($0.1)","Kind":"align","State":"running","Cause":"","Progress":3,"Revision":null,"Expired":false,"Refresh":true}"#
    }.joined(separator: ",")
    let text = #"{"Summary":{"Ready":"0 of 2 ready","Detail":"2 left to draw","Meter":0},"Entries":[{"Key":"a","Item":"a","Jobs":[\#(jobs)],"Wave":{"Heading":"Waveform","Label":"Drawing now","Text":"","Retry":false,"First":true},"Failures":null},{"Key":"failures","Item":"","Jobs":[],"Wave":null,"Failures":{"Title":"4 books","Text":"","Items":["b"],"Retry":true}}],"Empty":"","Every":10,"Paths":4}"#
    let view = try JSONDecoder().decode(ActivityView.self, from: Data(text.utf8))
    XCTAssertEqual(view.refresh, ["e1", "e2", "e3", "e4"])
    XCTAssertEqual(view.Summary?.Meter, 0)
    XCTAssertEqual(view.Every, 10)
    XCTAssertEqual(view.Paths, 4)
    XCTAssertEqual(view.Entries.map(\.id), ["a", "failures"])
    XCTAssertEqual(view.Entries[1].Failures?.Items, ["b"])
    let empty = try JSONDecoder().decode(
      ActivityView.self, from: Data(#"{"Summary":null,"Entries":[],"Empty":"No jobs yet.","Every":12,"Paths":0}"#.utf8))
    XCTAssertNil(empty.Summary)
    let note = try JSONDecoder().decode(
      WaveNoteText.self, from: Data(#"{"Ready":false,"Text":"Waveform waiting its turn.","Link":true,"Poll":true,"Paths":2}"#.utf8))
    XCTAssertTrue(note.Link && note.Poll && !note.Ready)
  }

  func testAnswers() {
    XCTAssertEqual(WaveShape.parse(""), [])
    XCTAssertEqual(WaveShape.parse("[0.2,1]"), [])
    XCTAssertEqual(WaveShape.parse("\([Double](repeating: 0.5, count: 96))"), [Double](repeating: 0.5, count: 96))
  }

  // The values every Pagehound app checks, through the compiled Go library.
  func testSharedReduction() throws {
    func bars(_ levels: [UInt8], _ count: Int) throws -> [Double] {
      try JSONDecoder().decode([Double].self, from: Data(MobileWaveformBars(Data(levels), count).utf8))
    }
    func near(_ got: some Collection<Double>, _ want: [Double], line: UInt = #line) {
      XCTAssertEqual(got.count, want.count, line: line)
      for (a, b) in zip(got, want) { XCTAssertEqual(a, b, accuracy: 0.00005001, line: line) }
    }
    let levels = (0..<1000).map { (i: Int) -> UInt8 in
      let base = i / 125 % 2 == 1 ? 60 : 20
      return UInt8(i * i % 151 + base)
    }
    XCTAssertEqual(
      SHA256.hash(data: levels).map { String(format: "%02x", $0) }.joined(),
      "08ca9ab1ddf88b3880b58071e29b89f3248c4168301ddc58fbaa3d10f9a3da23")
    near(try bars(levels, 8), [0.2532, 0.9173, 0.2461, 0.8979, 0.2354, 1, 0.2, 0.9315])
    let all = try bars(levels, 96)
    XCTAssertEqual(all.count, 96)
    near(all.prefix(6), [0.2, 0.572, 0.6057, 0.3474, 0.4125, 0.4928])
    near(all.suffix(3), [0.9402, 0.6473, 0.9568])
    XCTAssertEqual(all.reduce(0, +), 61.1498, accuracy: 0.00005001)
    near(try bars([150, 152, 151, 150], 4), [0.9373, 1, 0.9686, 0.9373])
    XCTAssertEqual(try bars([UInt8](repeating: 0, count: 200), 96), [Double](repeating: 0, count: 96))
  }
}
