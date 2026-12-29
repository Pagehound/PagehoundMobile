import CarPlay
import Combine
import SwiftUI

@main
final class Application: UIResponder, UIApplicationDelegate {
  func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil
  ) -> Bool {
    Library.shared.start()
    return true
  }
}

// Observe completion without retaining event details or changing how UIKit
// delivers touches to SwiftUI and the reader's scrolling gestures.
private final class ReaderWindow: UIWindow {
  override func sendEvent(_ event: UIEvent) {
    if windowScene?.activationState == .foregroundActive {
      if event.allTouches?.contains(where: { $0.phase == .ended }) == true
        || (event as? UIPressesEvent)?.allPresses.contains(where: { $0.phase == .ended }) == true {
        Library.shared.noteUse()
      }
    }
    super.sendEvent(event)
  }
}

final class PhoneScene: UIResponder, UIWindowSceneDelegate {
  var window: UIWindow?
  private var curtain: UIView?
  func scene(
    _ scene: UIScene, willConnectTo session: UISceneSession, options: UIScene.ConnectionOptions
  ) {
    guard let scene = scene as? UIWindowScene else { return }
    let window = ReaderWindow(windowScene: scene)
    window.rootViewController = UIHostingController(
      rootView: Root(sceneID: session.persistentIdentifier).environmentObject(Library.shared))
    window.makeKeyAndVisible()
    self.window = window
  }
  func sceneDidEnterBackground(_ scene: UIScene) {
    Library.shared.leaveForeground(scene.session.persistentIdentifier)
  }
  func sceneDidDisconnect(_ scene: UIScene) {
    Library.shared.leaveForeground(scene.session.persistentIdentifier)
    Library.shared.disconnect(scene.session.persistentIdentifier)
    Library.shared.setActive(scene.session.persistentIdentifier, false)
  }
  func sceneWillResignActive(_ scene: UIScene) {
    Library.shared.setActive(scene.session.persistentIdentifier, false)
    guard let window, curtain == nil else { return }
    let cover = UIView(frame: window.bounds)
    cover.backgroundColor = .systemBackground
    cover.autoresizingMask = [.flexibleWidth, .flexibleHeight]
    window.addSubview(cover)
    curtain = cover
  }
  func sceneDidBecomeActive(_ scene: UIScene) {
    Library.shared.setActive(scene.session.persistentIdentifier, true)
    curtain?.removeFromSuperview()
    curtain = nil
  }
}

final class CarScene: UIResponder, CPTemplateApplicationSceneDelegate {
  private var controller: CPInterfaceController?
  private var observer: AnyCancellable?
  private let list = CPListTemplate(title: "Pagehound", sections: [])
  func templateApplicationScene(
    _ scene: CPTemplateApplicationScene, didConnect interfaceController: CPInterfaceController
  ) {
    controller = interfaceController
    interfaceController.setRootTemplate(list, animated: false, completion: nil)
    observer = Library.shared.$shelf.receive(on: DispatchQueue.main).sink { [weak self] shelf in
      self?.update(shelf)
    }
  }
  private func update(_ shelf: Shelf?) {
    guard let shelf else {
      controller?.popToRootTemplate(animated: false, completion: nil)
      list.emptyViewTitleVariants = ["Sign in on your phone while parked"]
      list.updateSections([])
      return
    }
    list.emptyViewTitleVariants = ["No audiobooks"]
    let books = shelf.recordings
    let rows = books.prefix(CPListTemplate.maximumItemCount).map { b in
      let row = CPListItem(text: b.Title, detailText: b.Author)
      row.playbackProgress = CGFloat(min(1, b.Place.Seconds / b.duration))
      let id = b.id
      row.handler = { [weak self] _, done in
        let app = Library.shared
        guard let next = app.shelf?.book(id), next.audio, !app.blocked, !app.busy, app.grant == nil
        else {
          done()
          return
        }
        app.listen(next, show: false)
        if let controller = self?.controller, controller.topTemplate !== CPNowPlayingTemplate.shared
        {
          controller.pushTemplate(CPNowPlayingTemplate.shared, animated: true, completion: nil)
        }
        done()
      }
      return row
    }
    list.updateSections([CPListSection(items: rows)])
  }
  func templateApplicationScene(
    _ scene: CPTemplateApplicationScene,
    didDisconnectInterfaceController interfaceController: CPInterfaceController
  ) {
    observer = nil
    controller = nil
  }
}
