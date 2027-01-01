import Foundation
import SulkyKit
import Testing

/// The API range rule, with the same cases as Go's TestCompatible.
struct APIRangeTests {
    @Test(arguments: [
        (1, 1, 1, 1, true),
        (1, 0, 1, 1, true),   // a daemon from before api_min, same API
        (2, 1, 1, 1, true),   // a newer daemon that still honours API 1
        (2, 2, 1, 1, false),  // a newer daemon that changed what API 1 meant
        (2, 0, 1, 1, false),  // a newer daemon from before api_min
        (1, 1, 2, 1, true),   // a newer client that still works with API 1
        (1, 1, 2, 2, false),  // a newer client that needs API 2
        (1, 0, 2, 2, false),
        (3, 2, 2, 2, true),
        (3, 3, 2, 1, false),
    ])
    func compatible(_ c: (Int, Int, Int, Int, Bool)) {
        #expect(APIRange.compatible(daemonAPI: c.0, daemonMin: c.1, client: c.2, clientMinDaemon: c.3) == c.4)
    }
}
