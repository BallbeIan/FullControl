import LocalAuthentication
import SwiftUI

/// Asks for the device's own passcode / Face ID / Touch ID before the app shows anything, and again after a minute away. While the app
/// is not active (the app switcher picture) or locked, a plain cover hides the contents.
@MainActor
final class AppLock: ObservableObject {
    private static let key = "appLockOn"
    @Published var locked: Bool
    @Published var enabled: Bool {
        didSet { UserDefaults.standard.set(enabled, forKey: Self.key) }
    }
    private var leftAt: TimeInterval?

    /// Whether the device has a passcode at all (without one there is nothing to ask for).
    var available: Bool { LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) }
    var applies: Bool { enabled && available }

    init() {
        let on = UserDefaults.standard.object(forKey: Self.key) as? Bool ?? true
        enabled = on
        locked = on
    }

    func didLeave() { leftAt = ProcessInfo.processInfo.systemUptime } // uptime: setting the clock back does not help

    /// Returns true when the app comes back from the background (not from the passcode prompt, which only makes it inactive).
    @discardableResult
    func didReturn() -> Bool {
        guard let left = leftAt else { return false }
        if ProcessInfo.processInfo.systemUptime - left > 60 { locked = true }
        leftAt = nil
        return true
    }

    func unlock() async {
        guard applies else { locked = false; return }
        let context = LAContext()
        do {
            if try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: "Open FullControl") { locked = false }
        } catch {} // cancelled or failed: stays locked
    }
}

struct LockCover: View {
    @ObservedObject var lock: AppLock
    let active: Bool

    var body: some View {
        if (lock.applies && lock.locked) || !active {
            ZStack {
                Color(.systemBackground).ignoresSafeArea()
                if lock.applies && lock.locked {
                    VStack(spacing: 16) {
                        Image(systemName: "lock.fill").font(.system(size: 44)).foregroundStyle(.secondary)
                        Text("FullControl is locked").font(.headline)
                        Button("Unlock") { Task { await lock.unlock() } }.buttonStyle(.borderedProminent)
                    }
                }
            }
        }
    }
}
