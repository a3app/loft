import Foundation

@main
struct HandshakeTests {
    static func main() throws {
        var h = Handshake()
        let ws = "wss dial: failed to WebSocket dial: expected handshake response status code 101 but got 403"
        assert(h.consume(ws) == ws)
        assert(h.failure(error: "", running: true, expired: true) == "WebSocket HTTP 403")
        let get = "loft dial get: get handshake: GET front: status 504:"
        assert(h.consume(get + " <html>") == get)
        for tag in ["<body>", "<h1>504</h1>", "</html>", "<!-- a padding to"] {
            assert(h.consume(tag) == nil)
        }
        assert(h.consume("dial tcp: i/o timeout") == "dial tcp: i/o timeout")
        assert(h.failure(error: "", running: true, expired: true) == "GET HTTP 504")
        assert(h.failure(error: "auth", running: true, expired: false) == "auth")
        assert(Handshake().failure(error: "", running: false, expired: false) == "front")
        assert(Handshake().failure(error: "", running: true, expired: true) == "front timeout")
        let slow = PendingHandshake(signal: DispatchSemaphore(value: 0), deadline: .now() + 3) { expired in
            assert(!expired)
        }
        let fast = PendingHandshake(signal: DispatchSemaphore(value: 0), deadline: .now() + 1) { expired in
            assert(!expired)
            slow.signal.signal()
        }
        let done = DispatchSemaphore(value: 0)
        let queue = DispatchQueue(label: "test.session")
        slow.waitAsync(on: queue) { expired in
            try! slow.finish(expired)
            done.signal()
        }
        fast.signal.signal()
        fast.waitAsync(on: queue) { expired in try! fast.finish(expired) }
        assert(done.wait(timeout: .now() + 2) == .success)
        print("Handshake tests passed")
    }
}
