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
