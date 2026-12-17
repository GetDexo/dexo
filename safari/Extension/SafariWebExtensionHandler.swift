import Foundation
import SafariServices

final class SafariWebExtensionHandler: NSObject, NSExtensionRequestHandling {
    private let groupID = "group.net.getdexo.safari"
    private let service = URL(string: "http://127.0.0.1:39009")!

    func beginRequest(with context: NSExtensionContext) {
        guard let item = context.inputItems.first as? NSExtensionItem,
              let userInfo = item.userInfo as? [String: Any],
              let message = userInfo[SFExtensionMessageKey] as? [String: Any],
              let type = message["type"] as? String else {
            respond(context, ["ok": false, "error": "Invalid Dexo request."])
            return
        }

        guard let config = loadConfig() else {
            respond(context, ["ok": false, "error": "Open Dexo for Safari once to connect it."])
            return
        }

        switch type {
        case "ping":
            send(context, method: "HEAD", path: "/v1/settings", token: config.token,
                 payload: nil, ping: true)
        case "enqueue_torrent":
            guard let rawURL = message["url"] as? String,
                  DexoBridgeProtocol.validMagnet(rawURL) else {
                respond(context, ["ok": false, "error": "A valid v1 magnet link is required."])
                return
            }
            send(context, method: "POST", path: "/v1/jobs", token: config.token,
                 payload: ["type": "torrent", "url": rawURL, "dir": config.directory])
        case "enqueue", "enqueue_site":
            guard let rawURL = message["url"] as? String,
                  let (url, jobType) = DexoBridgeProtocol.validatedJobURL(rawURL, site: type == "enqueue_site") else {
                respond(context, ["ok": false, "error": "A supported URL without credentials is required."])
                return
            }
            let payload: [String: Any]
            if type == "enqueue_site" {
                payload = ["type": "site", "url": rawURL, "dir": config.directory, "playlist": false]
            } else {
                let name = safeFilename(for: url)
                let output = (config.directory as NSString).appendingPathComponent(name)
                payload = ["type": jobType, "url": rawURL, "output": output, "parts": jobType == "file" ? 4 : 1]
            }
            send(context, method: "POST", path: "/v1/jobs", token: config.token, payload: payload)
        case "status":
            guard let id = message["id"] as? String,
                  DexoBridgeProtocol.validJobID(id) else {
                respond(context, ["ok": false, "error": "Invalid job ID."])
                return
            }
            send(context, method: "GET", path: "/v1/jobs/\(id)", token: config.token,
                 payload: nil, expectedID: id)
        default:
            respond(context, ["ok": false, "error": "Unknown Dexo request."])
        }
    }

    private func loadConfig() -> (token: String, directory: String)? {
        guard let group = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: groupID),
              let data = try? Data(contentsOf: group.appendingPathComponent("service.json")),
              let config = try? JSONSerialization.jsonObject(with: data) as? [String: String],
              let token = config["token"], token.count == 64,
              let directory = config["downloadDirectory"], !directory.isEmpty else { return nil }
        return (token, directory)
    }

    private func safeFilename(for url: URL) -> String {
        let original = url.lastPathComponent.isEmpty ? "download" : url.lastPathComponent
        let forbidden = CharacterSet(charactersIn: "<>:\"/\\|?*").union(.controlCharacters)
        let cleaned = original.unicodeScalars.map { forbidden.contains($0) ? "_" : String($0) }.joined()
            .trimmingCharacters(in: CharacterSet(charactersIn: " ."))
        let base = cleaned.isEmpty ? "download" : String(cleaned.prefix(120))
        let ext = (base as NSString).pathExtension
        let stem = ext.isEmpty ? base : String(base.dropLast(ext.count + 1))
        let suffix = "-dexo-\(UUID().uuidString.prefix(8))"
        return ext.isEmpty ? "\(stem)\(suffix)" : "\(stem)\(suffix).\(ext)"
    }

    private func send(_ context: NSExtensionContext, method: String, path: String,
                      token: String, payload: [String: Any]?, expectedID: String? = nil,
                      ping: Bool = false) {
        var request = URLRequest(url: service.appendingPathComponent(path))
        request.httpMethod = method
        request.timeoutInterval = 10
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        if let payload {
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try? JSONSerialization.data(withJSONObject: payload)
        }
        URLSession.shared.dataTask(with: request) { data, response, error in
            if let error {
                self.respond(context, ["ok": false, "error": "Dexo service unavailable: \(error.localizedDescription)"])
                return
            }
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            let reply = ping ? DexoBridgeProtocol.pingReply(status: status) :
                DexoBridgeProtocol.reply(status: status, data: data,
                                         method: method, expectedID: expectedID)
            self.respond(context, reply)
        }.resume()
    }

    private func respond(_ context: NSExtensionContext, _ message: [String: Any]) {
        let item = NSExtensionItem()
        item.userInfo = [SFExtensionMessageKey: message]
        context.completeRequest(returningItems: [item], completionHandler: nil)
    }
}

enum DexoBridgeProtocol {
    static func validatedJobURL(_ source: String, site: Bool) -> (URL, String)? {
        guard let url = URL(string: source), let components = URLComponents(string: source),
              let host = url.host, !host.isEmpty,
              url.user == nil, url.password == nil,
              components.fragment == nil else { return nil }
        let scheme = url.scheme?.lowercased() ?? ""
        if scheme == "http" || scheme == "https" { return (url, site ? "site" : "file") }
        guard !site, ["ftp", "ftps", "ftpes"].contains(scheme),
              components.query == nil, !components.path.isEmpty, components.path != "/",
              !components.path.hasSuffix("/") else { return nil }
        return (url, scheme)
    }

    static func validMagnet(_ source: String) -> Bool {
        guard source.hasPrefix("magnet:?"),
              let parts = URLComponents(string: source),
              parts.scheme == "magnet" else { return false }
        for item in parts.queryItems ?? [] where item.name == "xt" {
            guard let value = item.value, value.lowercased().hasPrefix("urn:btih:") else { continue }
            let hash = String(value.dropFirst("urn:btih:".count))
            if hash.count == 40 && hash.utf8.allSatisfy({ ($0 >= 48 && $0 <= 57) || ($0 >= 65 && $0 <= 70) || ($0 >= 97 && $0 <= 102) }) {
                return true
            }
            if hash.count == 32 && hash.uppercased().utf8.allSatisfy({ ($0 >= 65 && $0 <= 90) || ($0 >= 50 && $0 <= 55) }) {
                return true
            }
        }
        return false
    }

    static func pingReply(status: Int) -> [String: Any] {
        if status == 401 || status == 403 {
            return ["ok": false, "error": "Dexo authorization expired. Open Dexo for Safari and choose Reconnect."]
        }
        if status == 200 { return ["ok": true] }
        return ["ok": false, "error": "Dexo service unavailable. Start dxo ui and retry."]
    }

    static func validJobID(_ id: String) -> Bool {
        id.count == 12 && id.utf8.allSatisfy { ($0 >= 48 && $0 <= 57) || ($0 >= 97 && $0 <= 102) }
    }

    static func reply(status: Int, data: Data?, method: String, expectedID: String?) -> [String: Any] {
        if status == 401 || status == 403 {
            return ["ok": false, "error": "Dexo authorization expired. Open Dexo for Safari and choose Reconnect."]
        }
        guard (200..<300).contains(status), let data, data.count <= 64 * 1024,
              let job = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let id = job["id"] as? String, validJobID(id),
              let state = job["state"] as? String else {
            return ["ok": false, "error": "Dexo could not \(method == "POST" ? "queue this URL" : "read this job")."]
        }
        let validStates: Set<String> = ["queued", "running", "paused", "completed", "failed", "canceled"]
        guard validStates.contains(state),
              (method != "POST" || state == "queued" || state == "running"),
              (expectedID == nil || expectedID == id) else {
            return ["ok": false, "error": "Dexo returned an invalid job confirmation."]
        }
        return ["ok": true, "job_id": id, "state": state]
    }
}
