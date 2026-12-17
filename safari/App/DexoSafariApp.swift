import AppKit
import SafariServices

private enum DexoSetup {
    static let groupID = "group.net.getdexo.safari"
    static let extensionID = "net.getdexo.DexoSafariExtension"
    static let service = URL(string: "http://127.0.0.1:39009/v1/settings")!

    static func validToken(_ token: String) -> Bool {
        token.utf8.count == 64 && token.utf8.allSatisfy {
            (48...57).contains($0) || (97...102).contains($0)
        }
    }

    static func readSelectedToken(_ url: URL) throws -> String {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        let token = try String(contentsOf: url, encoding: .utf8)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard validToken(token) else {
            throw NSError(domain: "DexoSafari", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "Choose Dexo's 64-character token file."])
        }
        return token
    }

    static func savedToken() -> String? {
        guard let group = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: groupID),
              let data = try? Data(contentsOf: group.appendingPathComponent("service.json")),
              let config = try? JSONSerialization.jsonObject(with: data) as? [String: String],
              let token = config["token"], validToken(token) else { return nil }
        return token
    }

    static func save(_ token: String) throws {
        guard validToken(token),
              let group = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: groupID),
              let downloads = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first else {
            throw NSError(domain: "DexoSafari", code: 2,
                          userInfo: [NSLocalizedDescriptionKey: "The Safari App Group or Downloads folder is unavailable."])
        }
        let config = ["token": token, "downloadDirectory": downloads.path]
        let data = try JSONSerialization.data(withJSONObject: config)
        let destination = group.appendingPathComponent("service.json")
        try data.write(to: destination, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
    }

    static func checkService(token: String, completion: @escaping (Result<Void, Error>) -> Void) {
        var request = URLRequest(url: service)
        request.httpMethod = "HEAD"
        request.timeoutInterval = 5
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        URLSession.shared.dataTask(with: request) { _, response, error in
            if let error { completion(.failure(error)); return }
            if (response as? HTTPURLResponse)?.statusCode == 200 {
                completion(.success(()))
            } else {
                completion(.failure(NSError(domain: "DexoSafari", code: 3,
                    userInfo: [NSLocalizedDescriptionKey: "Dexo did not accept this token. Start Dexo and choose its current token file."])))
            }
        }.resume()
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    private var window: NSWindow!
    private var status: NSTextField!

    func applicationDidFinishLaunching(_ notification: Notification) {
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 520, height: 245),
                          styleMask: [.titled, .closable, .miniaturizable],
                          backing: .buffered, defer: false)
        window.title = "Dexo for Safari"
        window.center()

        let title = NSTextField(labelWithString: "Dexo for Safari")
        title.font = .boldSystemFont(ofSize: 20)
        title.frame = NSRect(x: 24, y: 192, width: 470, height: 28)
        let instructions = NSTextField(wrappingLabelWithString:
            "Install Dexo, run dxo ui to start its local service, then choose the token file from your Dexo configuration folder. The token never leaves this Mac.")
        instructions.frame = NSRect(x: 24, y: 128, width: 470, height: 56)
        status = NSTextField(wrappingLabelWithString: "Choose Dexo's token file to connect Safari.")
        status.frame = NSRect(x: 24, y: 76, width: 470, height: 45)
        let choose = NSButton(title: "Choose token file…", target: self, action: #selector(chooseToken))
        choose.frame = NSRect(x: 24, y: 24, width: 154, height: 32)
        let reconnectButton = NSButton(title: "Reconnect", target: self, action: #selector(reconnect))
        reconnectButton.frame = NSRect(x: 186, y: 24, width: 104, height: 32)
        let settings = NSButton(title: "Safari Settings", target: self, action: #selector(openSafariSettings))
        settings.frame = NSRect(x: 298, y: 24, width: 150, height: 32)
        for view in [title, instructions, status!, choose, reconnectButton, settings] {
            window.contentView?.addSubview(view)
        }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        reconnect()
    }

    @objc private func chooseToken() {
        let panel = NSOpenPanel()
        panel.message = "Choose the token file created by dxo ui. It is usually in ~/Library/Application Support/dexo/."
        panel.prompt = "Connect"
        panel.canChooseDirectories = false
        panel.canChooseFiles = true
        panel.allowsMultipleSelection = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            let token = try DexoSetup.readSelectedToken(url)
            check(token: token, saveOnSuccess: true)
        } catch {
            status.stringValue = "Connection failed: \(error.localizedDescription)"
        }
    }

    @objc private func reconnect() {
        guard let token = DexoSetup.savedToken() else {
            status.stringValue = "Choose Dexo's token file to connect Safari."
            return
        }
        check(token: token, saveOnSuccess: false)
    }

    private func check(token: String, saveOnSuccess: Bool) {
        status.stringValue = "Checking the local Dexo service…"
        DexoSetup.checkService(token: token) { [weak self] result in
            DispatchQueue.main.async {
                switch result {
                case .success:
                    do {
                        if saveOnSuccess { try DexoSetup.save(token) }
                        self?.status.stringValue = "Connected. Enable Dexo in Safari Settings → Extensions."
                    } catch {
                        self?.status.stringValue = "Connection failed: \(error.localizedDescription)"
                    }
                case .failure(let error):
                    self?.status.stringValue = "Connection failed: \(error.localizedDescription)"
                }
            }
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
