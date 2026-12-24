import Foundation
import Testing
@testable import SmindKit

struct RemoteAccessTests {
    @Test func aRelayLinkIsReadBeforeItIsUsed() throws {
        let print = String(repeating: "Ab", count: 32)
        let link = try RelayLink(" relay://relay.example.com:7443/home?secret=00ff&fingerprint=\(print)&method=socket\n")
        #expect(link.address == "relay.example.com:7443" && link.host == "home" && link.isSocket && link.fingerprint == print.lowercased())
        #expect(try RelayLink("relay://r.example/home?secret=ab").address == "r.example:443")
        for bad in ["", "https://r.example/home?secret=ab", "relay://r.example/?secret=ab", "relay://r.example/a/b?secret=ab", "relay://r.example/home", "relay://r.example/home?secret=abc",
                    "relay://r.example/home?secret=ab&secret=cd", "relay://r.example/home?secret=ab&x=1", "relay://u:p@r.example/home?secret=ab", "relay://r.example/home?secret=ab&method=tcp",
                    "relay://r.example/home?secret=ab#x", "relay://r.example/home?secret=ab&fingerprint=12"] {
            #expect(throws: RelayLink.Unreadable.self) { try RelayLink(bad) }
        }
    }

    @Test func onlyTheRiskyWayAsks() {
        #expect(ConfigSwitch.Key.plugins.warning(on: true) != nil && ConfigSwitch.Key.plugins.warning(on: false) == nil)
        #expect(ConfigSwitch.Key.automationsPaused.warning(on: false) != nil && ConfigSwitch.Key.automationsPaused.warning(on: true) == nil)
    }

    @Test func anOpenDaemonWithoutAPasswordIsNamed() throws {
        func state(_ json: String) throws -> Tailscale { try Wire.decoder().decode(Tailscale.self, from: Data(json.utf8)) }
        let on = try state(#"{"enabled":true,"state":"on","address":"100.1.2.3:4600","ip":null,"installed":true,"hasPassword":false,"connections":0,"locked":null,"canSet":true}"#)
        #expect(on.isUnguarded && on.url == "http://100.1.2.3:4600")
        let open = try state(#"{"enabled":false,"state":"off","address":null,"installed":false,"hasPassword":true,"connections":0,"locked":"main","canSet":true}"#)
        #expect(!open.isUnguarded && open.isOpenAnyway && open.url == nil)
    }
}
