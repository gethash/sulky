import Foundation
import UserNotifications
@testable import Sulky

/// A Notification Center that records instead of posting: what the app
/// would have shown, with which buttons, and what it took away.
final class RecordingCenter: NotificationCenterLike {
    var status: UNAuthorizationStatus
    private(set) var requests: [UNNotificationRequest] = []
    private(set) var removed: [String] = []
    private(set) var categories: Set<UNNotificationCategory> = []
    private(set) var delegateSet = false

    init(status: UNAuthorizationStatus = .notDetermined) {
        self.status = status
    }

    func setDelegate(_ delegate: UNUserNotificationCenterDelegate?) { delegateSet = delegate != nil }
    func authorizationStatus() async -> UNAuthorizationStatus { status }
    func add(_ request: UNNotificationRequest) async throws { requests.append(request) }
    func removeDelivered(ids: [String]) { removed += ids }
    func setCategories(_ categories: Set<UNNotificationCategory>) { self.categories = categories }

    /// The last request for a session, as the banner would show it.
    func last(session id: String) -> UNNotificationRequest? { requests.last { $0.identifier == "session:" + id } }

    /// The action titles of a request's category, in the banner's order.
    func buttons(of request: UNNotificationRequest) -> [String] {
        categories.first { $0.identifier == request.content.categoryIdentifier }?.actions.map(\.title) ?? []
    }
}
