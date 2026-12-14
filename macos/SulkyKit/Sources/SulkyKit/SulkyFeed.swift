import Foundation

/// What a live feed delivers, in order.
public enum FeedUpdate<Snapshot: Sendable>: Sendable {
    /// Connected; the daemon's version and methods.
    case connected(VersionResult)
    /// A fresh snapshot: after connecting and after every `resync`. Replace
    /// what you show with it.
    case snapshot(Snapshot)
    /// An event newer than the last snapshot.
    case event(Event)
    /// The connection failed or ended; the feed retries after `retryIn`.
    /// Keep the last snapshot on screen (dimmed): sessions keep running.
    case disconnected(SulkyError, retryIn: Duration)
}

/// Reconnect delays: start small, double, cap.
public struct Backoff: Sendable {
    public var initial: Duration
    public var maximum: Duration

    public init(initial: Duration = .milliseconds(250), maximum: Duration = .seconds(2)) {
        self.initial = initial
        self.maximum = maximum
    }
}

/// A live view of the daemon: snapshot, then events, again after every
/// `resync` and every reconnect.
///
/// Each feed has a connection of its own, because a subscription belongs to
/// a connection: a board feed (topic `all`) and a session feed
/// (`session:<id>`) run side by side and end independently. The order
/// follows ARCHITECTURE.md: subscribe first, then take the snapshot, then
/// apply only events with a rev above the snapshot's. Events that arrive
/// while the snapshot loads wait in the connection's buffer.
public enum SulkyFeed {
    /// - Parameters:
    ///   - topics: `Topic.all`, `Topic.notify`, `project:<id>`, `session:<id>`.
    ///   - snapshot: loads the state the events apply to (`status`,
    ///     `inbox.list`, `session.transcript`).
    ///   - revision: the snapshot's rev; events at or below it are skipped.
    ///     Return nil for a snapshot without rev (a transcript, which
    ///     clients merge by seq).
    ///   - onConnect: runs on every new connection before the snapshot, e.g.
    ///     `notify.claim`, which ends with the connection.
    public static func live<Snapshot: Sendable>(
        socketPath: String,
        topics: [String],
        backoff: Backoff = Backoff(),
        onConnect: (@Sendable (SulkyClient) async throws -> Void)? = nil,
        snapshot: @escaping @Sendable (SulkyClient) async throws -> Snapshot,
        revision: @escaping @Sendable (Snapshot) -> Int?
    ) -> AsyncStream<FeedUpdate<Snapshot>> {
        let (stream, out) = AsyncStream<FeedUpdate<Snapshot>>.makeStream(bufferingPolicy: .unbounded)
        let task = Task {
            var delay = backoff.initial
            while !Task.isCancelled {
                let client = SulkyClient(socketPath: socketPath)
                // Every way out of this iteration closes the connection: a
                // cancelled feed must not leave its subscription behind.
                var stop = false
                do {
                    let version = try await client.connect()
                    out.yield(.connected(version))
                    let notes = try await client.notifications()
                    _ = try await client.call(SulkyMethods.subscribe, SubscribeParams(topics: topics))
                    try await onConnect?(client)
                    var snap = try await snapshot(client)
                    var rev = revision(snap)
                    out.yield(.snapshot(snap))
                    // Only a connection that got as far as a snapshot resets
                    // the backoff; one that drops right after accept keeps
                    // backing off.
                    delay = backoff.initial
                    for await note in notes {
                        guard let event = note.event else { continue }
                        if event.type == EventType.resync {
                            snap = try await snapshot(client)
                            rev = revision(snap)
                            out.yield(.snapshot(snap))
                            continue
                        }
                        if let rev, event.rev <= rev { continue }
                        out.yield(.event(event))
                    }
                    if Task.isCancelled {
                        stop = true
                    } else {
                        out.yield(.disconnected(.disconnected(reason: "the daemon closed the connection"), retryIn: delay))
                    }
                } catch is CancellationError {
                    stop = true
                } catch {
                    if Task.isCancelled {
                        stop = true
                    } else {
                        out.yield(.disconnected(SulkyError(error), retryIn: delay))
                    }
                }
                await client.close()
                if stop { break }
                do {
                    try await Task.sleep(for: delay)
                } catch {
                    break
                }
                delay = min(delay * 2, backoff.maximum)
            }
            out.finish()
        }
        out.onTermination = { _ in task.cancel() }
        return stream
    }

    /// The board: `status` as snapshot on topic `all`.
    public static func board(socketPath: String, extraTopics: [String] = [], backoff: Backoff = Backoff(),
                             onConnect: (@Sendable (SulkyClient) async throws -> Void)? = nil) -> AsyncStream<FeedUpdate<StatusResult>> {
        live(socketPath: socketPath, topics: [Topic.all] + extraTopics, backoff: backoff, onConnect: onConnect,
             snapshot: { try await $0.call(SulkyMethods.status) }, revision: { $0.rev })
    }

    /// One session: its transcript as snapshot, then `session.event` and the
    /// other events of the session. Entries continue after `last_seq`.
    public static func session(socketPath: String, id: String, limit: Int = 500, backoff: Backoff = Backoff()) -> AsyncStream<FeedUpdate<SessionTranscriptResult>> {
        live(socketPath: socketPath, topics: [Topic.sessionPrefix + id], backoff: backoff,
             snapshot: { try await $0.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: id, limit: limit)) },
             revision: { _ in nil })
    }
}
