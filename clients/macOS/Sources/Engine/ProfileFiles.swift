// The profile id is local to the GUI. It is never the node's instance_id.
import Foundation
import Darwin

struct ProfileFiles {
    let dir: URL
    private let fm = FileManager.default
    private var profiles: URL { dir.appendingPathComponent("profiles", isDirectory: true) }
    private var sessions: URL { dir.appendingPathComponent("sessions", isDirectory: true) }
    private var active: URL { dir.appendingPathComponent("active") }
    private var pending: URL { dir.appendingPathComponent(".profile-migration") }

    func profile(_ id: String) -> URL { profiles.appendingPathComponent(id + ".yaml") }
    func session(_ id: String) -> URL { sessions.appendingPathComponent(id + ".instance") }

    // One rename at a time. Never put the old name (possibly a credential)
    // into the recovery record. File numbers survive a rename in the same folder.
    struct Migration: Codable {
        let profileNumber: UInt64
        let sessionNumber: UInt64?
        let id: String
    }

    private func attributes(_ url: URL) throws -> [FileAttributeKey: Any]? {
        do { return try fm.attributesOfItem(atPath: url.path) }
        catch CocoaError.fileReadNoSuchFile { return nil }
    }

    private func number(_ url: URL) throws -> UInt64? {
        guard let attrs = try attributes(url) else { return nil }
        guard attrs[.type] as? FileAttributeType == .typeRegular,
              let n = attrs[.systemFileNumber] as? NSNumber else { throw CocoaError(.fileReadUnknown) }
        return n.uint64Value
    }

    private func prepare(_ folder: URL) throws {
        if let attrs = try attributes(folder) {
            guard attrs[.type] as? FileAttributeType == .typeDirectory else { throw CocoaError(.fileReadUnknown) }
        } else {
            try fm.createDirectory(at: folder, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        }
    }

    private func profileURLs() throws -> [URL] {
        let keys: Set<URLResourceKey> = [.isRegularFileKey, .isSymbolicLinkKey]
        return try fm.contentsOfDirectory(at: profiles, includingPropertiesForKeys: Array(keys))
            .filter { $0.pathExtension == "yaml" || $0.pathExtension == "loft" }
            .filter { url in
                let v = try url.resourceValues(forKeys: keys)
                return v.isRegularFile == true && v.isSymbolicLink != true
            }
            .sorted { $0.pathExtension > $1.pathExtension } // .yaml owns a shared legacy stem
    }

    private func migrate(_ url: URL, token: String, selected: inout String) throws -> String {
        let old = url.deletingPathExtension().lastPathComponent
        // A VLESS credential can itself be a UUID.
        let keep = UUID(uuidString: old) != nil && old.caseInsensitiveCompare(token) != .orderedSame
        if keep && url.pathExtension == "yaml" { return old }
        let sibling = url.pathExtension == "loft" && fm.fileExists(atPath: profile(old).path)
        if keep && !sibling {
            try fm.moveItem(at: url, to: profile(old))
            return old
        }
        let id = UUID().uuidString
        guard try attributes(profile(id)) == nil, try attributes(session(id)) == nil else {
            throw CocoaError(.fileWriteFileExists)
        }
        if sibling {
            // The .yaml keeps its session and selection. Never overwrite it.
            try fm.moveItem(at: url, to: profile(id))
            return id
        }
        guard let n = try number(url) else { throw CocoaError(.fileReadNoSuchFile) }
        // A legacy stem can fit with .yaml but exceed NAME_MAX with .instance.
        let sessionNumber: UInt64?
        do { sessionNumber = try number(session(old)) }
        catch CocoaError.fileReadInvalidFileName { sessionNumber = nil }
        let move = Migration(profileNumber: n, sessionNumber: sessionNumber, id: id)
        try JSONEncoder().encode(move).write(to: pending, options: .atomic)
        try finish(move, from: url, selected: &selected)
        return id
    }

    /// The YAML move commits the change. Until then old is available for retry,
    /// even if the session moved or the selection was written before a crash.
    private func finish(_ move: Migration, from old: URL, selected: inout String) throws {
        guard UUID(uuidString: move.id) != nil, try number(old) == move.profileNumber else {
            throw CocoaError(.fileReadCorruptFile)
        }
        let target = profile(move.id)
        if old.lastPathComponent != target.lastPathComponent {
            guard try attributes(target) == nil else { throw CocoaError(.fileWriteFileExists) }
            let previous = old.deletingPathExtension().lastPathComponent
            if let expected = move.sessionNumber {
                let src = session(previous), dst = session(move.id)
                if let original = try number(src) {
                    guard original == expected, try attributes(dst) == nil else {
                        throw CocoaError(.fileWriteFileExists)
                    }
                    try fm.moveItem(at: src, to: dst)
                } else if try number(dst) != expected {
                    throw CocoaError(.fileReadCorruptFile)
                }
            }
            if selected == previous {
                try move.id.write(to: active, atomically: true, encoding: .utf8)
                selected = move.id
            }
            try fm.moveItem(at: old, to: target)
        }
        try fm.removeItem(at: pending)
    }

    /// Run before auto-connect and before scheduling any writes to active.
    func load(parse: (URL) -> LoftProfile?) throws -> (profiles: [LoftProfile], selected: String) {
        try fm.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let fd = open(dir.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW)
        guard fd >= 0 else { throw CocoaError(.fileReadNoPermission) }
        defer { close(fd) }
        guard flock(fd, LOCK_EX) == 0 else { throw CocoaError(.fileLocking) }
        try prepare(profiles)
        try prepare(sessions)
        var selected = ""
        if try number(active) != nil {
            selected = try String(contentsOf: active, encoding: .utf8).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if try number(pending) != nil {
            let move = try JSONDecoder().decode(Migration.self, from: Data(contentsOf: pending))
            let matches = try profileURLs().filter { try number($0) == move.profileNumber }
            guard matches.count == 1 else { throw CocoaError(.fileReadCorruptFile) }
            try finish(move, from: matches[0], selected: &selected)
        }

        let sources = try profileURLs()
        let stems = Set(sources.map { $0.deletingPathExtension().lastPathComponent })
        var list: [LoftProfile] = []
        for url in sources {
            guard var p = parse(url) else { continue }
            p.id = try migrate(url, token: p.token, selected: &selected)
            p.file = p.id
            list.append(p)
        }
        // Older versions left the instance file behind on profile deletion.
        // Leave unparseable profiles' sessions, the shared cache and seed alone.
        for url in try fm.contentsOfDirectory(at: sessions, includingPropertiesForKeys: nil) where url.pathExtension == "instance" {
            let stem = url.deletingPathExtension().lastPathComponent
            guard UUID(uuidString: stem) == nil, !stems.contains(stem),
                  try attributes(url)?[.type] as? FileAttributeType == .typeRegular else { continue }
            try fm.moveItem(at: url, to: session(UUID().uuidString))
        }
        return (list, selected)
    }
}
