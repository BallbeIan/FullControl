import SwiftUI

struct DetailView: View {
    @EnvironmentObject var model: AppModel
    @Environment(\.dismiss) private var dismiss
    let pc: Pc
    @State private var infoOpen = false
    @State private var powerOpen = false
    @State private var confirm: PowerAction?
    @State private var removing = false

    private var status: PcStatus { model.status[pc.id] ?? .checking }
    private var info: AgentInfo? { if case let .online(i) = status { return i } else { return nil } }

    var body: some View {
        List {
            if case .offline = status {
                Section {
                    Button { Task { await model.wake(pc) } } label: {
                        Label { VStack(alignment: .leading) {
                            Text("Wake up this PC").font(.headline)
                            Text(model.current(pc).macs.isEmpty ? "Needs the PC to be seen online once with agent 1.17 or newer"
                                 : "Sends a Wake-on-LAN signal over your network").font(.subheadline).foregroundStyle(.secondary)
                        } } icon: { Image(systemName: "power") }
                    }.disabled(model.current(pc).macs.isEmpty)
                } footer: {
                    Text("Works on the same network as the PC (not through Tailscale). The PC must be set up for it: in the FullControl window on the PC choose Prepare for Wake-on-LAN, and switch on Wake on LAN in its BIOS.")
                }
            }
            Section {
                NavigationLink {
                    ScreenView(pc: pc)
                } label: {
                    Label { VStack(alignment: .leading) {
                        Text("View screen").font(.headline)
                        Text(model.supports(pc, "screen") ? "See and control the PC from here" : "Not available right now").font(.subheadline).foregroundStyle(.secondary)
                    } } icon: { Image(systemName: "display") }
                }.disabled(!model.supports(pc, "screen"))
            }
            Section {
                DisclosureGroup("Info", isExpanded: $infoOpen) {
                    row("Address", "\(pc.host):\(pc.port)")
                    row("System", info.map { "\($0.os) \($0.arch)" } ?? "—")
                    row("Uptime", info.map { formatUptime($0.uptimeSeconds) } ?? "—")
                    row("Agent", info?.agentVersion ?? "—")
                    Button("Check again") { Task { await model.refresh(pc) } }
                    Button("Remove PC", role: .destructive) { removing = true }
                }
            }
            Section {
                DisclosureGroup("Power", isExpanded: $powerOpen) {
                    ForEach(PowerAction.allCases, id: \.self) { action in
                        Button(action.title, role: action == .lock ? nil : .destructive) {
                            if action == .lock { Task { await model.power(pc, action) } } else { confirm = action }
                        }
                    }
                }.disabled(!model.supports(pc, "power"))
            }
            Section {
                NavigationLink { CommandsView(pc: pc) } label: { Label("Commands", systemImage: "terminal") }
                    .disabled(!model.supports(pc, "commands"))
            }
        }
        .navigationTitle(pc.name)
        .navigationBarTitleDisplayMode(.inline)
        .task { await model.refresh(pc) }
        .confirmationDialog(confirm.map { "\($0.title) \(pc.name)?" } ?? "", isPresented: Binding(get: { confirm != nil }, set: { if !$0 { confirm = nil } }),
                            titleVisibility: .visible, presenting: confirm) { action in
            Button(action.title, role: .destructive) { Task { await model.power(pc, action) } }
        } message: { action in
            Text(action == .restart ? "Anything unsaved on the PC will be lost."
                 : "Anything unsaved on the PC will be lost, and you can't switch it back on from here.")
        }
        .confirmationDialog("Remove this PC from the app?", isPresented: $removing, titleVisibility: .visible) {
            Button("Remove \(pc.name)", role: .destructive) { model.remove(pc); dismiss() }
        }
        .overlay(alignment: .bottom) { Toast() }
    }

    private func row(_ title: String, _ value: String) -> some View {
        HStack { Text(title); Spacer(); Text(value).foregroundStyle(.secondary).multilineTextAlignment(.trailing) }
    }
}

struct CommandsView: View {
    @EnvironmentObject var model: AppModel
    let pc: Pc
    @State private var text = ""
    @State private var running = false
    @State private var output: String?
    @State private var naming = false
    @State private var name = ""

    var body: some View {
        List {
            Section("Run a command") {
                TextField("For example: ipconfig", text: $text, axis: .vertical)
                    .textInputAutocapitalization(.never).autocorrectionDisabled()
                HStack {
                    Button("Run") { run(text) }.disabled(text.trimmingCharacters(in: .whitespaces).isEmpty || running)
                    Spacer()
                    Button("Save as shortcut") { name = ""; naming = true }.disabled(text.trimmingCharacters(in: .whitespaces).isEmpty)
                }.buttonStyle(.borderless)
            }
            if running || output != nil {
                Section("Output") {
                    if running { ProgressView() }
                    if let output { Text(output).font(.system(.footnote, design: .monospaced)).textSelection(.enabled) }
                }
            }
            Section("Shortcuts") {
                if model.shortcuts.isEmpty { Text("No shortcuts yet. Type a command and choose Save as shortcut.").foregroundStyle(.secondary) }
                ForEach(model.shortcuts, id: \.self) { s in
                    Button { text = s.command; run(s.command) } label: {
                        VStack(alignment: .leading) { Text(s.name); Text(s.command).font(.footnote).foregroundStyle(.secondary) }
                    }
                    .swipeActions { Button("Delete", role: .destructive) { model.deleteShortcut(s) } }
                }
            }
        }
        .navigationTitle("Commands")
        .navigationBarTitleDisplayMode(.inline)
        .alert("Name this shortcut", isPresented: $naming) {
            TextField("Name", text: $name)
            Button("Save") {
                let trimmed = text.trimmingCharacters(in: .whitespaces)
                model.saveShortcut(name: name.isEmpty ? trimmed : name, command: trimmed)
            }
            Button("Cancel", role: .cancel) {}
        }
    }

    private func run(_ command: String) {
        running = true; output = nil
        Task {
            do {
                let r = try await model.client.run(model.current(pc), command: command.trimmingCharacters(in: .whitespaces))
                var text = r.output.isEmpty ? "(no output)" : r.output
                if r.truncated { text += "\n… output cut short" }
                if r.timedOut { text += "\n… stopped: it took too long" } else if r.exitCode != 0 { text += "\n(exit code \(r.exitCode))" }
                output = text
            } catch { output = error.localizedDescription }
            running = false
        }
    }
}
