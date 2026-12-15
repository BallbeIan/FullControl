import SwiftUI

@main
struct FullControlApp: App {
    @StateObject private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            NavigationStack {
                HomeView()
            }
            .environmentObject(model)
            .tint(Color.accentColor)
        }
    }
}
