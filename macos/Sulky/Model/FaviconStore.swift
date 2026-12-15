import AppKit
import Foundation
import SulkyKit

/// The icons of the sites an agent cited (`SourceChips`), fetched from each
/// site itself, never through a third-party service:
/// `https://<host>/favicon.ico`, and when that is no image the root page's
/// `<link rel=icon>` (`Favicons.iconLinks`). Which hosts may be asked and
/// how long an answer holds is `Favicons`' rule; this is the fetching.
///
/// Per host: in memory, and on disk under the app's Caches folder (an icon
/// for a week, a miss for a day, so a host without one is not asked
/// again). At most one fetch per host at a time. The session is
/// ephemeral, without cookies or a URL cache, with small timeouts and a
/// plain User-Agent. While tests run nothing is fetched or read from disk:
/// every row shows its letter tile.
@Observable final class FaviconStore {
    static let shared = FaviconStore(enabled: !AppRuntime.isTesting && !AppRuntime.isUITesting)

    /// Icons by host, as far as they are known.
    private(set) var icons: [String: NSImage] = [:]
    /// When each host was last asked in this run: not again before a
    /// miss would expire.
    @ObservationIgnored private var asked: [String: Date] = [:]
    @ObservationIgnored private let enabled: Bool
    @ObservationIgnored private let folder: URL?

    init(enabled: Bool, folder: URL? = FaviconStore.defaultFolder) {
        self.enabled = enabled
        self.folder = folder
    }

    static var defaultFolder: URL? {
        guard let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first else { return nil }
        return caches.appending(path: Bundle.main.bundleIdentifier ?? "io.sulky").appending(path: "favicons")
    }

    /// Icons read from the disk cache on a row's first frame. Not
    /// observed: they are read in a view's body, where changing observed
    /// state is not allowed, and the body that read one shows it already.
    @ObservationIgnored private var cached: [String: NSImage] = [:]
    /// Hosts whose disk cache was looked at in this run.
    @ObservationIgnored private var looked: Set<String> = []

    /// The host's icon, or nil (the tile) until it is known. An icon in
    /// memory or fresh in the disk cache comes at once, so a row shows it
    /// on its first frame instead of its letter tile; otherwise the first
    /// ask for a host starts loading it.
    func icon(for host: String) -> NSImage? {
        if let i = icons[host] ?? cached[host] { return i }
        if let i = fromDisk(host) { return i }
        load(host)
        return nil
    }

    /// A fresh icon from the disk cache, read once per host and run: a
    /// small file, on the main actor so the first frame has it.
    private func fromDisk(_ host: String) -> NSImage? {
        guard enabled, Favicons.mayFetch(host: host), let folder, looked.insert(host).inserted else { return nil }
        let file = folder.appending(path: Favicons.cacheKey(host: host) + ".icon")
        guard let data = Self.fresh(file, found: true), !data.isEmpty, let image = NSImage(data: data), image.isValid else { return nil }
        cached[host] = image
        return image
    }

    private func load(_ host: String) {
        guard enabled, Favicons.mayFetch(host: host) else { return }
        if let last = asked[host], Favicons.isFresh(savedAt: last, found: false) { return }
        asked[host] = Date()
        let folder = folder
        Task {
            guard let data = await Self.cachedOrFetched(host: host, folder: folder), let image = NSImage(data: data), image.isValid else { return }
            icons[host] = image
        }
    }

    // MARK: - Off the main actor

    /// The cached icon when fresh, else a fetch, written back to the cache
    /// (a miss as an empty marker).
    @concurrent private nonisolated static func cachedOrFetched(host: String, folder: URL?) async -> Data? {
        let key = Favicons.cacheKey(host: host)
        let hit = folder?.appending(path: key + ".icon")
        let miss = folder?.appending(path: key + ".miss")
        if let hit, let data = fresh(hit, found: true) { return data }
        if let miss, fresh(miss, found: false) != nil { return nil }
        let data = await fetch(host: host)
        if let folder, let hit, let miss {
            try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            if let data {
                try? data.write(to: hit, options: .atomic)
                try? FileManager.default.removeItem(at: miss)
            } else {
                try? Data().write(to: miss, options: .atomic)
                try? FileManager.default.removeItem(at: hit)
            }
        }
        return data
    }

    private nonisolated static func fresh(_ file: URL, found: Bool) -> Data? {
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: file.path),
              let saved = attrs[.modificationDate] as? Date,
              Favicons.isFresh(savedAt: saved, found: found) else { return nil }
        return (try? Data(contentsOf: file)) ?? Data()
    }

    nonisolated static let maxIcon = 512 * 1024
    nonisolated static let maxPage = 256 * 1024

    private nonisolated static let session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.httpCookieAcceptPolicy = .never
        c.httpShouldSetCookies = false
        c.httpCookieStorage = nil
        c.urlCache = nil
        c.urlCredentialStorage = nil
        c.timeoutIntervalForRequest = 5
        c.timeoutIntervalForResource = 10
        c.httpAdditionalHeaders = ["User-Agent": "sulky (favicon)"]
        return URLSession(configuration: c)
    }()

    /// /favicon.ico, else the page's icon links in order, the first that
    /// decodes as an image.
    @concurrent private nonisolated static func fetch(host: String) async -> Data? {
        if let ico = Favicons.iconURL(host: host), let data = await get(ico, limit: maxIcon, image: true), decodes(data) {
            return data
        }
        guard let page = Favicons.pageURL(host: host),
              let (html, base) = await getPage(page) else { return nil }
        for url in Favicons.iconLinks(html: html, base: base).prefix(3) {
            if let data = await get(url, limit: maxIcon, image: true), decodes(data) { return data }
        }
        return nil
    }

    /// `resolvesPublic` on a GCD thread: getaddrinfo blocks until the
    /// resolver answers, and a cooperative thread held that long is missed
    /// by every other task (AppModel.lookUpLocalHost).
    private nonisolated static func resolvesPublicOffPool(_ host: String) async -> Bool {
        await withCheckedContinuation { c in
            DispatchQueue.global(qos: .utility).async { c.resume(returning: resolvesPublic(host)) }
        }
    }

    private nonisolated static func decodes(_ data: Data) -> Bool {
        guard !data.isEmpty, let image = NSImage(data: data) else { return false }
        return image.isValid && image.size.width > 0
    }

    private nonisolated static func getPage(_ url: URL) async -> (String, URL)? {
        var request = URLRequest(url: url)
        request.setValue("text/html", forHTTPHeaderField: "Accept")
        guard let (data, final) = await read(request, limit: maxPage, image: false) else { return nil }
        let html = String(data: data, encoding: .utf8) ?? String(data: data, encoding: .isoLatin1) ?? ""
        return (html, final)
    }

    private nonisolated static func get(_ url: URL, limit: Int, image: Bool) async -> Data? {
        await read(URLRequest(url: url), limit: limit, image: image)?.0
    }

    /// The body up to `limit` bytes and the URL it came from after
    /// redirects; nil on an error, a status other than 2xx or, for an
    /// image, a text type (the HTML some sites answer /favicon.ico with).
    private nonisolated static func read(_ request: URLRequest, limit: Int, image: Bool) async -> (Data, URL)? {
        guard let host = request.url?.host(percentEncoded: false), await resolvesPublicOffPool(host) else { return nil }
        do {
            let (bytes, response) = try await session.bytes(for: request, delegate: RedirectGuard.shared)
            guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode),
                  let final = http.url, Favicons.mayRequest(final) else { return nil }
            if image, let type = http.mimeType?.lowercased(), type.hasPrefix("text/") { return nil }
            var data = Data()
            for try await byte in bytes {
                data.append(byte)
                if data.count >= limit { break }
            }
            return (data, final)
        } catch {
            return nil
        }
    }
}

extension FaviconStore {
    /// Whether every address `host` resolves to is public
    /// (`Favicons.isPublic`); false when it resolves to none. Checked
    /// before each request and each redirect, so a public name that points
    /// into the person's network is never contacted. URLSession resolves
    /// again when it connects: a name that changes its answer in between
    /// (rebinding within seconds) is the one case this cannot see.
    nonisolated static func resolvesPublic(_ host: String) -> Bool {
        var hints = addrinfo()
        hints.ai_family = AF_UNSPEC
        hints.ai_socktype = SOCK_STREAM
        var list: UnsafeMutablePointer<addrinfo>?
        guard getaddrinfo(host, "443", &hints, &list) == 0, let first = list else { return false }
        defer { freeaddrinfo(list) }
        var any = false
        for info in sequence(first: first, next: { $0.pointee.ai_next }) {
            guard let sa = info.pointee.ai_addr else { continue }
            let bytes: [UInt8]
            switch Int32(sa.pointee.sa_family) {
            case AF_INET:
                bytes = sa.withMemoryRebound(to: sockaddr_in.self, capacity: 1) { s in withUnsafeBytes(of: s.pointee.sin_addr) { Array($0) } }
            case AF_INET6:
                bytes = sa.withMemoryRebound(to: sockaddr_in6.self, capacity: 1) { s in withUnsafeBytes(of: s.pointee.sin6_addr) { Array($0) } }
            default:
                continue
            }
            guard Favicons.isPublic(address: bytes) else { return false }
            any = true
        }
        return any
    }
}

/// Follows a redirect only to a URL `Favicons.mayRequest` allows: https to
/// a public host whose addresses are public.
private nonisolated final class RedirectGuard: NSObject, URLSessionTaskDelegate, Sendable {
    static let shared = RedirectGuard()

    // The completion handler form: the async one's Objective-C thunk
    // crashed the compiler (Xcode 26, nonisolated nonsending by default).
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void) {
        guard let url = request.url, Favicons.mayRequest(url), let host = url.host(percentEncoded: false),
              FaviconStore.resolvesPublic(host) else { return completionHandler(nil) }
        completionHandler(request)
    }
}
