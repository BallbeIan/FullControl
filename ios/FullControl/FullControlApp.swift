import SwiftUI

@main
struct FullControlApp: App {
    @StateObject private var model = AppModel()
    @StateObject private var lock = AppLock()
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            NavigationStack {
                HomeView()
            }
            .environmentObject(model)
            .tint(Color.accentColor)
            .overlay { LockCover(lock: lock, active: phase == .active) }
            .onChange(of: phase) { new in
                switch new {
                case .background: lock.didLeave()
                case .active:
                    if lock.didReturn(), lock.applies, lock.locked { Task { await lock.unlock() } }
                default: break
                }
            }
            .task { if lock.applies && lock.locked { await lock.unlock() } }
            .environmentObject(lock)
        }
    }
}
