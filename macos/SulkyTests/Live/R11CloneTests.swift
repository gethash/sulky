import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// New Project on any daemon (board 522) against a real daemon: the path
/// list (`fs.dirs`), the folder look (`project.inspect_path`) and Clone from
/// URL with its progress and end as bus events, from a local bare repository.
@Suite(.serialized)
struct R11CloneTests {
    /// A bare repository with one commit, a clone source.
    private func bare(_ d: DaemonFixture) async throws -> String {
        let src = try await d.createRepo("origin-src")
        let dest = d.home + "/bare/shop.git"
        try FileManager.default.createDirectory(atPath: d.home + "/bare", withIntermediateDirectories: true)
        try await DaemonFixture.run("/usr/bin/git", ["clone", "-q", "--bare", src, dest], env: DaemonFixture.gitEnv)
        return dest
    }

    @Test func theHostsFoldersComplete() async throws {
        try await withApp { d, model, api in
            _ = try await d.createRepo("shop")
            try FileManager.default.createDirectory(atPath: d.home + "/repos/notes", withIntermediateDirectories: true)
            let all = try #require(await model.completions(for: d.home + "/repos/"))
            #expect(all.dirs.map(\.name).contains("shop") && all.dirs.map(\.name).contains("notes"))
            let some = try #require(await model.completions(for: d.home + "/repos/sh"))
            #expect(some.dirs.map(\.name) == ["shop"])
            var list = PathCompletion()
            list.update(typed: d.home + "/repos/sh", result: some)
            #expect(list.rows.first?.label == .git(branch: "main") && list.submission.hasSuffix("/repos/shop"))
            let none = try #require(await model.completions(for: d.home + "/nowhere/x"))
            #expect(none.dirs.isEmpty)
        }
    }

    @Test func aClonePrefillsFromTheDaemonsCloneDir() async throws {
        var o = DaemonFixture.Options()
        o.daemon["clone_dir"] = "~/code"
        try await withApp(o) { d, model, api in
            let c = try await api.call(SulkyMethods.configDaemon)
            #expect(c.cloneDir == "~/code")
            var form = CloneForm(url: "git@github.com:gethash/sulky.git", cloneDir: c.cloneDir)
            #expect(form.into == "~/code/sulky")
            form.into = "~/code/other"
            #expect(form.dir == "~/code/other")
        }
    }

    @Test func cloneFromURLAddsTheProject() async throws {
        try await withApp { d, model, api in
            let url = try await bare(d)
            let into = d.home + "/clones/shop-clone"
            let clone = ProjectCloneModel(form: CloneForm(url: url))
            clone.form.into = into
            // The sheet's agent choice travels with the clone.
            let agent = ProjectAgentSettings(harness: "fake", branching: "direct", commitTrailer: false)
            await clone.clone(app: model, id: "cloned", name: "", agent: agent)
            guard case .done(let project, let dir) = clone.flow.phase else { Issue.record("not done: \(clone.flow.phase)"); return }
            #expect(project == "cloned" && dir.hasSuffix("/clones/shop-clone"))
            #expect(FileManager.default.fileExists(atPath: into + "/.git"))
            try await waitUntil("the project on the board") { model.projects.contains { $0.id == "cloned" } }
            await model.finishClonedProject(id: "cloned", dir: dir)
            let config = try await api.call(SulkyMethods.projectConfig, ProjectRef(project: "cloned"))
            #expect(config.harness == "fake" && config.branching == "direct" && config.commitTrailer == false)
            #expect(model.result?.text.contains("added project cloned – cloned into") == true)
        }
    }

    @Test func aTargetThatExistsIsRefusedAndNothingIsWritten() async throws {
        try await withApp { d, model, api in
            let url = try await bare(d)
            let into = d.home + "/clones/taken"
            try d.write("keep.txt", "mine", in: into)
            let clone = ProjectCloneModel(form: CloneForm(url: url))
            clone.form.into = into
            await clone.clone(app: model, id: "taken", name: "")
            #expect(clone.flow.phase == .failed(.targetExists(lines: [])))
            #expect(try String(contentsOfFile: into + "/keep.txt", encoding: .utf8) == "mine")
            // The way forward the sheet offers: the next free folder.
            clone.form.into = clone.form.nextFreeTarget
            #expect(clone.form.dir == into + "-2")
            clone.reset()
            await clone.clone(app: model, id: "taken", name: "")
            guard case .done(let project, _) = clone.flow.phase else { Issue.record("not done: \(clone.flow.phase)"); return }
            #expect(project == "taken" && FileManager.default.fileExists(atPath: into + "-2/.git"))
        }
    }

    @Test func aURLThatIsNoneIsRefusedInPlace() async throws {
        try await withApp { d, model, api in
            let clone = ProjectCloneModel(form: CloneForm(url: "ext::sh -c touch% /tmp/x"))
            await clone.clone(app: model, id: "bad", name: "")
            guard case .failed(.other) = clone.flow.phase else {
                Issue.record("a transport helper was not refused: \(clone.flow.phase)")
                return
            }
            #expect(!clone.flow.isBusy)
        }
    }

    @Test func cancelStopsTheCloneAndRemovesWhatItWrote() async throws {
        let hang = "/tmp/skk-hang-\(UUID().uuidString.prefix(8)).sh"
        try "#!/bin/sh\nexec sleep 120\n".write(toFile: hang, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: hang)
        defer { try? FileManager.default.removeItem(atPath: hang) }
        var o = DaemonFixture.Options()
        o.env["GIT_SSH_COMMAND"] = hang
        try await withApp(o) { d, model, api in
            let into = d.home + "/clones/stuck"
            let clone = ProjectCloneModel(form: CloneForm(url: "git@example.invalid:org/stuck.git"))
            clone.form.into = into
            let run = Task { await clone.clone(app: model, id: "stuck", name: "") }
            try await waitUntil("the clone runs") { clone.flow.phase == .running }
            clone.cancel(app: model)
            await run.value
            guard case .cancelled(let dir) = clone.flow.phase else { Issue.record("not cancelled: \(clone.flow.phase)"); return }
            #expect(dir.hasSuffix("/clones/stuck"))
            #expect(!FileManager.default.fileExists(atPath: into), "the partial clone is gone")
            #expect(!model.projects.contains { $0.id == "stuck" })
        }
    }
}
