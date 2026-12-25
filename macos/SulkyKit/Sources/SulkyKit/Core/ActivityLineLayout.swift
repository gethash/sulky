import CoreGraphics
import Foundation

/// The activity row's fixed geometry. Text is measured only when its content
/// or available room changes; animated layers share these baseline positions.
public struct ActivityLineLayout: Equatable, Sendable {
    public let display: CGRect
    public let word: CGRect
    public let dots: CGRect
    public let details: CGRect

    public static let dotsWidth = 15.5

    public static func wordRoom(width: Double, dots: Bool) -> Double {
        // The outer HStack leaves 10 points after the display and another
        // 10 before its trailing Spacer, even when that spacer is empty.
        max(0, width - DotGrid.activitySize.width - 20 - 2 - 8 - (dots ? dotsWidth + 3 : 0))
    }

    public init(width: Double, height: Double, wordWidth: Double, wordBaseline: Double,
                detailsWidth: Double, detailsHeight: Double, detailsBaseline: Double,
                dots: Bool, rightToLeft: Bool) {
        let wordWidth = min(max(0, wordWidth), Self.wordRoom(width: width, dots: dots))
        let baseline = max(wordBaseline, detailsBaseline, dots ? 3.5 : 0)
        let contentHeight = max(baseline - wordBaseline + 16, baseline - detailsBaseline + detailsHeight)
        let top = (height - contentHeight) / 2
        let start = DotGrid.activitySize.width + 10
        let afterWord = start + wordWidth
        let detailsStart = afterWord + (dots ? Self.dotsWidth + 3 : 0) + 8
        func rect(_ x: Double, _ y: Double, _ w: Double, _ h: Double) -> CGRect {
            CGRect(x: rightToLeft ? width - x - w : x, y: y, width: w, height: h)
        }
        display = rect(0, (height - DotGrid.activitySize.height) / 2,
                       DotGrid.activitySize.width, DotGrid.activitySize.height)
        word = rect(start, top + baseline - wordBaseline, wordWidth, 16)
        self.dots = rect(afterWord + 3, top + baseline - 3.5, dots ? Self.dotsWidth : 0, 3.5)
        details = rect(detailsStart, top + baseline - detailsBaseline,
                       min(max(0, detailsWidth), max(0, width - 12 - detailsStart)), detailsHeight)
    }
}

/// The activity host keeps no timer while invisible. A waiting row has only
/// its elapsed clock to update; running motion keeps its existing 30 fps.
public enum ActivityLineSchedule: Equatable, Sendable {
    case stopped, animated, seconds

    public static let frameInterval: TimeInterval = 1.0 / 30

    public init(shown: Bool, visible: Bool, waiting: Bool) {
        self = !shown || !visible ? .stopped : waiting ? .seconds : .animated
    }

    public var interval: TimeInterval? {
        switch self {
        case .stopped: nil
        case .animated: Self.frameInterval
        case .seconds: 1
        }
    }

    public static func nextSecond(after now: Date, started: Date) -> Date {
        let elapsed = now.timeIntervalSince(started)
        return started.addingTimeInterval(floor(elapsed) + 1)
    }
}
