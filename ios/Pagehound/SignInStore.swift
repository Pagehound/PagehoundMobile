import Foundation
import Mobile
import Security
import UIKit

// Keychain items can outlive the sandbox. Only the installation that wrote
// this non-backed-up marker may use the item, even after a reinstall.
final class SignInStore: NSObject, MobileLoginVaultProtocol {
  private let marker = DeviceStorage.root.appendingPathComponent("signed-in")
  private let query: [CFString: Any] = [
    kSecClass: kSecClassGenericPassword,
    kSecAttrService: "codes.noli.pagehound.login",
    kSecAttrAccount: "current",
    kSecAttrSynchronizable: false,
  ]
  private var task = UIBackgroundTaskIdentifier.invalid

  func loadLogin(_ error: NSErrorPointer) -> String {
    do {
      _ = try Data(contentsOf: marker)
    } catch let issue as CocoaError where issue.code == .fileReadNoSuchFile {
      return ""
    } catch let issue {
      error?.pointee = issue as NSError
      return ""
    }
    var request = query
    request[kSecReturnData] = true
    var result: CFTypeRef?
    let status = SecItemCopyMatching(request as CFDictionary, &result)
    if status == errSecItemNotFound { return "" }
    guard status == errSecSuccess, let data = result as? Data,
      let login = String(data: data, encoding: .utf8)
    else {
      error?.pointee = NSError(domain: NSOSStatusErrorDomain, code: Int(status))
      return ""
    }
    return login
  }

  func storeLogin(_ record: String?) -> Bool {
    guard let record else { return false }
    if record.isEmpty {
      let status = SecItemDelete(query as CFDictionary)
      do {
        try FileManager.default.removeItem(at: marker)
      } catch let issue as CocoaError where issue.code == .fileNoSuchFile {
      } catch {
        return status == errSecSuccess || status == errSecItemNotFound
      }
      return true
    }
    do {
      _ = try DeviceStorage.prepare()
      let values: [CFString: Any] = [
        kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
        kSecValueData: Data(record.utf8),
      ]
      var status = SecItemUpdate(query as CFDictionary, values as CFDictionary)
      if status == errSecItemNotFound {
        status = SecItemAdd(query.merging(values) { _, new in new } as CFDictionary, nil)
      }
      guard status == errSecSuccess else { return false }
      try Data([1]).write(
        to: marker, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
      return true
    } catch { return false }
  }

  // Refresh tokens rotate once. Keep background audio's refresh and its
  // Keychain update together without blocking the main thread on Go locks.
  func refreshActivity(_ active: Bool) {
    DispatchQueue.main.async {
      self.finishTask()
      if active {
        self.task = UIApplication.shared.beginBackgroundTask(withName: "Pagehound sign-in") {
          self.finishTask()
        }
      }
    }
  }

  @MainActor private func finishTask() {
    if task != .invalid {
      UIApplication.shared.endBackgroundTask(task)
      task = .invalid
    }
  }
}
