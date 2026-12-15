import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Fetch against a real daemon and real repositories (boards 40c, 40, 43):
/// Workspace › Fetch's scope and state, and the result line's words after
/// a fetch that worked and one that did not.
@Suite(.serialized)
struct FetchLiveTests {
    @Test func fetchSaysWhatHappenedAndTheMenuFollowsTheOrigin() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        o.daemon["conflict_check"] = "200ms"
        try await withApp(o) { d, model, api in
            _ = try await R4cDiffTests.workspace(d, api, model, name: "a", files: ["index.html": "v1\n"])
            // The repo's origin is on gh.test: the host says there is an
            // origin, so the item is on with the project in view.
            try await waitUntil("the origin's host") { model.row("web/a")?.workspace.repos.contains { $0.repoId.hasSuffix("web") && !$0.forgeHost.isEmpty } == true }
            #expect(model.fetchTargets == ["web"] && model.canFetch, "\(model.fetchTargets)")
            model.fetching = ["web"]
            #expect(!model.canFetch, "off while a fetch runs")
            model.fetching = []

            // A fetch that cannot reach its origin: the daemon's words,
            // the project free again.
            _ = try d.git(d.repo, "remote", "set-url", "origin", d.home + "/origin/nowhere.git")
            #expect(await model.fetch(["web"]) == false)
            #expect(model.result?.ok == false && model.result?.text.contains("fetch failed") == true, "\(String(describing: model.result))")
            #expect(model.fetching.isEmpty && model.canFetch)

            // An origin that works: “fetched web”.
            let bare = d.home + "/origin/web.git"
            _ = try d.git(d.repo, "push", bare, "main")
            _ = try d.git(d.repo, "remote", "set-url", "origin", bare)
            #expect(await model.fetch(["web"]))
            #expect(model.result?.ok == true && model.result?.text == "fetched web" && model.result?.busy == false, "\(String(describing: model.result))")
        }
    }
}
