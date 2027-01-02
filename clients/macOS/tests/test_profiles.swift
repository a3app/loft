import Foundation

@main
struct ProfileTests {
    static let fm = FileManager.default
    static let sample = """
    name: "Original"
    token: "lt_test-key"
    instance_id: "preserve-client"
    url: "https://example.test"
    custom: "preserve me"
    """

    static func fixture(_ test: (URL, ProfileFiles) throws -> Void) throws {
        let root = fm.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        defer { try? fm.removeItem(at: root) }
        for sub in ["profiles", "sessions"] {
            try fm.createDirectory(at: root.appendingPathComponent(sub), withIntermediateDirectories: true)
        }
        try put("socks_port: 1080\n", root.appendingPathComponent("prefs.yaml"))
        try put("", root.appendingPathComponent("routes.txt"))
        try test(root, ProfileFiles(dir: root))
    }

    static func put(_ text: String, _ path: URL) throws {
        try text.write(to: path, atomically: true, encoding: .utf8)
    }

    static func check(_ path: URL, _ text: String) throws {
        let content = try String(contentsOf: path, encoding: .utf8)
        precondition(content == text)
    }

    static func exists(_ path: URL) -> Bool { fm.fileExists(atPath: path.path) }

    static func migration(_ dir: URL, _ paths: ProfileFiles) throws {
        let legacy = "loftlt_test-keyexampletest"
        let active = dir.appendingPathComponent("active")
        let current = UUID().uuidString.lowercased()
        try put(legacy + "\n", active)
        try put(sample, paths.profile(legacy))
        try put("session-a", paths.session(legacy))
        try put(sample.replacingOccurrences(of: "Original", with: "A"), paths.profile(current))
        try put("other", paths.session(current))
        try put("orphan", paths.session("old-lt_test-key"))
        try put("cache", dir.appendingPathComponent("sessions/fronts.cache"))
        try put("invalid", paths.profile("broken"))
        try put("keep", paths.session("broken"))
        try put(sample, dir.appendingPathComponent("profiles/тест.loft"))
        try put("session-b", paths.session("тест"))
        let store = ProfileStore(dir: dir)
        try store.load()
        store.flush()
        let id = store.activeID
        precondition(store.profiles.count == 3 && store.profiles.allSatisfy { UUID(uuidString: $0.id) != nil && $0.file == $0.id })
        precondition(id != current && store.active()?.name == "Original")
        precondition(store.active()?.token == "lt_test-key" && store.active()?.instanceID == "preserve-client")
        precondition(!exists(paths.profile(legacy)) && !exists(paths.session(legacy)))
        precondition(!exists(dir.appendingPathComponent("profiles/тест.loft")))
        let second = store.profiles.first { $0.id != current && $0.id != id }!
        try check(paths.profile(second.id), sample)
        try check(paths.session(second.id), "session-b")
        try check(paths.profile(id), sample)
        try check(paths.session(id), "session-a")
        try check(paths.session(current), "other")
        try check(paths.profile("broken"), "invalid")
        try check(paths.session("broken"), "keep")
        try check(dir.appendingPathComponent("sessions/fronts.cache"), "cache")
        try check(active, id)
        let sessionDir = dir.appendingPathComponent("sessions")
        let entries = try fm.contentsOfDirectory(at: sessionDir, includingPropertiesForKeys: nil)
        precondition(entries.count == 6 && !entries.contains { $0.lastPathComponent.contains("lt_") })
        let again = ProfileStore(dir: dir)
        try again.load()
        precondition(again.activeID == id && Set(again.profiles.map(\.id)) == Set(store.profiles.map(\.id)))
        let reloaded = try fm.contentsOfDirectory(at: sessionDir, includingPropertiesForKeys: nil)
        precondition(Set(entries) == Set(reloaded))
    }

    static func creation(_ dir: URL, _ paths: ProfileFiles) throws {
        let store = ProfileStore(dir: dir)
        try store.load()
        let draft = LoftProfile(id: "", name: "loft://lt_test-key@example.test", token: "lt_test-key",
                                url: "https://example.test", kind: "get", path: "/hello", socks: "auto",
                                tun: false, mux: true, instanceID: "", file: "")
        let first = store.saveEdited(draft)
        let second = store.saveEdited(draft)
        precondition(first.id != second.id)
        store.select(second.id)
        let source = dir.appendingPathComponent(first.id + ".loft")
        try put(sample, source)
        let imported = store.importFile(source)!
        precondition(imported.id != first.id)
        let link = "loft://lt_test-key@example.test?get=/hello#Same"
        let qr = store.importPayloads([link, link], fileName: "lt_test-key")!
        precondition(store.profiles.count == 4 && store.activeID == second.id)
        precondition(store.profiles.allSatisfy { UUID(uuidString: $0.id) != nil && $0.id == $0.file })
        var edited = second
        edited.name = "Renamed"
        precondition(store.saveEdited(edited).id == second.id)
        store.flush()
        let reloaded = ProfileStore(dir: dir)
        try reloaded.load()
        precondition(reloaded.active()?.name == "Renamed" && reloaded.activeID == second.id)
        precondition(reloaded.profiles.count == 4)
        try check(source, sample)
        try put("session", paths.session(qr.id))
        reloaded.saveEdited(qr)
        reloaded.remove(qr.id)
        reloaded.flush()
        precondition(!exists(paths.profile(qr.id)) && !exists(paths.session(qr.id)))
        precondition(reloaded.instanceFile(for: "../unsafe").isEmpty)
    }

    static func longName(_ dir: URL, _ paths: ProfileFiles) throws {
        let old = "lt_test-key" + String(repeating: "a", count: 239)
        let yaml = "token: lt_test-key\nurl: https://example.test\n"
        let active = dir.appendingPathComponent("active")
        try put(old, active)
        try Data(yaml.utf8).write(to: paths.profile(old))
        let store = ProfileStore(dir: dir)
        try store.load()
        let id = store.activeID
        precondition(UUID(uuidString: id) != nil && store.active()?.name == "example.test")
        try check(paths.profile(id), yaml)
        try check(active, id)
        let again = ProfileStore(dir: dir)
        try again.load()
        precondition(again.activeID == id && again.active()?.name == "example.test")
    }

    // Stop after each individual rename/write and resume in a fresh store.
    static func interrupted(_ dir: URL, _ paths: ProfileFiles, stage: Int) throws {
        let active = dir.appendingPathComponent("active")
        let record = dir.appendingPathComponent(".profile-migration")
        let old = "old", id = UUID().uuidString
        try put(sample, paths.profile(old))
        try put("session", paths.session(old))
        try put(old, active)
        func number(_ url: URL) throws -> UInt64 {
            let attrs = try fm.attributesOfItem(atPath: url.path)
            return (attrs[.systemFileNumber] as! NSNumber).uint64Value
        }
        let move = try ProfileFiles.Migration(profileNumber: number(paths.profile(old)),
                                               sessionNumber: number(paths.session(old)), id: id)
        try JSONEncoder().encode(move).write(to: record)
        if stage >= 1 { try fm.moveItem(at: paths.session(old), to: paths.session(id)) }
        if stage >= 2 { try put(id, active) }
        if stage >= 3 { try fm.moveItem(at: paths.profile(old), to: paths.profile(id)) }
        let store = ProfileStore(dir: dir)
        try store.load()
        precondition(store.activeID == id && store.profiles.count == 1 && !exists(record))
        try check(paths.profile(id), sample)
        try check(paths.session(id), "session")
        try check(active, id)
    }

    static func collisions(_ dir: URL, _ paths: ProfileFiles) throws {
        let id = UUID().uuidString
        let active = dir.appendingPathComponent("active")
        try put(id, active)
        try put(sample, paths.profile(id))
        try put("original session", paths.session(id))
        let extra = dir.appendingPathComponent("profiles/\(id).loft")
        try put(sample.replacingOccurrences(of: "Original", with: "Other"), extra)
        let credential = UUID().uuidString
        try put(sample.replacingOccurrences(of: "lt_test-key", with: credential), paths.profile(credential))
        try put("uuid session", paths.session(credential))
        let store = ProfileStore(dir: dir)
        try store.load()
        precondition(store.profiles.count == 3 && Set(store.profiles.map(\.id)).count == 3)
        precondition(store.activeID == id && store.active()?.name == "Original")
        try check(active, id)
        try check(paths.session(id), "original session")
        let migrated = store.profiles.first { $0.token == credential }!
        precondition(migrated.id != credential && !exists(extra))
        try check(paths.session(migrated.id), "uuid session")
    }

    static func conflict(_ dir: URL, _ paths: ProfileFiles) throws {
        let old = "legacy", id = UUID().uuidString
        let active = dir.appendingPathComponent("active")
        try put(old, active)
        try put(sample, paths.profile(old))
        try put("unrelated", paths.profile(id))
        let attrs = try fm.attributesOfItem(atPath: paths.profile(old).path)
        let move = ProfileFiles.Migration(profileNumber: (attrs[.systemFileNumber] as! NSNumber).uint64Value,
                                          sessionNumber: nil, id: id)
        try JSONEncoder().encode(move).write(to: dir.appendingPathComponent(".profile-migration"))
        do {
            try ProfileStore(dir: dir).load()
            preconditionFailure("An occupied destination must not be overwritten")
        } catch CocoaError.fileWriteFileExists {}
        try check(paths.profile(old), sample)
        try check(paths.profile(id), "unrelated")
        try check(active, old)
    }

    static func startup(_ dir: URL, _ paths: ProfileFiles) throws {
        let a = UUID().uuidString, b = UUID().uuidString, c = UUID().uuidString
        for (id, name) in [(a, "A"), (b, "B"), (c, "C")] {
            try put(sample.replacingOccurrences(of: "Original", with: name), paths.profile(id))
        }
        try put(b, dir.appendingPathComponent("active"))
        try put("socks_port: 1080\nauto: true\n", dir.appendingPathComponent("prefs.yaml"))
        let store = ProfileStore(dir: dir)
        try store.load()
        precondition(store.startupIDs() == [b] && store.startup(a) == .off)
        store.setStartup(.always, for: a, connected: false)
        store.setStartup(.remember, for: c, connected: false)
        precondition(store.startupIDs() == [b])
        store.rememberConnection(c, connected: true)
        precondition(store.startupIDs() == [c])
        precondition(store.startupIDs(once: true) == [b])
        precondition(store.startupIDs(resume: []) == [])
        store.flush()
        let next = ProfileStore(dir: dir)
        try next.load()
        precondition(next.startupIDs() == [c])
        next.multi = true
        precondition(next.startupIDs() == [a, b, c])
        next.rememberConnection(c, connected: false)
        precondition(next.startupIDs() == [a, b])
        next.setStartup(.remember, for: b, connected: true)
        next.rememberConnection(c, connected: true)
        next.multi = false
        precondition(next.startupIDs() == [c])
        next.rememberConnection(c, connected: false)
        precondition(next.startupIDs() == [b])
        next.keepRemembered(a)
        precondition(next.startupIDs() == [a])
        next.setStartup(.off, for: b, connected: true)
        precondition(next.startupIDs() == [a])
        precondition(next.startupIDs(resume: [b, "missing"]) == [b])
        let source = next.profiles.first { $0.id == a }!
        let exported = next.exportYAML(source)
        precondition(!exported.contains("startup_"))
        let copy = next.importPayloads([exported], fileName: "copy")!
        precondition(next.startup(copy.id) == .off)
        next.remove(a)
        next.flush()
        let final = ProfileStore(dir: dir)
        try final.load()
        precondition(final.startupIDs().isEmpty && final.startup(a) == .off)
    }

    static func updateRestart(_ dir: URL, _ paths: ProfileFiles) throws {
        let a = UUID().uuidString, b = UUID().uuidString, c = UUID().uuidString
        for (id, name) in [(a, "A"), (b, "B"), (c, "C")] {
            try put(sample.replacingOccurrences(of: "Original", with: name), paths.profile(id))
        }
        let domain = "loft.test." + UUID().uuidString
        let defaults = UserDefaults(suiteName: domain)!
        defer { defaults.removePersistentDomain(forName: domain) }
        let store = ProfileStore(dir: dir)
        try store.load()
        store.multi = true
        store.select(a)
        store.setStartup(.always, for: b, connected: false)
        store.setStartup(.remember, for: c, connected: true)
        store.saveUpdateConnections(to: defaults) { $0 == a || $0 == c }
        store.flush()

        let next = ProfileStore(dir: dir)
        try next.load()
        let update = ["loft", "--resume-update"]
        // A was connected manually. B was idle, despite its startup rule.
        precondition(next.launchIDs(arguments: update, defaults: defaults) == [c, a])
        precondition(next.activeID == a && next.startup(a) == .off)
        precondition(next.launchIDs(arguments: update, defaults: defaults) == [b, c])
        next.saveUpdateConnections(to: defaults) { _ in false }
        precondition(next.launchIDs(arguments: update, defaults: defaults).isEmpty)
        next.saveUpdateConnections(to: defaults) { $0 == a }
        precondition(next.launchIDs(arguments: ["loft"], defaults: defaults) == [b, c])
        precondition(next.launchIDs(arguments: update, defaults: defaults) == [b, c])
        next.saveUpdateConnections(to: defaults) { _ in true }
        next.remove(c)
        precondition(next.launchIDs(arguments: update, defaults: defaults) == [b, a])
        next.flush()
    }

    static func main() throws {
        for kind in ["loft-vless", "loft-trojan", "loft-ss"] {
            let link = "loft://lm1.example@loft.test:4433/?type=\(kind)#Member"
            let p = ShareURI.loft(link, fileName: "profile")
            precondition(p?.spawnType() == kind && p?.helloFrontsCSV() == "")
            precondition(p?.token == "lm1.example" && p?.url == "https://loft.test:4433")
        }
        try fixture(startup)
        try fixture(updateRestart)
        try fixture(migration)
        try fixture(creation)
        try fixture(longName)
        try fixture(collisions)
        try fixture(conflict)
        for stage in 0...3 {
            try fixture { try interrupted($0, $1, stage: stage) }
        }
        print("Profile UUID and migration tests passed")
    }
}
