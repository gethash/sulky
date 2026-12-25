import AppKit
import Darwin
import Foundation
import SulkyKit
import SwiftUI
import Testing
@testable import Sulky

/// The AppKit activity host owns its images and timer, independently of
/// the transcript's layout. The opt-in profile keeps one visible row alive
/// without a daemon so its rendering can be compared on the same machine.
@Suite(.serialized) @MainActor
struct ActivityHostTests {
    static func inputs(now: Date = Date(), waiting: Bool = false) -> ActivityAnimation.Inputs {
        ActivityAnimation.Inputs(
            activity: .init(what: "Running %@", argument: "npm test",
                            turnStarted: now.addingTimeInterval(-60), tools: 4,
                            lastOutput: now, waitingForYou: waiting),
            escCancels: true, shown: true, reduceMotion: false, fixedTime: nil,
            colorScheme: .dark, font: nil, layoutDirection: .leftToRight,
            locale: Locale(identifier: "en_US"))
    }

    static func host(_ inputs: ActivityAnimation.Inputs, width: CGFloat = 760) -> (ActivityLineHost.Host, NSWindow) {
        let host = ActivityLineHost.Host(inputs: inputs)
        let rect = CGRect(x: 0, y: 0, width: width, height: 20)
        let window = NSWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.backgroundColor = .black
        window.setFrameOrigin(NSPoint(x: 20, y: 20))
        window.contentView = host
        host.frame = rect
        window.orderFrontRegardless()
        host.layoutSubtreeIfNeeded()
        host.displayIfNeeded()
        return (host, window)
    }

    static func cpuSeconds() -> Double {
        var usage = rusage()
        getrusage(RUSAGE_SELF, &usage)
        return Double(usage.ru_utime.tv_sec + usage.ru_stime.tv_sec)
            + Double(usage.ru_utime.tv_usec + usage.ru_stime.tv_usec) / 1_000_000
    }

    @Test func drawsAnActivityImage() {
        let (host, window) = Self.host(Self.inputs())
        defer { host.stop(); window.close() }
        host.draw(at: Date())
        #expect((host.layer?.sublayers?.filter { $0.contents != nil }.count ?? 0) >= 2)
        #expect(host.bounds.height == 20)
    }

    @Test func settledFramesReuseTextUntilTheClockChanges() {
        let now = Date(timeIntervalSinceReferenceDate: 820_000_000)
        let (host, window) = Self.host(Self.inputs(now: now))
        defer { host.stop(); window.close() }
        host.draw(at: now)
        let initial = host.textRenders
        for i in 1...29 { host.draw(at: now.addingTimeInterval(Double(i) / 30)) }
        #expect(host.textRenders == initial, "Motion-only frames must reuse the word and metadata images")
        host.draw(at: now.addingTimeInterval(1))
        #expect(host.textRenders == initial + 1, "Only metadata changes at the next second")
        #expect(host.cachedTextCount == 2)
    }

    @Test func newOutputKeepsSettledTextCached() {
        let now = Date(timeIntervalSinceReferenceDate: 820_000_000)
        var inputs = Self.inputs(now: now)
        let (host, window) = Self.host(inputs)
        defer { host.stop(); window.close() }
        host.draw(at: now)
        let initial = host.textRenders
        inputs.activity.lastOutput = now.addingTimeInterval(0.1)
        host.apply(inputs)
        host.draw(at: now.addingTimeInterval(0.1))
        #expect(host.textRenders == initial)
    }

    @Test(arguments: ["font", "locale", "direction", "scheme", "contrast"])
    func textEnvironmentChangesInvalidateTheCache(_ change: String) {
        let now = Date(timeIntervalSinceReferenceDate: 820_000_000)
        var inputs = Self.inputs(now: now)
        let (host, window) = Self.host(inputs)
        defer { host.stop(); window.close() }
        host.draw(at: now)
        let initial = host.textRenders
        switch change {
        case "font": inputs.font = .system(size: 16)
        case "locale": inputs.locale = Locale(identifier: "de_DE")
        case "direction": inputs.layoutDirection = .rightToLeft
        case "scheme": inputs.colorScheme = .light
        default: inputs.contrast = .increased
        }
        host.apply(inputs)
        host.draw(at: now)
        #expect(host.textRenders == initial + 2)
        #expect(host.cachedTextCount == 2)
    }

    @Test func widthAndBackingChangesInvalidateText() {
        let now = Date(timeIntervalSinceReferenceDate: 820_000_000)
        let (host, window) = Self.host(Self.inputs(now: now))
        defer { host.stop(); window.close() }
        host.draw(at: now)
        let initial = host.textRenders
        host.frame.size.width = 220
        host.draw(at: now)
        #expect(host.textRenders == initial + 2)
        let resized = host.textRenders
        host.viewDidChangeBackingProperties()
        host.draw(at: now)
        #expect(host.textRenders == resized + 2)
        #expect(host.cachedTextCount == 2)
    }

    @Test func waitingChangesTheWordsTruncationRoom() throws {
        let now = Date(timeIntervalSinceReferenceDate: 820_000_000)
        var inputs = Self.inputs(now: now)
        inputs.activity.argument = String(repeating: "long-path/", count: 20)
        let (host, window) = Self.host(inputs, width: 220)
        defer { host.stop(); window.close() }
        host.draw(at: now)
        let runningWidth = try #require(host.layer?.sublayers?[1].frame.width)
        inputs.activity.waitingForYou = true
        host.apply(inputs)
        host.draw(at: now)
        let waitingWidth = try #require(host.layer?.sublayers?[1].frame.width)
        #expect(waitingWidth > runningWidth, "Hiding the dots gives the truncated word more room")
    }

    @Test func rightToLeftTruncatedWordsKeepTheirLeadingEdge() throws {
        let now = Date(timeIntervalSinceReferenceDate: 820_000_000)
        var inputs = Self.inputs(now: now, waiting: true)
        inputs.activity.argument = "src/cart/a-very-long-file-name.swift"
        inputs.layoutDirection = .rightToLeft
        let (host, window) = Self.host(inputs, width: 220)
        defer { host.stop(); window.close() }
        host.draw(at: now)
        let word = try #require(host.layer?.sublayers?[1])
        let padding = CGFloat(8)
        #expect(abs(word.frame.maxX - (220 - DotGrid.activitySize.width - 10 + padding)) < 0.01)
    }

    @Test func transitionsAndRepeatedUpdatesKeepOnlyCurrentImages() {
        let now = Date(timeIntervalSinceReferenceDate: 820_000_000)
        var inputs = Self.inputs(now: now)
        let (host, window) = Self.host(inputs)
        defer { host.stop(); window.close() }
        host.draw(at: now)
        for i in 1...20 {
            let start = now.addingTimeInterval(Double(i) * 2)
            inputs.activity.argument = "npm test --case=\(i)"
            host.apply(inputs)
            host.draw(at: start)
            for frame in 1...16 {
                host.draw(at: start.addingTimeInterval(Double(frame) / 30))
                #expect(host.cachedTextCount <= 3)
            }
            #expect(host.cachedTextCount == 2)
        }
        host.stop()
        #expect(host.cachedTextCount == 0)
        #expect(!host.isTicking)
        host.draw(at: now)
        #expect(host.cachedTextCount == 0, "A late display callback cannot resurrect dismantled images")
    }

    @Test func hiddenAndDetachedHostsStopAndReleaseTheirImages() {
        let (host, window) = Self.host(Self.inputs())
        defer { host.stop(); window.close() }
        host.isHidden = true
        #expect(!host.isTicking)
        host.draw(at: Date())
        #expect(host.cachedTextCount > 0)
        window.contentView = nil
        #expect(!host.isTicking)
        #expect(host.cachedTextCount == 0)
    }

    @Test func aHostWithNoVisibleWindowDoesNotTick() {
        let host = ActivityLineHost.Host(inputs: Self.inputs())
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 760, height: 20),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        defer { host.stop(); window.close() }
        window.contentView = host
        host.frame.size = CGSize(width: 760, height: 20)
        #expect(!host.isTicking)
        window.orderOut(nil)
        #expect(!host.isTicking)
    }

    @Test(arguments: [false, true])
    func aRowOutsideTheScrollViewportDoesNotTick(_ waiting: Bool) {
        let host = ActivityLineHost.Host(inputs: Self.inputs(waiting: waiting))
        let scroll = NSScrollView(frame: CGRect(x: 0, y: 0, width: 760, height: 100))
        print("ACTIVITY_CLIP bounds notifications default=\(scroll.contentView.postsBoundsChangedNotifications) waiting=\(waiting)")
        let document = NSView(frame: CGRect(x: 0, y: 0, width: 760, height: 1000))
        document.addSubview(host)
        host.frame = CGRect(x: 0, y: 900, width: 760, height: 20)
        scroll.documentView = document
        scroll.contentView.scroll(to: .zero)
        let window = NSWindow(contentRect: scroll.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        defer { host.stop(); window.close() }
        window.setFrameOrigin(NSPoint(x: 80, y: 160))
        window.contentView = scroll
        let exercisingResume = ProcessInfo.processInfo.environment["SULKY_ACTIVITY_PROFILE"] == "1"
        if exercisingResume { window.orderFrontRegardless() }
        #expect(host.visibleRect.isEmpty)
        #expect(!host.isTicking)
        // Resuming needs an awake, unoccluded display, just like the
        // opt-in profile. The initial offscreen policy runs headlessly too.
        guard exercisingResume else { return }

        func wait(_ condition: () -> Bool) -> Bool {
            let deadline = AwakeDeadline(seconds: 3)
            while !condition() {
                if deadline.passed { return false }
                RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            }
            return true
        }
        func move(to point: NSPoint) {
            scroll.contentView.scroll(to: point)
            scroll.reflectScrolledClipView(scroll.contentView)
        }
        move(to: NSPoint(x: 0, y: 900))
        #expect(wait { !host.visibleRect.isEmpty && host.isTicking && host.renders > 0 })
        #expect(host.tickInterval == (waiting ? 1 : ActivityLineSchedule.frameInterval))
        move(to: .zero)
        #expect(wait { host.visibleRect.isEmpty && !host.isTicking })
        let before = host.renders
        move(to: NSPoint(x: 0, y: 900))
        #expect(wait { !host.visibleRect.isEmpty && host.isTicking && host.renders > before },
                "Scrolling back resumes painting without any new activity inputs")
        #expect(host.tickInterval == (waiting ? 1 : ActivityLineSchedule.frameInterval))
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["SULKY_ACTIVITY_SNAPSHOTS"] != nil))
    func compareTheLayerHostWithTheSwiftUIReference() throws {
        let destination = try #require(ProcessInfo.processInfo.environment["SULKY_ACTIVITY_SNAPSHOTS"])
        let directory = URL(fileURLWithPath: destination)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let now = Date()
        for width in [CGFloat(220), 760] {
            for theme in Renderer.Theme.allCases {
                for german in [false, true] {
                    for rtl in [false, true] {
                        var inputs = Self.inputs(now: now, waiting: true)
                        inputs.activity.what = german ? "Bearbeitet %@" : "Editing %@"
                        inputs.activity.argument = "src/cart/a-very-long-file-name.swift"
                        inputs.locale = Locale(identifier: german ? "de_DE" : "en_US")
                        inputs.colorScheme = theme == .dark || theme == .darkHC ? .dark : .light
                        inputs.contrast = theme == .darkHC || theme == .lightHC ? .increased : .standard
                        inputs.layoutDirection = rtl ? .rightToLeft : .leftToRight
                        let (host, window) = Self.host(inputs, width: width)
                        defer { host.stop(); window.close() }
                        window.appearance = theme.appearance
                        host.appearance = theme.appearance
                        host.draw(at: now)
                        host.needsDisplay = false
                        let bitmap = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                        host.cacheDisplay(in: host.bounds, to: bitmap)
                        let name = "\(Int(width))-\(theme.rawValue)-\(german ? "de" : "en")-\(rtl ? "rtl" : "ltr")"
                        let actual = try #require(bitmap.representation(using: .png, properties: [:]))
                        try actual.write(to: directory.appendingPathComponent(name + "-host.png"))
                        let renderer = ImageRenderer(content:
                            ActivityAnimation.block(inputs, ticker: ActivityTicker(), now: now, animated: false)
                                .frame(width: width, height: 20))
                        renderer.scale = window.backingScaleFactor
                        var reference: CGImage?
                        theme.appearance?.performAsCurrentDrawingAppearance { reference = renderer.cgImage }
                        let image = try #require(reference)
                        let expected = try #require(NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]))
                        try expected.write(to: directory.appendingPathComponent(name + "-reference.png"))
                    }
                }
            }
        }
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["SULKY_ACTIVITY_PROFILE"] == "1"))
    func waitingRowTicksOnceASecond() throws {
        let (host, window) = Self.host(Self.inputs(waiting: true))
        defer { host.stop(); window.close() }
        let deadline = Date().addingTimeInterval(2)
        while !host.isTicking, Date() < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        try #require(host.isTicking, "The opt-in profile needs a visible, unoccluded display")
        #expect(host.tickInterval == 1)
        host.isHidden = true
        #expect(!host.isTicking)
        host.isHidden = false
        #expect(host.tickInterval == 1)
    }

    static func resourceUse() -> (footprint: UInt64, interrupts: UInt64, idleWakeups: UInt64) {
        var vm = task_vm_info_data_t()
        var vmCount = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<integer_t>.size)
        let vmResult = withUnsafeMutablePointer(to: &vm) { pointer in
            pointer.withMemoryRebound(to: integer_t.self, capacity: Int(vmCount)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &vmCount)
            }
        }
        var power = task_power_info_data_t()
        var powerCount = mach_msg_type_number_t(MemoryLayout<task_power_info_data_t>.size / MemoryLayout<integer_t>.size)
        let powerResult = withUnsafeMutablePointer(to: &power) { pointer in
            pointer.withMemoryRebound(to: integer_t.self, capacity: Int(powerCount)) {
                task_info(mach_task_self_, task_flavor_t(TASK_POWER_INFO), $0, &powerCount)
            }
        }
        #expect(vmResult == KERN_SUCCESS)
        #expect(powerResult == KERN_SUCCESS)
        return (UInt64(vm.phys_footprint), UInt64(power.task_interrupt_wakeups), UInt64(power.task_platform_idle_wakeups))
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["SULKY_ACTIVITY_PROFILE"] == "1"))
    func visibleActivityProfile() throws {
        let environment = ProcessInfo.processInfo.environment
        let runs = min(10, max(1, Int(environment["SULKY_ACTIVITY_PROFILE_RUNS"] ?? "") ?? 3))
        let requested = Double(environment["SULKY_ACTIVITY_PROFILE_SECONDS"] ?? "") ?? 60
        let seconds = requested.isFinite ? min(600, max(1, requested)) : 60
        for run in 1...runs {
            let (host, window) = Self.host(Self.inputs())
            defer { host.stop(); window.close() }
            RunLoop.main.run(until: Date().addingTimeInterval(2))
            try #require(host.isTicking, "The opt-in profile needs a visible, unoccluded display")
            let start = Date()
            let cpu = Self.cpuSeconds()
            let resources = Self.resourceUse()
            let renders = host.renders
            let texts = host.textRenders
            print("ACTIVITY_PROFILE begin run=\(run) pid=\(getpid()) width=760 appearance=dark seconds=\(seconds) footprint=\(resources.footprint)")
            RunLoop.main.run(until: start.addingTimeInterval(seconds))
            let wall = Date().timeIntervalSince(start)
            let used = Self.cpuSeconds() - cpu
            let after = Self.resourceUse()
            let rendered = host.renders - renders
            let rasterized = host.textRenders - texts
            print(String(format: "ACTIVITY_PROFILE end run=%d wall=%.3f cpu_seconds=%.3f cpu_percent=%.2f", run, wall, used, 100 * used / wall))
            print("ACTIVITY_RESOURCES run=\(run) footprint=\(after.footprint) interrupt_wakeups=\(after.interrupts - resources.interrupts) idle_wakeups=\(after.idleWakeups - resources.idleWakeups) frames=\(rendered) text_renders=\(rasterized)")
            #expect(host.isTicking)
            #expect(rendered >= Int(seconds * 15), "CPU comparisons require actual animation work")
            #expect(rasterized <= Int(ceil(seconds)) + 10, "A stable row should rasterize metadata only on second boundaries")
        }
    }
}
