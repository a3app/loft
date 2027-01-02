// Spawns bundled loft-front, parses STATUS lines, and owns the TUN unix-socket path.
// loft-front is a Go helper inside Loft.app. It opens one session to a loft
// node and serves it as a local SOCKS port (and a TUN network interface when
// enabled). It reports progress as STATUS lines on its output; this class
// starts it, reads those lines into properties and stops it.

import Foundation
import Darwin

/// Spawns bundled loft-front, parses STATUS lines, and owns the TUN unix-socket path.
final class FrontHelper {
    private var proc: Process?
    private let lock = NSLock()
    private(set) var overlayIP = ""
    private(set) var overlayGW = ""
    private(set) var overlayDNS = ""
    private(set) var overlayMTU = 0
    /// Managed CIDRs from STATUS `routes=` (lab LAN behind a member).
    private(set) var overlayRoutes: [String] = []
    /// Compact Status front map (`get=/static/v3/build,ws=/api/v1/sync,quic`).
    private(set) var overlayFronts = ""
    /// mask_pub from the session line, hex. Never logged.
    private(set) var overlayPBK = ""
    /// Live bulk front from STATUS `front=` (Supervise `o.Type`).
    private(set) var overlayFront = ""
    private(set) var tunLive = false
    private(set) var lastError = ""
    private(set) var lastStage = ""
    private(set) var tunSock = ""
    private(set) var bytesUp: Int64 = 0
    private(set) var bytesDown: Int64 = 0
    /// Last `socks5 host:port` (or `off`) from loft-front stderr.
    private var socksBind = ""
    /// Increments on each `socks5` line so a live rebind can wait for a fresh report.
    private var socksEpoch: UInt64 = 0
    var onLine: ((String) -> Void)?
    var onExit: ((Int32) -> Void)?
    private var stopping = false
    private var handshake = Handshake()
    private var waitSem: DispatchSemaphore?
    private var tunSem = DispatchSemaphore(value: 0)
    private var socksSem = DispatchSemaphore(value: 0)
    private var outRest = ""
    private var errRest = ""

    /// Darwin sockaddr_un.sun_path is 104 bytes including NUL. Import
    /// fingerprints make profile.id longer than that, so the tag is FNV-1a
    /// of the id and the socket lives in /tmp (NSTemporaryDirectory is ~50 B).
    static func tunSockPath(id: String) -> String {
        var h: UInt64 = 14_695_981_039_346_656_037
        for b in (id.isEmpty ? "x" : id).utf8 {
            h ^= UInt64(b)
            h &*= 1_099_511_628_211
        }
        return String(format: "/tmp/loft-tun-%d-%016llx.sock", getpid(), h)
    }

    /// SIGTERM leftover loft-front from this bundle. Leaves debug binaries (other paths) alone.
    /// Uses libproc so boot cannot stall on a full `ps` pipe (long argv of a live loft-front).
    static func reapOrphans() {
        guard let bin = binaryPath() else { return }
        let selfPid = getpid()
        var pids = [pid_t](repeating: 0, count: 4096)
        let nbytes = pids.withUnsafeMutableBufferPointer { buf -> Int32 in
            guard let base = buf.baseAddress else { return 0 }
            return proc_listpids(UInt32(PROC_ALL_PIDS), 0, base, Int32(buf.count * MemoryLayout<pid_t>.stride))
        }
        guard nbytes > 0 else { return }
        let n = min(Int(nbytes) / MemoryLayout<pid_t>.stride, pids.count)
        var pathBuf = [CChar](repeating: 0, count: 4 * 1024)
        var killed = 0
        for i in 0..<n {
            let pid = pids[i]
            if pid <= 1 || pid == selfPid { continue }
            let plen = pathBuf.withUnsafeMutableBufferPointer { buf -> Int32 in
                proc_pidpath(pid, buf.baseAddress, UInt32(buf.count))
            }
            if plen <= 0 { continue }
            if String(cString: pathBuf) == bin {
                kill(pid, SIGTERM)
                killed += 1
            }
        }
        if killed > 0 { Thread.sleep(forTimeInterval: 0.15) }
    }

    /// CLI `-path` for loft-front. GET keeps the profile path; other fronts omit a
    /// leftover GET cover so loft-front uses its per-kind default (`/api/v1/tunnel` for h2/h3/l3).
    static func cliPath(kind: String, path: String) -> String? {
        let k = kind.lowercased()
        if k == "sstp" || k == "vless" || k == "trojan" { return nil }
        let p = path.trimmingCharacters(in: .whitespacesAndNewlines)
        switch k {
        case "get", "auto":
            return p.isEmpty ? nil : p
        case "h2", "h3", "l3":
            if p.isEmpty { return nil }
            if p.hasPrefix("/static/") || p.hasSuffix(".js") { return nil }
            return p
        default:
            return nil
        }
    }

    /// Path to bundled `loft-front` next to the app executable.
    static func binaryPath() -> String? {
        var paths: [String] = []
        let bundle = Bundle.main.bundlePath
        paths.append((bundle as NSString).appendingPathComponent("Contents/MacOS/loft-front"))
        if let exe = Bundle.main.executablePath {
            paths.append((exe as NSString).deletingLastPathComponent + "/loft-front")
        }
        for p in paths where runnableFile(p) { return p }
        LoftLog.shared.add("front", "no loft-front tried=\(paths.joined(separator: ","))")
        return nil
    }

    /// True if `path` is a regular file we can hand to Process (x-bit optional).
    private static func runnableFile(_ path: String) -> Bool {
        var dir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: path, isDirectory: &dir), !dir.boolValue else {
            return false
        }
        return true
    }

    /// Launches loft-front for `profile`. `socksBind` is `host:port` or empty (off). `probe` skips TUN.
    func start(profile: LoftProfile, socksBind: String, probe: Bool = false, instanceFile: String = "") throws {
        let pending = try launch(profile: profile, socksBind: socksBind, probe: probe, instanceFile: instanceFile)
        do { try pending.finish(pending.wait()) } catch { stop(); throw error }
    }

    /// Launch and finish on the session queue. Only the semaphore wait runs
    /// elsewhere, so cancellation and route changes stay serialized.
    func launch(profile: LoftProfile, socksBind: String, probe: Bool = false,
                instanceFile: String) throws -> PendingHandshake {
        stop()
        lock.lock()
        handshake = Handshake()
        stopping = false
        outRest = ""
        errRest = ""
        lock.unlock()
        guard let bin = FrontHelper.binaryPath() else {
            throw NSError(domain: "loft", code: 20, userInfo: [NSLocalizedDescriptionKey: "no loft-front"])
        }
        let kind = profile.kind.isEmpty ? "auto" : profile.kind
        let types = profile.isSSTP || profile.isVLESS || profile.isTrojan ? kind : profile.spawnType()
        let hello = profile.isSSTP || profile.isVLESS || profile.isTrojan ? "" : profile.helloFrontsCSV()
        let pathKind = types == "get" || types.contains(",") ? "get" : kind
        let path = FrontHelper.cliPath(kind: pathKind, path: profile.path)
        let socks = socksBind
        _ = Priv.physicalGateway()
        let iff = Priv.cachedIface()
        let ifLog = iff.isEmpty ? "auto" : "auto \(iff)"
        if profile.isSSTP {
            LoftLog.shared.add("front", "spawn sstp \(profile.url) user=\(profile.user) socks=\(socks.isEmpty ? "off" : socks) tun=\(profile.tun ? 1 : 0) if=\(ifLog)")
        } else if profile.isVLESS {
            LoftLog.shared.add("front", "spawn vless \(profile.url) socks=\(socks.isEmpty ? "off" : socks) tun=\(profile.tun ? 1 : 0) if=\(ifLog)")
        } else if profile.isTrojan {
            LoftLog.shared.add("front", "spawn trojan \(profile.url) socks=\(socks.isEmpty ? "off" : socks) tun=\(profile.tun ? 1 : 0) if=\(ifLog)")
        } else {
            let frontsLog = hello.isEmpty ? "" : " fronts=\(hello)"
            let edgeLog = profile.edge.trimmingCharacters(in: .whitespacesAndNewlines)
            let edgePart = edgeLog.isEmpty ? "" : " edge=\(edgeLog)"
            LoftLog.shared.add("front", "spawn \(types)\(frontsLog) \(profile.url)\(edgePart) path=\(path ?? "") socks=\(socks.isEmpty ? "off" : socks) tun=\(profile.tun ? 1 : 0) mux=\(profile.mux ? 1 : 0) if=\(ifLog)")
        }
        let p = Process()
        var args = [
            "-token", profile.token,
            "-url", profile.url,
            "-type", types,
            "-socks", socks.isEmpty ? "off" : socks,
        ]
        if !hello.isEmpty {
            args += ["-fronts", hello]
        }
        if let path = path, !path.isEmpty {
            args += ["-path", path]
        }
        let ws = profile.wsPath.trimmingCharacters(in: .whitespacesAndNewlines)
        if !ws.isEmpty { args += ["-ws-path", ws] }
        let h2 = profile.h2Path.trimmingCharacters(in: .whitespacesAndNewlines)
        if !h2.isEmpty { args += ["-h2-path", h2] }
        let h3 = profile.h3Path.trimmingCharacters(in: .whitespacesAndNewlines)
        if !h3.isEmpty { args += ["-h3-path", h3] }
        if !profile.mux || kind.lowercased() == "l3" { args.append("-mux=0") }
        if profile.isSSTP, !profile.user.isEmpty {
            args += ["-user", profile.user]
        }
        if profile.isSSTP || profile.isVLESS || profile.isTrojan {
            if !profile.tlsCheck { args.append("-insecure") }
            let sni = profile.sni.trimmingCharacters(in: .whitespacesAndNewlines)
            if !sni.isEmpty { args += ["-sni", sni] }
        }
        if profile.isSSTP {
            if profile.papCHAP { args.append("-pap") }
            let dns = LoftProfile.normalizeDNS(profile.dns)
            if !dns.isEmpty { args += ["-dns", dns] }
            if profile.dnsReplace { args.append("-dns-replace") }
        }
        let edge = profile.edge.trimmingCharacters(in: .whitespacesAndNewlines)
        if !edge.isEmpty { args += ["-edge", edge] }
        let inner = profile.inner.trimmingCharacters(in: .whitespacesAndNewlines)
        if !inner.isEmpty, !profile.isSSTP, !profile.isVLESS, !profile.isTrojan {
            args += ["-inner", inner]
        }
        let cdn = profile.cdn.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cdn.isEmpty {
            args += ["-cdn", cdn]
        } else if edge.isEmpty, profile.kind == "get", let host = URL(string: profile.url)?.host, host.contains("cdn.") {
            // Legacy links whose url is the CDN host. Do not infer this from -edge.
            args += ["-cdn", "yandex"]
        }
        let pbk = profile.maskPub.trimmingCharacters(in: .whitespacesAndNewlines)
        if !pbk.isEmpty { args += ["-pbk", pbk] }
        if !instanceFile.isEmpty {
            let dir = (instanceFile as NSString).deletingLastPathComponent
            try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
            let inst = profile.instanceID.trimmingCharacters(in: .whitespacesAndNewlines)
            if !inst.isEmpty {
                try? (inst + "\n").write(toFile: instanceFile, atomically: true, encoding: .utf8)
            }
            args += ["-instance-file", instanceFile]
        }
        tunSock = ""
        if profile.tun && !probe {
            tunSock = Self.tunSockPath(id: profile.id)
            try? FileManager.default.removeItem(atPath: tunSock)
            args += ["-tun-sock", tunSock]
        }
        if probe { args.append("-probe") }
        p.arguments = args
        let out = Pipe()
        let err = Pipe()
        p.standardOutput = out
        p.standardError = err
        p.standardInput = Pipe()
        overlayIP = ""
        overlayGW = ""
        overlayDNS = ""
        overlayMTU = 0
        overlayRoutes = []
        overlayFronts = ""
        overlayFront = ""
        overlayPBK = ""
        tunLive = false
        lastError = ""
        lastStage = ""
        bytesUp = 0
        bytesDown = 0
        self.socksBind = ""
        self.socksEpoch = 0
        let sem = DispatchSemaphore(value: 0)
        lock.lock(); waitSem = sem; lock.unlock()
        out.fileHandleForReading.readabilityHandler = { [weak self] h in
            self?.eat(h, err: false, sem: sem)
        }
        err.fileHandleForReading.readabilityHandler = { [weak self] h in
            self?.eat(h, err: true, sem: sem)
        }
        p.terminationHandler = { [weak self] proc in
            out.fileHandleForReading.readabilityHandler = nil
            err.fileHandleForReading.readabilityHandler = nil
            self?.flush(err: false)
            self?.flush(err: true)
            let code = proc.terminationStatus
            guard let helper = self else { sem.signal(); return }
            helper.lock.lock()
            let stop = helper.stopping
            let starting = helper.waitSem === sem
            if code != 0 && helper.lastError.isEmpty {
                helper.lastError = starting && !helper.handshake.reply.isEmpty ? helper.handshake.reply : "front \(code)"
            }
            helper.lock.unlock()
            LoftLog.shared.add("front", stop ? "stop \(code)" : "exit \(code)")
            if !stop && !starting {
                helper.onExit?(code)
            }
            sem.signal()
        }
        do { try p.start(at: bin) } catch {
            lock.lock(); waitSem = nil; lock.unlock()
            throw error
        }
        lock.lock()
        proc = p
        let stopNow = stopping
        lock.unlock()
        if stopNow {
            if p.processIdentifier > 0 { kill(p.processIdentifier, SIGKILL) }
            lock.lock(); waitSem = nil; lock.unlock()
            throw NSError(domain: "loft", code: 24, userInfo: [NSLocalizedDescriptionKey: "cancelled"])
        }
        return PendingHandshake(signal: sem, deadline: .now() + 25) { expired in
            self.lock.lock()
            let cancelled = self.stopping || self.proc !== p || self.waitSem !== sem
            if self.waitSem === sem { self.waitSem = nil }
            let ready = !self.overlayIP.isEmpty
            let error = self.lastError
            let diagnostics = self.handshake
            self.lock.unlock()
            if cancelled {
                throw NSError(domain: "loft", code: 24, userInfo: [NSLocalizedDescriptionKey: "cancelled"])
            }
            let running = p.isRunning
            if ready && error.isEmpty && (running || probe) { return }
            let reason = diagnostics.failure(error: error, running: running, expired: expired) ?? "front"
            if expired && running && error.isEmpty && !ready {
                LoftLog.shared.add("front", "timeout 25s")
            }
            throw NSError(domain: "loft", code: running ? 23 : 22, userInfo: [NSLocalizedDescriptionKey: reason])
        }
    }

    /// Kills loft-front immediately so a blocked GET handshake cannot hold Cancel.
    func interrupt() {
        lock.lock()
        stopping = true
        let p = proc
        let sem = waitSem
        lock.unlock()
        sem?.signal()
        tunSem.signal()
        socksSem.signal()
        if let p = p {
            let pid = p.processIdentifier
            LoftLog.shared.add("front", "interrupt pid=\(pid) running=\(p.isRunning ? 1 : 0)")
            if pid > 0 { kill(pid, SIGKILL) }
        } else {
            LoftLog.shared.add("front", "interrupt no-proc")
        }
    }

    /// Terminates loft-front (SIGKILL after 1.5s) and removes the TUN socket.
    func stop() {
        lock.lock()
        stopping = true
        let p = proc
        proc = nil
        let pending = waitSem
        waitSem = nil
        lock.unlock()
        pending?.signal()
        tunSem.signal()
        socksSem.signal()
        if let p = p, p.isRunning {
            let gone = DispatchSemaphore(value: 0)
            let prev = p.terminationHandler
            p.terminationHandler = { proc in
                prev?(proc)
                gone.signal()
            }
            p.terminate()
            if p.isRunning, gone.wait(timeout: .now() + 1.5) == .timedOut {
                if p.processIdentifier > 0 { kill(p.processIdentifier, SIGKILL) }
                _ = gone.wait(timeout: .now() + 0.4)
            }
        }
        if !tunSock.isEmpty {
            try? FileManager.default.removeItem(atPath: tunSock)
            tunSock = ""
        }
    }

    /// Blocks until loft-front reports `tun up`, or `seconds` elapse.
    func waitTun(seconds: TimeInterval) {
        let deadline = Date().addingTimeInterval(seconds)
        while !tunLive {
            lock.lock(); let stop = stopping; lock.unlock()
            if stop { return }
            let left = deadline.timeIntervalSinceNow
            if left <= 0 { return }
            _ = tunSem.wait(timeout: .now() + left)
        }
    }

    /// Blocks until a `socks5` STATUS newer than `gen` arrives, or `seconds` elapse.
    func waitSocks(after gen: UInt64, seconds: TimeInterval) {
        let deadline = Date().addingTimeInterval(seconds)
        while socksGen() == gen {
            lock.lock(); let stop = stopping; lock.unlock()
            if stop { return }
            let left = deadline.timeIntervalSinceNow
            if left <= 0 { return }
            _ = socksSem.wait(timeout: .now() + left)
        }
    }

    /// Reads available pipe data and splits complete lines into `ingest`.
    private func eat(_ h: FileHandle, err: Bool, sem: DispatchSemaphore) {
        let data = h.availableData
        if data.isEmpty { return }
        let s = String(data: data, encoding: .utf8) ?? String(data: data, encoding: .isoLatin1) ?? ""
        if s.isEmpty { return }

        lock.lock()
        if err { errRest += s } else { outRest += s }
        let blob = err ? errRest : outRest
        var parts = blob.components(separatedBy: "\n")
        let rest = parts.popLast() ?? ""
        if err { errRest = rest } else { outRest = rest }
        lock.unlock()
        for raw in parts {
            let line = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            if line.isEmpty { continue }
            ingest(line, err: err, sem: sem)
        }
    }

    /// Ingests a leftover partial line when a pipe closes.
    private func flush(err: Bool) {
        lock.lock()
        let rest = (err ? errRest : outRest).trimmingCharacters(in: .whitespacesAndNewlines)
        if err { errRest = "" } else { outRest = "" }
        lock.unlock()
        if rest.isEmpty { return }
        ingest(rest, err: err, sem: nil)
    }

    /// Pulls `pbk=<64 hex>` off a session line before it hits the log.
    private func peelPBK(_ line: String) -> String {
        guard let r = line.range(of: #"pbk=[0-9a-fA-F]{64}"#, options: .regularExpression) else { return line }
        let hex = String(line[r]).dropFirst(4).lowercased()
        if hex.count == 64, overlayPBK.isEmpty, hex.allSatisfy(\.isHexDigit) {
            overlayPBK = String(hex)
        }
        var s = line
        s.replaceSubrange(r, with: "pbk=-")
        return s
    }

    /// Logs a loft-front line, updates STATUS fields, and signals handshake waiters.
    private func ingest(_ raw: String, err: Bool, sem: DispatchSemaphore?) {
        var line = peelPBK(raw)
        if err {
            lock.lock()
            let filtered = handshake.consume(line)
            lock.unlock()
            guard let clean = filtered else { return }
            line = clean
            fputs(line + "\n", stderr)
        }
        if line.hasPrefix("tun up") || line.hasPrefix("tun fd ") {
            tunLive = true
            tunSem.signal()
        }
        let low = line.lowercased()
        if low.hasPrefix("socks5 ") {
            let rest = String(line.dropFirst(7)).trimmingCharacters(in: .whitespacesAndNewlines)
            lock.lock()
            socksBind = rest
            socksEpoch += 1
            lock.unlock()
            socksSem.signal()
        }
        if !err && line.hasPrefix("STATUS ") {
            let first = overlayIP.isEmpty
            handle(line, sem: sem)
            onLine?(line)
            if first || line.contains("state=error") || line.contains("state=connecting") {
                LoftLog.shared.add("front", line)
            }
            return
        }
        LoftLog.shared.add("front", line)
        onLine?(line)
    }

    /// Parses a `STATUS ` line into overlay IP, TUN, and error fields.
    private func handle(_ line: String, sem: DispatchSemaphore?) {
        guard line.hasPrefix("STATUS ") else { return }
        let st = FrontExplain.parseStatus(line)
        lock.lock()
        if !st.dns.isEmpty { overlayDNS = st.dns }
        if st.mtu > 0 { overlayMTU = st.mtu }
        if let n = st.up { bytesUp = n }
        if let n = st.down { bytesDown = n }
        if !st.ip.isEmpty { overlayIP = st.ip }
        if !st.gw.isEmpty { overlayGW = st.gw }
        if st.state == "on" {
            overlayRoutes = st.routes
            if !st.fronts.isEmpty { overlayFronts = st.fronts }
            if !st.front.isEmpty { overlayFront = st.front }
        }
        if st.tun == "1" { tunLive = true }
        if st.state == "connecting" { lastStage = st.msg }
        if st.state == "error" { lastError = st.msg.isEmpty ? "front" : FrontExplain.display(st.msg) }
        if st.state == "on", !st.ip.isEmpty { lastError = "" }
        let gotIP = !overlayIP.isEmpty
        let gotErr = !lastError.isEmpty
        let gotTun = tunLive
        lock.unlock()
        if gotTun { tunSem.signal() }
        if gotIP || gotErr { sem?.signal() }
    }

    /// Latest (up, down) byte counters from STATUS.
    func traffic() -> (Int64, Int64) {
        lock.lock()
        defer { lock.unlock() }
        return (bytesUp, bytesDown)
    }

    /// Current loft-front SOCKS bind (`host:port` or `off`).
    func socksListen() -> String {
        lock.lock()
        defer { lock.unlock() }
        return socksBind
    }

    /// Count of `socks5` reports from loft-front. Bumps on each rebind.
    func socksGen() -> UInt64 {
        lock.lock()
        defer { lock.unlock() }
        return socksEpoch
    }

    /// Writes one control line to loft-front stdin (`socks host:port` / `socks off`).
    func send(_ line: String) {
        lock.lock()
        let p = proc
        lock.unlock()
        guard let pipe = p?.standardInput as? Pipe else { return }
        var s = line
        if !s.hasSuffix("\n") { s.append("\n") }
        guard let d = s.data(using: .utf8) else { return }
        pipe.fileHandleForWriting.write(d)
    }
}

/// Parses loft-front STATUS lines and maps errors to L10n strings.
enum FrontExplain {
    /// Fields from a `STATUS state=… ip=…` line.
    struct Status {
        var state = ""
        var ip = ""
        var gw = ""
        var tun = ""
        var dns = ""
        var mtu = 0
        var msg = ""
        var up: Int64?
        var down: Int64?
        var routes: [String] = []
        var fronts = ""
        /// Live bulk front (`get` / `ws` / `h2` / `quic` / `h3` / `l3`).
        var front = ""
        /// `-1` omitted, `0` mux down, `1` mux live.
        var mux = -1
    }

    /// `msg` is the remainder after `msg=`, so handshake errors keep their spaces.
    static func parseStatus(_ line: String) -> Status {
        var st = Status()
        var body = line
        if body.hasPrefix("STATUS ") { body = String(body.dropFirst(7)) }
        var head = body
        if let r = body.range(of: "msg=") {
            let atStart = r.lowerBound == body.startIndex
            let spaced = !atStart && body[body.index(before: r.lowerBound)] == " "
            if atStart || spaced {
                st.msg = String(body[r.upperBound...])
                head = String(body[..<r.lowerBound])
            }
        }
        for part in head.split(separator: " ") {
            let kv = part.split(separator: "=", maxSplits: 1)
            if kv.count != 2 { continue }
            let k = String(kv[0])
            let v = String(kv[1])
            switch k {
            case "state": st.state = v
            case "ip": st.ip = v
            case "gw": st.gw = v
            case "dns": st.dns = v
            case "tun": st.tun = v
            case "mux": st.mux = Int(v) ?? -1
            case "mtu": st.mtu = Int(v) ?? 0
            case "up": st.up = Int64(v)
            case "down": st.down = Int64(v)
            case "routes":
                st.routes = v.split(separator: ",").map { String($0) }.filter { !$0.isEmpty }
            case "fronts":
                st.fronts = v
            case "front":
                st.front = v
            default: break
            }
        }
        return st
    }

    /// Origin forgot GET sid, or mux already closed: drop 0/1 while loft-front still runs.
    static func isMuxDown(_ line: String) -> Bool {
        if line.hasPrefix("STATUS ") {
            return parseStatus(line).mux == 0
        }
        let low = line.lowercased()
        if low.contains("sid lost") { return true }
        if low.contains("mux: closed") || low.contains("mux:closed") { return true }
        if low.contains("get front") && low.contains("status 404") && !low.contains("retry") {
            return true
        }
        return false
    }

    /// Supervise finished a fresh handshake; 0/1 can go back on the live tun.
    static func isMuxUp(_ line: String) -> Bool {
        if line.hasPrefix("STATUS ") {
            return parseStatus(line).mux == 1
        }
        let t = line.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return t.hasPrefix("resume ")
    }

    /// Connecting-stage token for the spark ticker, or nil.
    static func stageToken(from line: String) -> String? {
        if line.hasPrefix("STATUS ") {
            let st = parseStatus(line)
            if st.state == "connecting", !st.msg.isEmpty { return st.msg }
            return nil
        }
        let low = line.lowercased()
        if low.hasPrefix("socks5 ") { return "socks" }
        if low.hasPrefix("tun up") { return "tun" }
        if low.hasPrefix("front get:") { return "get" }
        if low.hasPrefix("front ws:") { return "ws" }
        if low.hasPrefix("front h2:") { return "h2" }
        if low.hasPrefix("front h3:") { return "h3" }
        if low.hasPrefix("front quic:") { return "quic" }
        if low.hasPrefix("front l3:") { return "l3" }
        return nil
    }

    /// Localized or short label for a stage token.
    static func stageLabel(_ token: String) -> String {
        switch token.lowercased() {
        case "spawn", "front": return L10n.t("st_front")
        case "get": return "GET"
        case "ws": return "WebSocket"
        case "h2": return "H2"
        case "h3": return "H3"
        case "quic": return "QUIC"
        case "l3": return "L3"
        case "tls": return "TLS"
        case "sstp": return "SSTP"
        case "loft-vless": return "Loft · VLESS"
        case "loft-trojan": return "Loft · Trojan"
        case "loft-ss": return "Loft · Shadowsocks"
        case "vless": return "VLESS"
        case "trojan": return "Trojan"
        case "reality": return "REALITY"
        case "xhttp": return "XHTTP"
        case "tcp": return "TCP"
        case "http": return "HTTP"
        case "ppp": return "PPP"
        case "ack": return "SSTP"
        case "handshake": return L10n.t("st_handshake")
        case "overlay": return "overlay"
        case "socks", "socks5": return "SOCKS5"
        case "tun": return "TUN"
        case "mtu": return "MTU"
        default: return token
        }
    }

    /// Short caption for spark and the error state. Journal uses `journal`.
    static func display(_ line: String) -> String {
        var s = line
        // STATUS lines: progress and "on" become short captions; an error keeps its
        // message for the matching below.
        if s.hasPrefix("STATUS ") {
            let st = parseStatus(s)
            if st.state == "connecting" {
                if st.msg.isEmpty { return L10n.t("connecting") }
                return L10n.t("connecting") + " · " + stageLabel(st.msg)
            }
            if st.state == "error" {
                s = st.msg.isEmpty ? "front" : st.msg
            } else if st.state == "on" {
                return st.ip.isEmpty ? "overlay" : "overlay \(st.ip)"
            }
        }
        let low = s.lowercased()
        if let status = Handshake.httpReply(s) { return status }
        if isHTTP2Mask(s, low: low) {
            return L10n.t("err_h2_mask")
        }
        // Server spoke loft: auth and node codes first.
        if low.contains("auth_limit") { return L10n.t("err_auth_limit") }
        if low.contains("auth_already_online") { return L10n.t("err_auth_online") }
        if low.contains("auth_bad_key") || low.contains("auth_revoked") { return L10n.t("err_auth_key") }
        if low.contains("auth_not_authorized") { return L10n.t("err_auth_denied") }
        if low.contains("auth_expired") { return L10n.t("err_auth_expired") }
        if low.contains("get handshake") && low.contains("404") { return L10n.t("err_auth_key") }
        if low.contains("header too large") || low.contains("status 413") { return L10n.t("err_get_413") }
        if low.contains("method not allowed") || low.contains("status 405") { return L10n.t("err_get_405") }
        if low.contains("requires mux") { return L10n.t("err_need_mux") }
        if low.contains("net_disabled") { return L10n.t("err_net_off") }
        if low.contains("ip_pool") { return L10n.t("err_ip_pool") }
        if low.contains("policy_drop") { return L10n.t("err_policy") }
        if low.contains("echo timeout") { return L10n.t("err_stale") }
        // The node could not be reached: say why (no network, no reply, refused, DNS...).
        if isTransportFail(low) || (low.contains("get handshake") && !low.contains("empty session") && !low.contains("status")) {
            if !LocalNet.hasUplink() { return L10n.t("err_no_net") }
            if isNoReply(low) || low.contains("get handshake") { return L10n.t("err_no_reply") }
            if low.contains("connection refused") { return L10n.t("err_refused") }
            if low.contains("connection reset") { return L10n.t("err_reset") }
            if low.contains("no such host") || low.contains("nodename nor servname") {
                return L10n.t("err_dns")
            }
            if low.contains("network is unreachable") || low.contains("no route") {
                return L10n.t("err_unreach")
            }
            return L10n.t("err_no_reply")
        }
        // GET transport handshake problems.
        if low.contains("get handshake") {
            if low.contains("empty session") { return L10n.t("err_get_empty") }
            if low.contains("status") { return L10n.t("err_get_status") }
            return L10n.t("err_get_hs")
        }
        // VLESS, Trojan and SSTP errors.
        if low.contains("reality: dest") || low.contains("reality dest") || low.contains("vless reality") {
            return L10n.t("err_reality")
        }
        if low.contains("vless uuid") { return L10n.t("err_vless_uuid") }
        if low.contains("vless transport") { return L10n.t("err_vless_transport") }
        if low.hasPrefix("vless:") || low.hasPrefix("vless ") { return L10n.t("err_vless") }
        if low.contains("trojan password") { return L10n.t("err_trojan_password") }
        if low.contains("trojan transport") { return L10n.t("err_trojan_transport") }
        if low.hasPrefix("trojan:") || low.hasPrefix("trojan ") { return L10n.t("err_trojan") }
        if low.contains("chap failure") || low.contains("chap authenticator") || low.contains("pap rejected") {
            return L10n.t("err_sstp_chap")
        }
        if low.contains("sstp http") { return L10n.t("err_sstp_http") }
        if low.hasPrefix("sstp up") || low.hasPrefix("sstp: ") {
            return s
        }
        if low.hasPrefix("sstp ") {
            let rest = String(s.dropFirst(5)).trimmingCharacters(in: .whitespaces)
            switch rest.lowercased() {
            case "tls", "http", "ack", "ppp", "sstp":
                return rest
            default:
                break
            }
            if !LocalNet.hasUplink() { return L10n.t("err_no_net") }
            if rest.isEmpty { return L10n.t("err_sstp") }
            return rest
        }
        // loft-front's own failures and exit codes; anything unknown is shown as is.
        if low.contains("wss dial") { return L10n.t("err_ws") }
        if low.contains("front closed") { return L10n.t("err_front_closed") }
        if low.contains("no loft-front") { return L10n.t("err_no_front") }
        if low.hasPrefix("socks ") {
            let rest = String(s.dropFirst(6)).trimmingCharacters(in: .whitespaces)
            return rest.isEmpty ? L10n.t("err_socks") : L10n.t("err_socks") + " " + rest
        }
        if low.hasPrefix("front ") {
            let rest = String(s.dropFirst(6)).trimmingCharacters(in: .whitespaces)
            if !rest.isEmpty && rest.unicodeScalars.allSatisfy({ CharacterSet.decimalDigits.contains($0) }) {
                return L10n.t("err_front_exit") + " (\(rest))"
            }
        }
        if low == "front" { return L10n.t("err_front") }
        if low == "get" { return L10n.t("err_get_hs") }
        if low == "ws" { return L10n.t("err_ws") }
        if low == "eof" || low.hasSuffix(" eof") { return L10n.t("err_eof") }
        return s
    }

    /// UI-language journal line. loft-front stderr stays English in LoftLog.
    static func journal(_ line: String) -> String {
        let s = line.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { return s }
        if s.hasPrefix("STATUS ") { return display(s) }
        let low = s.lowercased()
        if low.hasPrefix("get front ") { return journalGET(String(s.dropFirst(10))) }
        if low.hasPrefix("tun udp ") {
            let m = kv(s)
            if let d = m["dest"], let src = m["src"], let n = m["n"] {
                return String(format: L10n.t("log.tun_udp"), d, src, n)
            }
        }
        if low.hasPrefix("tun dns ") {
            let m = kv(s)
            if let d = m["dest"], let n = m["n"] {
                return String(format: L10n.t("log.tun_dns"), d, n)
            }
        }
        if low.hasPrefix("tun icmp dest=") {
            let m = kv(s)
            if let d = m["dest"], let src = m["src"] {
                return String(format: L10n.t("log.tun_icmp"), d, src)
            }
        }
        if low.hasPrefix("tun up ") {
            return String(format: L10n.t("log.tun_up"), String(s.dropFirst(7)))
        }
        if low.hasPrefix("error ") {
            return L10n.t("conn.err") + " · " + display(String(s.dropFirst(6)))
        }
        return display(s)
    }

    /// `get front reset seq=N …` and the other worker lines.
    private static func journalGET(_ rest: String) -> String {
        let low = rest.lowercased()
        if let (seq, err) = after(rest, "reset seq=") {
            return String(format: L10n.t("log.get_seq"), seq, display(err))
        }
        if let (seq, _) = after(rest, "404 seq=") {
            return String(format: L10n.t("log.get_seq"), seq, "404")
        }
        if let (seq, err) = after(rest, "hold seq=") {
            return String(format: L10n.t("log.get_hold"), seq, display(err))
        }
        if let (seq, err) = after(rest, "give up seq=") {
            return String(format: L10n.t("log.get_seq"), seq, display(err))
        }
        if low.hasPrefix("sid lost seq=") {
            let seq = String(rest.dropFirst("sid lost seq=".count))
            return String(format: L10n.t("log.get_seq"), seq, L10n.t("log.sid_lost"))
        }
        if low.hasPrefix("413 ") {
            let m = kv(rest)
            if let seq = m["seq"], let b = m["budget"] {
                return String(format: L10n.t("log.get_413"), seq, b)
            }
        }
        if low.hasPrefix("tune ") {
            return String(format: L10n.t("log.get_tune"), String(rest.dropFirst(5)))
        }
        return String(format: L10n.t("log.get_tune"), display(rest))
    }

    /// First token after `prefix`, remainder is the Go error.
    private static func after(_ s: String, _ prefix: String) -> (String, String)? {
        guard s.count >= prefix.count else { return nil }
        let head = s.prefix(prefix.count)
        guard String(head).lowercased() == prefix.lowercased() else { return nil }
        let tail = String(s.dropFirst(prefix.count)).trimmingCharacters(in: .whitespaces)
        guard !tail.isEmpty else { return nil }
        if let sp = tail.firstIndex(of: " ") {
            return (String(tail[..<sp]), String(tail[tail.index(after: sp)...]))
        }
        return (tail, "")
    }

    /// Space-separated `k=v` tokens.
    private static func kv(_ s: String) -> [String: String] {
        var m: [String: String] = [:]
        for p in s.split(separator: " ") {
            let pair = p.split(separator: "=", maxSplits: 1)
            if pair.count == 2 { m[String(pair[0])] = String(pair[1]) }
        }
        return m
    }

    /// True when the line is only “front exited / did not start”, with no STATUS reason.
    static func isGenericExit(_ s: String) -> Bool {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty { return true }
        if t == "front" { return true }
        let low = t.lowercased()
        if low.hasPrefix("front ") {
            let rest = low.dropFirst(6)
            if !rest.isEmpty && rest.unicodeScalars.allSatisfy({ CharacterSet.decimalDigits.contains($0) }) {
                return true
            }
        }
        let exit = L10n.t("err_front_exit")
        if t == exit || t.hasPrefix(exit + " ") || t.hasPrefix(exit + " (") { return true }
        if t == L10n.t("err_front") { return true }
        return false
    }

    /// Prefers the STATUS error loft-front already printed; exit code is the fallback.
    static func exitMessage(lastError: String, code: Int32) -> String {
        let t = lastError.trimmingCharacters(in: .whitespacesAndNewlines)
        if !t.isEmpty, !isGenericExit(t) {
            return t
        }
        return display(t.isEmpty ? "front \(code)" : t)
    }

    /// True when the address is an HTTP/2 GET mask, not WebSocket.
    private static func isHTTP2Mask(_ line: String, low: String) -> Bool {
        if low.contains("malformed http") { return true }
        let range = line.range(of: "\\\\x00\\\\x00\\\\x[0-9a-fA-F]{1,2}\\\\x04", options: .regularExpression)
        return range != nil
    }

    /// Timeout / deadline: the front never answered.
    private static func isNoReply(_ low: String) -> Bool {
        low.contains("i/o timeout")
            || low.contains("timed out")
            || low.contains("timeout")
            || low.contains("deadline exceeded")
            || low.contains("no response")
    }

    /// Dial/DNS/route failures, including those wrapped as `get handshake: …`.
    private static func isTransportFail(_ low: String) -> Bool {
        isNoReply(low)
            || low.contains("connection refused")
            || low.contains("connection reset")
            || low.contains("network is unreachable")
            || low.contains("no route to host")
            || low.contains("network is down")
            || low.contains("no such host")
            || low.contains("nodename nor servname")
            || low.contains("host is down")
            || low.contains("broken pipe")
            || low.contains("connection failed")
    }
}

/// Non-loopback IPv4/IPv6 on the Mac, ignoring loft utun and link-local.
enum LocalNet {
    /// True if some interface besides 127.0.0.1 / utun / link-local is up.
    static func hasUplink() -> Bool {
        var ifaddr: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&ifaddr) == 0 else { return true }
        defer { freeifaddrs(ifaddr) }
        var ptr = ifaddr
        while let p = ptr {
            ptr = p.pointee.ifa_next
            // Skip interfaces that are down, loopback, tunnels (utun, gif, stf) and
            // Apple peer-to-peer links (awdl, llw); they do not reach the internet.
            let flags = Int32(p.pointee.ifa_flags)
            if flags & IFF_UP == 0 { continue }
            if flags & IFF_LOOPBACK != 0 { continue }
            let name = String(cString: p.pointee.ifa_name)
            if name.hasPrefix("utun") || name.hasPrefix("awdl") || name.hasPrefix("llw")
                || name.hasPrefix("gif") || name.hasPrefix("stf") { continue }
            guard let sa = p.pointee.ifa_addr else { continue }
            switch Int32(sa.pointee.sa_family) {
            // IPv4 counts unless it is loopback or self-assigned (169.254.x.x).
            case AF_INET:
                let ip = sa.withMemoryRebound(to: sockaddr_in.self, capacity: 1) { $0.pointee.sin_addr.s_addr }
                let a = Int(ip & 0xff)
                let b = Int((ip >> 8) & 0xff)
                if a == 127 || (a == 169 && b == 254) { continue }
                return true
            // IPv6 counts unless it is link-local, multicast, unspecified or loopback.
            case AF_INET6:
                let addr = sa.withMemoryRebound(to: sockaddr_in6.self, capacity: 1) { $0.pointee.sin6_addr }
                let t = addr.__u6_addr.__u6_addr8
                if t.0 == 0xfe && (t.1 & 0xc0) == 0x80 { continue }
                if t.0 == 0xff { continue }
                let zero = t.0 == 0 && t.1 == 0 && t.2 == 0 && t.3 == 0
                    && t.4 == 0 && t.5 == 0 && t.6 == 0 && t.7 == 0
                    && t.8 == 0 && t.9 == 0 && t.10 == 0 && t.11 == 0
                    && t.12 == 0 && t.13 == 0 && t.14 == 0 && t.15 == 0
                if zero { continue }
                if t.15 == 1 && t.0 == 0 && t.1 == 0 && t.2 == 0 && t.3 == 0
                    && t.4 == 0 && t.5 == 0 && t.6 == 0 && t.7 == 0
                    && t.8 == 0 && t.9 == 0 && t.10 == 0 && t.11 == 0
                    && t.12 == 0 && t.13 == 0 && t.14 == 0 { continue }
                return true
            default:
                break
            }
        }
        return false
    }
}
