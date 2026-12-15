import AVFoundation
import SwiftUI

/// A full-screen camera that reports the first QR code it sees (or nil if the user cancels).
struct ScannerView: View {
    let onResult: (String?) -> Void
    @State private var denied = false

    var body: some View {
        ZStack(alignment: .topTrailing) {
            Color.black.ignoresSafeArea()
            if denied {
                VStack(spacing: 12) {
                    Text("Camera access is off").font(.headline).foregroundStyle(.white)
                    Text("Allow the camera for FullControl in Settings, or add the PC by typing instead.")
                        .multilineTextAlignment(.center).foregroundStyle(.white.opacity(0.8))
                    Button("Open Settings") {
                        if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
                    }.buttonStyle(.borderedProminent)
                }.padding(32).frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                CameraPreview(onCode: { onResult($0) }).ignoresSafeArea()
                VStack {
                    Spacer()
                    Text("Point the camera at the QR code on the PC").padding(10)
                        .background(.black.opacity(0.6), in: Capsule()).foregroundStyle(.white).padding(.bottom, 40)
                }.frame(maxWidth: .infinity)
            }
            Button { onResult(nil) } label: {
                Image(systemName: "xmark.circle.fill").font(.largeTitle).symbolRenderingMode(.palette)
                    .foregroundStyle(.white, .black.opacity(0.5))
            }.padding()
        }
        .task {
            switch AVCaptureDevice.authorizationStatus(for: .video) {
            case .authorized: break
            case .notDetermined: denied = !(await AVCaptureDevice.requestAccess(for: .video))
            default: denied = true
            }
        }
    }
}

private struct CameraPreview: UIViewRepresentable {
    let onCode: (String) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onCode) }

    func makeUIView(context: Context) -> PreviewView {
        let view = PreviewView()
        let session = AVCaptureSession()
        if let device = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: device), session.canAddInput(input) {
            session.addInput(input)
            let output = AVCaptureMetadataOutput()
            if session.canAddOutput(output) {
                session.addOutput(output)
                output.setMetadataObjectsDelegate(context.coordinator, queue: .main)
                output.metadataObjectTypes = [.qr]
            }
        }
        view.previewLayer.session = session
        view.previewLayer.videoGravity = .resizeAspectFill
        context.coordinator.session = session
        DispatchQueue.global(qos: .userInitiated).async { session.startRunning() }
        return view
    }

    func updateUIView(_ uiView: PreviewView, context: Context) {}

    static func dismantleUIView(_ uiView: PreviewView, coordinator: Coordinator) { coordinator.session?.stopRunning() }

    final class Coordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate {
        let onCode: (String) -> Void
        var session: AVCaptureSession?
        private var done = false
        init(_ onCode: @escaping (String) -> Void) { self.onCode = onCode }

        func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput objects: [AVMetadataObject], from connection: AVCaptureConnection) {
            guard !done, let text = (objects.first as? AVMetadataMachineReadableCodeObject)?.stringValue else { return }
            done = true
            onCode(text)
        }
    }
}

private final class PreviewView: UIView {
    override class var layerClass: AnyClass { AVCaptureVideoPreviewLayer.self }
    var previewLayer: AVCaptureVideoPreviewLayer { layer as! AVCaptureVideoPreviewLayer }
}
