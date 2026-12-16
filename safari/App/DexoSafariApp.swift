import AppKit
import SafariServices

private enum DexoSetup {
    static let groupID = "group.net.getdexo.safari"
    static let extensionID = "net.getdexo.DexoSafariExtension"

    static func connect() throws {
        guard let cli = Bundle.main.url(forResource: "dxo", withExtension: nil) else {
            throw NSError(domain: "DexoSafari", code: 1, userInfo: [NSLocalizedDescriptionKey: "The bundled dxo executable is missing."])
        }
        let process = Process()
        process.executableURL = cli
        process.arguments = ["ps"]
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        let finished = DispatchSemaphore(value: 0)
        process.terminationHandler = { _ in finished.signal() }
        try process.run()
        guard finished.wait(timeout: .now() + 15) == .success else {
            if process.isRunning { process.terminate() }
            throw NSError(domain: "DexoSafari", code: 5,
                          userInfo: [NSLocalizedDescriptionKey: "Dexo did not respond within 15 seconds. Check the service and choose Reconnect."])
        }
        guard process.terminationStatus == 0 else {
            throw NSError(domain: "DexoSafari", code: 2, userInfo: [NSLocalizedDescriptionKey: "Dexo's local service did not start."])
        }

        let tokenFile = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Application Support/dexo/token")
        let token = try String(contentsOf: tokenFile, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        guard token.count == 64 else {
            throw NSError(domain: "DexoSafari", code: 3, userInfo: [NSLocalizedDescriptionKey: "The Dexo service token is invalid."])
        }
        guard let group = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: groupID),
              let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first else {
            throw NSError(domain: "DexoSafari", code: 4, userInfo: [NSLocalizedDescriptionKey: "The Safari App Group or Downloads folder is unavailable."])
        }
        let config: [String: String] = ["token": token, "downloadDirectory": downloads.path]
        let data = try JSONSerialization.data(withJSONObject: config)
        let destination = group.appendingPathComponent("service.json")
        try data.write(to: destination, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    private var window: NSWindow!
    private var status: NSTextField!

    func applicationDidFinishLaunching(_ notification: Notification) {
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 460, height: 180),
                          styleMask: [.titled, .closable, .miniaturizable],
                          backing: .buffered, defer: false)
        window.title = "Dexo for Safari"
        window.center()

        let title = NSTextField(labelWithString: "Dexo for Safari")
        title.font = .boldSystemFont(ofSize: 20)
        title.frame = NSRect(x: 24, y: 126, width: 410, height: 28)
        status = NSTextField(labelWithString: "Connecting to Dexo…")
        status.frame = NSRect(x: 24, y: 88, width: 410, height: 36)
        status.lineBreakMode = .byWordWrapping
        status.maximumNumberOfLines = 2
        let hint = NSTextField(labelWithString: "Enable the extension in Safari Settings → Extensions.")
        hint.frame = NSRect(x: 24, y: 67, width: 410, height: 22)
        let reconnect = NSButton(title: "Reconnect", target: self, action: #selector(connect))
        reconnect.frame = NSRect(x: 24, y: 22, width: 110, height: 32)
        let settings = NSButton(title: "Open Safari Settings", target: self, action: #selector(openSafariSettings))
        settings.frame = NSRect(x: 142, y: 22, width: 180, height: 32)
        for view in [title, status!, hint, reconnect, settings] { window.contentView?.addSubview(view) }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        connect()
    }

    @objc private func connect() {
        status.stringValue = "Connecting to Dexo…"
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let result: String
            do {
                try DexoSetup.connect()
                result = "Connected. Dexo is ready for links from Safari."
            } catch {
                result = "Connection failed: \(error.localizedDescription)"
            }
            DispatchQueue.main.async { self?.status.stringValue = result }
        }
    }

    @objc private func openSafariSettings() {
        SFSafariApplication.showPreferencesForExtension(withIdentifier: DexoSetup.extensionID) { [weak self] error in
            if let error { DispatchQueue.main.async { self?.status.stringValue = error.localizedDescription } }
        }
    }
}

@main
struct DexoSafariMain {
    static func main() {
        let application = NSApplication.shared
        let delegate = AppDelegate()
        application.delegate = delegate
        application.run()
    }
}
