import AVFoundation
import Combine
import MediaPlayer
import Mobile
import UniformTypeIdentifiers

// The URL contains only an opaque identifier. Requests are fulfilled through
// the same session as the catalog, including rotating credentials.
private final class RangeLoader: NSObject, AVAssetResourceLoaderDelegate {
  let queue = DispatchQueue(label: "codes.noli.pagehound.ranges")
  let book: Book
  let index: Int
  let client: MobileClient
  private var active = Set<ObjectIdentifier>()

  init(_ b: Book, _ i: Int, _ c: MobileClient) {
    book = b
    index = i
    client = c
  }
  func resourceLoader(
    _ loader: AVAssetResourceLoader, didCancel request: AVAssetResourceLoadingRequest
  ) {
    active.remove(ObjectIdentifier(request))
  }
  func resourceLoader(
    _ loader: AVAssetResourceLoader,
    shouldWaitForLoadingOfRequestedResource request: AVAssetResourceLoadingRequest
  ) -> Bool {
    let t = book.Tracks[index]
    if let info = request.contentInformationRequest {
      info.contentType = (UTType(mimeType: t.MIME) ?? .audio).identifier
      info.contentLength = t.Bytes
      info.isByteRangeAccessSupported = true
    }
    guard let data = request.dataRequest else {
      request.finishLoading()
      return true
    }
    let end =
      data.requestsAllDataToEndOfResource
      ? t.Bytes : data.requestedOffset + Int64(data.requestedLength)
    active.insert(ObjectIdentifier(request))
    fill(request, from: max(data.currentOffset, data.requestedOffset), to: min(t.Bytes, end))
    return true
  }

  private func fill(_ request: AVAssetResourceLoadingRequest, from: Int64, to: Int64) {
    let key = ObjectIdentifier(request)
    guard from < to else {
      active.remove(key)
      request.finishLoading()
      return
    }
    DispatchQueue.global(qos: .userInitiated).async { [weak self] in
      guard let self else { return }
      let result = Result {
        try self.client.audio(
          self.book.id, generation: self.book.Generation,
          index: self.index, start: from, size: min(to - from, 262144))
      }
      if self.client.accessChanged() {
        DispatchQueue.main.async { Library.shared.recheckAccess(self.client) }
      }
      self.queue.async {
        guard self.active.contains(key), !request.isCancelled else { return }
        do {
          let bytes = try result.get()
          guard !bytes.isEmpty else { throw URLError(.zeroByteResource) }
          request.dataRequest?.respond(with: bytes)
          self.fill(request, from: from + Int64(bytes.count), to: to)
        } catch {
          self.active.remove(key)
          request.finishLoading(with: error)
        }
      }
    }
  }
}

final class Audio: NSObject, ObservableObject {
  @Published private(set) var current = ""
  @Published private(set) var at: Double = 0
  @Published private(set) var playing = false
  @Published private(set) var speed: Float = 1
  private let player = AVPlayer()
  private var loader: RangeLoader?
  private var clockObserver: Any?
  private var status: NSKeyValueObservation?
  private var lastSave = Date()
  private var lastPosition: Double?
  @Published private(set) var wantsPlay = false {
    didSet { if oldValue && !wantsPlay { lib.stoppedAt = .now } }
  }
  private var interrupted = false
  private var seeking = false
  private var atNaturalEnd = false
  private var seekID = UUID()
  private var lib: Library { .shared }
  private let session = AVAudioSession.sharedInstance()
  private let sessionQueue = DispatchQueue(label: "codes.noli.pagehound.audio-session")

  override init() {
    super.init()
    let center = MPRemoteCommandCenter.shared()
    func command(_ command: MPRemoteCommand, _ perform: @escaping (MPRemoteCommandEvent) -> Void) {
      command.addTarget { event in
        DispatchQueue.main.async { perform(event) }
        return .success
      }
    }
    command(center.playCommand) { [weak self] _ in self?.resume() }
    command(center.pauseCommand) { [weak self] _ in self?.pause() }
    command(center.togglePlayPauseCommand) { [weak self] _ in self?.toggle() }
    center.skipForwardCommand.preferredIntervals = [15]
    center.skipBackwardCommand.preferredIntervals = [15]
    command(center.skipForwardCommand) { [weak self] _ in self?.skip(15) }
    command(center.skipBackwardCommand) { [weak self] _ in self?.skip(-15) }
    command(center.changePlaybackPositionCommand) { [weak self] event in
      if let event = event as? MPChangePlaybackPositionCommandEvent {
        self?.seek(event.positionTime)
      }
    }
    let nc = NotificationCenter.default
    nc.addObserver(
      self, selector: #selector(ended), name: .AVPlayerItemDidPlayToEndTime, object: nil)
    nc.addObserver(
      self, selector: #selector(failed), name: .AVPlayerItemFailedToPlayToEndTime, object: nil)
    nc.addObserver(
      self, selector: #selector(interruption), name: AVAudioSession.interruptionNotification,
      object: session)
    nc.addObserver(
      self, selector: #selector(routeChanged), name: AVAudioSession.routeChangeNotification,
      object: session)
    clockObserver = player.addPeriodicTimeObserver(
      forInterval: CMTime(seconds: 0.25, preferredTimescale: 600), queue: .main
    ) { [weak self] _ in
      self?.tick()
    }
  }

  func start(_ book: Book, client: MobileClient, at position: Double?) {
    if current == book.id, position == nil {
      resume()
      return
    }
    save()
    lastPosition = nil
    current = book.id
    load(book, client, position ?? book.resumeTime, play: true)
  }

  private func load(_ b: Book, _ c: MobileClient, _ time: Double, play: Bool) {
    let index = c.track(at: b.id, seconds: time)
    guard b.Tracks.indices.contains(index) else { return }
    player.pause()
    let next = RangeLoader(b, index, c)
    let asset = AVURLAsset(url: URL(string: "pagehound://track/" + UUID().uuidString)!)
    asset.resourceLoader.setDelegate(next, queue: next.queue)
    let item = AVPlayerItem(asset: asset)
    item.preferredForwardBufferDuration = 10
    loader = next
    wantsPlay = play
    playing = false
    player.replaceCurrentItem(with: item)
    status = item.observe(\.status, options: [.new, .initial]) { [weak self] item, _ in
      DispatchQueue.main.async {
        guard let self, self.player.currentItem === item else { return }
        if item.status == .failed { self.failure() }
      }
    }
    jump(time)
  }
  private func jump(_ time: Double) {
    guard let l = loader else { return }
    // Every item load, including replay, finishes by seeking here.
    atNaturalEnd = false
    at = time
    seeking = true
    let id = UUID()
    seekID = id
    let offset = max(0, time - l.book.Tracks[l.index].Offset)
    player.seek(
      to: CMTime(seconds: offset, preferredTimescale: 1000), toleranceBefore: .zero,
      toleranceAfter: .zero
    ) { [weak self] done in
      DispatchQueue.main.async {
        guard let self, self.seekID == id else { return }
        self.seeking = false
        guard done else {
          self.failure()
          return
        }
        if self.wantsPlay { self.activate() }
        self.publish()
      }
    }
  }
  private func activate() {
    // Activation can block while iOS negotiates the route. Order it with
    // deactivation, and never start an obsolete item after a seek or logout.
    let request = seekID
    sessionQueue.async { [weak self, session] in
      let result = Result {
        try session.setCategory(.playback, mode: .spokenAudio)
        try session.setActive(true)
      }
      DispatchQueue.main.async { [weak self] in
        guard let self, self.seekID == request, self.wantsPlay,
          self.loader?.client === self.lib.client, self.loader?.client.closed() == false
        else { return }
        guard case .success = result else {
          self.failure()
          return
        }
        self.player.rate = self.speed
        self.lastSave = Date()
      }
    }
  }
  // A server-derived move must not be sent back as a direct observation.
  func adopt(_ b: Book, client: MobileClient) {
    guard current == b.id, loader?.client === client else { return }
    let resume = wantsPlay && !b.Place.Finished
    lastPosition = b.Place.Seconds
    load(b, client, b.Place.Seconds, play: resume)
  }
  func resume() {
    guard let l = loader, !lib.blocked, !lib.busy, lib.grant == nil else { return }
    wantsPlay = true
    if player.currentItem?.status == .failed || at >= l.book.duration {
      load(l.book, l.client, at >= l.book.duration ? 0 : at, play: true)
    } else if !seeking {
      activate()
    }
  }
  func pause() {
    wantsPlay = false
    interrupted = false
    player.pause()
    tick()
    playing = false
    save()
    publish()
  }
  func toggle() { wantsPlay ? pause() : resume() }
  func skip(_ amount: Double) { seek(at + amount) }
  func seek(_ seconds: Double) {
    guard !lib.busy, !lib.blocked, lib.grant == nil else { return }
    guard let l = loader, seconds.isFinite else { return }
    let goal = max(0, min(seconds, l.book.duration))
    if l.client.track(at: current, seconds: goal) == l.index {
      jump(goal)
    } else {
      load(l.book, l.client, goal, play: wantsPlay)
    }
    save()
  }
  func rate(_ value: Float) {
    speed = value
    if wantsPlay && !seeking && player.rate != 0 { player.rate = value }
    publish()
  }
  private func tick() {
    guard let l = loader, !seeking else { return }
    let now = player.currentTime().seconds
    if !atNaturalEnd && now.isFinite { at = min(l.book.duration, l.book.Tracks[l.index].Offset + now) }
    if lib.recheckAccess(l.client) { return }
    lib.pollAccess(l.client)
    if l.client.accessEnded() {
      guard !lib.busy else {
        player.pause()
        return
      }
      wantsPlay = false
      playing = false
      player.pause()
      save()
      lib.leaveDownloads(expired: true)
      return
    }
    let actuallyPlaying = player.timeControlStatus == .playing
    if playing != actuallyPlaying {
      playing = actuallyPlaying
      publish()
    }
    if playing && Date().timeIntervalSince(lastSave) >= 15 {
      save()
      publish()
    }
  }
  private func save(finished: Bool = false) {
    guard let l = loader, l.client === lib.client, !lib.blocked,
      (lastPosition != at && at < l.book.duration) || finished
    else { return }
    lastPosition = at
    lastSave = Date()
    lib.edit(l.book, "place", finished ? "finished" : "", time: at)
  }
  private func publish() {
    guard let l = loader else { return }
    MPNowPlayingInfoCenter.default().nowPlayingInfo = [
      MPMediaItemPropertyTitle: l.book.Title, MPMediaItemPropertyArtist: l.book.Author,
      MPMediaItemPropertyPlaybackDuration: l.book.duration,
      MPNowPlayingInfoPropertyElapsedPlaybackTime: at,
      MPNowPlayingInfoPropertyPlaybackRate: playing ? speed : 0,
    ]
  }
  @objc private func ended(_ note: Notification) {
    guard let l = loader, let item = note.object as? AVPlayerItem, item === player.currentItem,
      !seeking, wantsPlay, l.client === lib.client
    else { return }
    if l.index + 1 < l.book.Tracks.count {
      load(l.book, l.client, l.book.Tracks[l.index + 1].Offset, play: wantsPlay)
      save()
    } else {
      atNaturalEnd = true
      at = l.book.duration
      playing = false
      wantsPlay = false
      save(finished: true)
      publish()
    }
  }
  @objc private func failed(_ note: Notification) {
    if let item = note.object as? AVPlayerItem, item === player.currentItem { failure() }
  }
  private func failure() {
    if let c = loader?.client, lib.recheckAccess(c) { return }
    player.pause()
    playing = false
    wantsPlay = false
    publish()
    if loader?.client.closed() == true {
      lib.logout("Your session ended. Sign in again.")
    } else {
      lib.error = "Playback stopped. Check your connection and press play."
    }
  }
  @objc private func interruption(_ note: Notification) {
    guard let type = note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt else { return }
    if type == AVAudioSession.InterruptionType.began.rawValue {
      let wasPlaying = wantsPlay
      pause()
      interrupted = wasPlaying
    } else if interrupted {
      interrupted = false
      let flags = note.userInfo?[AVAudioSessionInterruptionOptionKey] as? UInt ?? 0
      if AVAudioSession.InterruptionOptions(rawValue: flags).contains(.shouldResume) { resume() }
    }
  }
  @objc private func routeChanged(_ note: Notification) {
    if note.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt
      == AVAudioSession.RouteChangeReason.oldDeviceUnavailable.rawValue
    {
      DispatchQueue.main.async { self.pause() }
    }
  }
  func clear() {
    seekID = UUID()
    status = nil
    player.pause()
    player.replaceCurrentItem(with: nil)
    loader = nil
    current = ""
    playing = false
    interrupted = false
    wantsPlay = false
    seeking = false
    atNaturalEnd = false
    at = 0
    speed = 1
    lastPosition = nil
    MPNowPlayingInfoCenter.default().nowPlayingInfo = nil
    sessionQueue.async { [session] in
      try? session.setActive(false, options: .notifyOthersOnDeactivation)
    }
  }
}
