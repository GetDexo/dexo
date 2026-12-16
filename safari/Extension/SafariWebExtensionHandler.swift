import Foundation
import SafariServices

final class SafariWebExtensionHandler: NSObject, NSExtensionRequestHandling {
    private let groupID = "group.net.getdexo.safari"

    func beginRequest(with context: NSExtensionContext) {
        guard let item = context.inputItems.first as? NSExtensionItem,
              let userInfo = item.userInfo as? [String: Any],
              let message = userInfo[SFExtensionMessageKey] as? [String: Any],
              message["type"] as? String == "enqueue",
              let rawURL = message["url"] as? String,
              let url = URL(string: rawURL),
              ["http", "https"].contains(url.scheme?.lowercased() ?? ""),
              url.host != nil,
              url.user == nil,
              url.password == nil else {
            respond(context, ["ok": false, "error": "A plain HTTP or HTTPS URL is required."])
            return
        }

        guard let group = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: groupID),
              let data = try? Data(contentsOf: group.appendingPathComponent("service.json")),
              let config = try? JSONSerialization.jsonObject(with: data) as? [String: String],
              let token = config["token"], token.count == 64,
              let directory = config["downloadDirectory"], !directory.isEmpty else {
            respond(context, ["ok": false, "error": "Open Dexo for Safari once to connect it."])
            return
        }

        let original = url.lastPathComponent.isEmpty ? "download" : url.lastPathComponent
        let allowed = CharacterSet(charactersIn: "<>:\"/\\|?*").union(.controlCharacters)
        let cleaned = original.unicodeScalars.map { allowed.contains($0) ? "_" : String($0) }.joined()
            .trimmingCharacters(in: CharacterSet(charactersIn: " ."))
        let base = cleaned.isEmpty ? "download" : String(cleaned.prefix(120))
        let ext = (base as NSString).pathExtension
        let stem = ext.isEmpty ? base : String(base.dropLast(ext.count + 1))
        let suffix = "-dexo-\(UUID().uuidString.prefix(8))"
        let name = ext.isEmpty ? "\(stem)\(suffix)" : "\(stem)\(suffix).\(ext)"
        let output = (directory as NSString).appendingPathComponent(name)
        guard let endpoint = URL(string: "http://127.0.0.1:39009/v1/jobs") else {
            respond(context, ["ok": false, "error": "Dexo service address is invalid."])
            return
        }
        var request = URLRequest(url: endpoint)
        request.httpMethod = "POST"
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try? JSONSerialization.data(withJSONObject: ["url": rawURL, "output": output, "parts": 4])
        URLSession.shared.dataTask(with: request) { [weak self] data, response, error in
            guard let self else { return }
            if let error {
                self.respond(context, ["ok": false, "error": "Dexo service unavailable: \(error.localizedDescription)"])
                return
            }
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            guard (200..<300).contains(status), let data,
                  let job = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let id = job["id"] as? String else {
                self.respond(context, ["ok": false, "error": "Dexo could not queue this URL."])
                return
            }
            self.respond(context, ["ok": true, "job_id": id])
        }.resume()
    }

    private func respond(_ context: NSExtensionContext, _ message: [String: Any]) {
        let item = NSExtensionItem()
        item.userInfo = [SFExtensionMessageKey: message]
        context.completeRequest(returningItems: [item], completionHandler: nil)
    }
}
