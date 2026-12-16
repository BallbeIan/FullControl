import SwiftUI

struct HomeView: View {
    @EnvironmentObject var model: AppModel
    @EnvironmentObject var lock: AppLock
    @Environment(\.scenePhase) private var scenePhase
    @State private var adding = false
    @State private var removing: Pc?

    var body: some View {
        List {
            Section("Your PCs") {
                if model.pcs.isEmpty {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("No PCs yet").font(.headline)
                        Text("Install the FullControl agent on a Windows PC, then scan the QR code it shows.")
                            .font(.subheadline).foregroundStyle(.secondary)
                    }.padding(.vertical, 6)
                }
                ForEach(model.pcs) { pc in
                    NavigationLink(value: pc) { PcRow(pc: pc) }
                        .swipeActions {
                            Button("Remove", role: .destructive) { removing = pc }
                        }
                        .contextMenu {
                            Button("Check again") { Task { await model.refresh(pc) } }
                            Button("Remove", role: .destructive) { removing = pc }
                        }
                }
            }
            if lock.available {
                Section(footer: Text("Asks for the device passcode or Face ID / Touch ID when the app opens and after a minute away.")) {
                    Toggle("Ask for the device passcode", isOn: $lock.enabled)
                }
            }
            Section {
                Button { adding = true } label: { Label("Add a PC", systemImage: "plus.circle.fill") }
            }
        }
        .navigationTitle("FullControl")
        .navigationDestination(for: Pc.self) { DetailView(pc: $0) }
        .sheet(isPresented: $adding) { NavigationStack { AddPcView() }.environmentObject(model) }
        .confirmationDialog("Remove this PC from the app?", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }),
                            titleVisibility: .visible, presenting: removing) { pc in
            Button("Remove \(pc.name)", role: .destructive) { model.remove(pc) }
        } message: { _ in Text("The PC itself is not changed. You can add it again by scanning its QR code.") }
        .overlay(alignment: .bottom) { Toast() }
        .refreshable { await model.refreshAll() }
        .task { await model.refreshAll() }
        .onChange(of: scenePhase) { phase in
            if phase == .active { Task { await model.refreshAll() } }
        }
    }
}

extension Pc: Hashable {
    func hash(into hasher: inout Hasher) { hasher.combine(id) }
}

struct PcRow: View {
    @EnvironmentObject var model: AppModel
    let pc: Pc

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: "desktopcomputer").font(.title2).foregroundStyle(.white)
                .frame(width: 40, height: 40).background(Color.accentColor, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            VStack(alignment: .leading, spacing: 2) {
                Text(pc.name).font(.headline)
                Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
            }
            Spacer()
            Circle().fill(color).frame(width: 10, height: 10)
        }
    }

    private var color: Color {
        switch model.status[pc.id] ?? .checking {
        case .online: return .green
        case .offline: return .red
        case .checking: return .gray
        }
    }

    private var subtitle: String {
        switch model.status[pc.id] ?? .checking {
        case .online(let info): return info.uptimeSeconds >= 0 ? "Online · up \(formatUptime(info.uptimeSeconds))" : "Online"
        case .offline: return "Offline"
        case .checking: return "Checking…"
        }
    }
}

/// A short message at the bottom of the screen.
struct Toast: View {
    @EnvironmentObject var model: AppModel
    var body: some View {
        if let text = model.message {
            Text(text).font(.subheadline).padding(.horizontal, 16).padding(.vertical, 10)
                .background(.thinMaterial, in: Capsule()).padding(.bottom, 20)
                .transition(.move(edge: .bottom).combined(with: .opacity))
        }
    }
}
