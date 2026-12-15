import SwiftUI

struct AddPcView: View {
    @EnvironmentObject var model: AppModel
    @Environment(\.dismiss) private var dismiss
    @State private var scanning = false
    @State private var manual = false
    @State private var busy = false
    @State private var error: String?
    @State private var address = ""
    @State private var port = "8443"
    @State private var token = ""
    @State private var found: String?

    var body: some View {
        List {
            Section {
                Button { scanning = true } label: { Label("Scan the QR code", systemImage: "qrcode.viewfinder") }
                    .disabled(busy)
            } footer: {
                Text("The agent on the PC shows the code after you install it (Start menu → FullControl → Pair a phone).")
            }
            if let error { Section { Text(error).foregroundStyle(.red) } }
            if busy { Section { HStack { ProgressView(); Text("Connecting…").padding(.leading, 8) } } }
            Section {
                DisclosureGroup("Add by typing", isExpanded: $manual) {
                    TextField("Address (IP or name)", text: $address).textInputAutocapitalization(.never).autocorrectionDisabled()
                    TextField("Port", text: $port).keyboardType(.numberPad)
                    if let found {
                        Text("Certificate fingerprint").font(.caption).foregroundStyle(.secondary)
                        Text(found).font(.system(.footnote, design: .monospaced))
                        Text("Check that this is the same as on the PC before you continue.").font(.footnote).foregroundStyle(.secondary)
                        SecureField("Token", text: $token).textInputAutocapitalization(.never).autocorrectionDisabled()
                        Button("Add PC") { addManually() }.disabled(token.count != 64 || busy)
                    } else {
                        Button("Read the certificate") { readCertificate() }.disabled(address.isEmpty || busy)
                    }
                }
            }
        }
        .navigationTitle("Add a PC")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } } }
        .fullScreenCover(isPresented: $scanning) {
            ScannerView { code in
                scanning = false
                guard let code else { return }
                guard let link = PairingLink.parse(code) else { error = "That isn't a FullControl code."; return }
                busy = true; error = nil
                Task {
                    do { _ = try await model.pair(link); dismiss() } catch { self.error = describe(error) }
                    busy = false
                }
            }
        }
    }

    private func describe(_ error: Error) -> String {
        (error as? AgentError)?.errorDescription ?? error.localizedDescription
    }

    private func readCertificate() {
        guard let p = Int(port), (1...65535).contains(p) else { error = "The port must be a number."; return }
        busy = true; error = nil
        Task {
            do { found = try await model.client.fingerprintOf(host: address.trimmingCharacters(in: .whitespaces), port: p) } catch { self.error = describe(error) }
            busy = false
        }
    }

    private func addManually() {
        guard let p = Int(port), let found else { return }
        busy = true; error = nil
        Task {
            do {
                _ = try await model.add(host: address.trimmingCharacters(in: .whitespaces), port: p, token: token.lowercased(), fingerprint: found)
                dismiss()
            } catch { self.error = describe(error) }
            busy = false
        }
    }
}
