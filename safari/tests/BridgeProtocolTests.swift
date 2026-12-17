import Foundation

@main
struct BridgeProtocolTests {
    static func main() {
        let id = "abcdef123456"
        precondition(DexoBridgeProtocol.validJobID(id))
        precondition(!DexoBridgeProtocol.validJobID("ABCDEF123456"))
        precondition(!DexoBridgeProtocol.validJobID("../../escape"))
        precondition(DexoBridgeProtocol.validMagnet("magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"))
        precondition(DexoBridgeProtocol.validMagnet("magnet:?xt=urn:btih:ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"))
        precondition(!DexoBridgeProtocol.validMagnet("magnet:?xt=urn:btih:bad"))
        precondition(!DexoBridgeProtocol.validMagnet("https://example.com/file"))
        precondition(!DexoBridgeProtocol.validMagnet("magnet:?dn=missing-hash"))
        precondition(DexoBridgeProtocol.validatedJobURL("https://example.com/file", site: false)?.1 == "file")
        precondition(DexoBridgeProtocol.validatedJobURL("https://example.com/watch?v=1", site: true)?.1 == "site")
        for scheme in ["ftp", "ftps", "ftpes"] {
            precondition(DexoBridgeProtocol.validatedJobURL("\(scheme)://example.com/archive.zip", site: false)?.1 == scheme)
            precondition(DexoBridgeProtocol.validatedJobURL("\(scheme)://example.com/archive.zip", site: true) == nil)
        }
        for bad in ["ftp://user:secret@example.com/a", "ftps://example.com/dir/",
                    "ftpes://example.com/a?q=1", "ftp://example.com/a#part"] {
            precondition(DexoBridgeProtocol.validatedJobURL(bad, site: false) == nil, "accepted \(bad)")
        }
        precondition(DexoBridgeProtocol.pingReply(status: 200)["ok"] as? Bool == true)
        precondition(DexoBridgeProtocol.pingReply(status: 401)["ok"] as? Bool == false)
        precondition((DexoBridgeProtocol.pingReply(status: 401)["error"] as? String)?.contains("Reconnect") == true)
        precondition(DexoBridgeProtocol.pingReply(status: 503)["ok"] as? Bool == false)

        func response(_ status: Int, _ body: String, _ method: String = "POST",
                      _ expectedID: String? = nil) -> [String: Any] {
            DexoBridgeProtocol.reply(status: status, data: Data(body.utf8),
                                     method: method, expectedID: expectedID)
        }

        let queued = response(201, "{\"id\":\"abcdef123456\",\"state\":\"queued\"}")
        precondition(queued["ok"] as? Bool == true && queued["job_id"] as? String == id)

        for body in ["{}", "{\"id\":\"bad\",\"state\":\"queued\"}",
                     "{\"id\":\"abcdef123456\",\"state\":\"completed\"}"] {
            precondition(response(201, body)["ok"] as? Bool == false,
                         "unconfirmed queue response was accepted: \(body)")
        }

        let running = response(200, "{\"id\":\"abcdef123456\",\"state\":\"running\"}",
                               "GET", id)
        precondition(running["ok"] as? Bool == true)
        precondition(response(200, "{\"id\":\"000000000000\",\"state\":\"running\"}",
                              "GET", id)["ok"] as? Bool == false)
        precondition(response(200, "{\"id\":\"abcdef123456\",\"state\":\"unknown\"}",
                              "GET", id)["ok"] as? Bool == false)

        let unauthorized = response(401, "{}")
        precondition(unauthorized["ok"] as? Bool == false)
        precondition((unauthorized["error"] as? String)?.contains("Reconnect") == true)
        precondition(DexoBridgeProtocol.reply(status: 200, data: Data(repeating: 32, count: 65 * 1024),
                                              method: "GET", expectedID: id)["ok"] as? Bool == false)
        print("Safari bridge protocol checks passed")
    }
}
