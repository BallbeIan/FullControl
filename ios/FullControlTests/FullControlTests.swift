import XCTest
@testable import FullControl

final class PairingLinkTests: XCTestCase {
    let token = String(repeating: "A1", count: 32)
    let fp = String(repeating: "0F", count: 32)

    func testParsesAnAgentCode() throws {
        let link = try XCTUnwrap(PairingLink.parse("FC1/\(token)/\(fp)/8443/192.168.1.5/DESKTOP-ABC"))
        XCTAssertEqual(link.port, 8443)
        XCTAssertEqual(link.hosts, ["192.168.1.5", "desktop-abc"])
        XCTAssertEqual(link.token, token.lowercased())
        XCTAssertEqual(link.fingerprint, fp.lowercased())
    }

    func testRejectsAnythingElse() {
        XCTAssertNil(PairingLink.parse("https://example.com"))
        XCTAssertNil(PairingLink.parse("FC1/short/short/8443/host"))
        XCTAssertNil(PairingLink.parse("FC1/\(token)/\(fp)/0/host"))
        XCTAssertNil(PairingLink.parse("FC1/\(token)/\(fp)/8443"))
        XCTAssertNil(PairingLink.parse("FC1/\(token)/\(fp)/8443/ho st"))
        XCTAssertNil(PairingLink.parse("FC1/\(token)/\(fp)/70000/host"))
    }
}

final class TypingTests: XCTestCase {
    func testTypingALetterSendsJustThatLetter() { XCTAssertEqual(typingDiff("ab", "abc"), "c") }
    func testDeletingSendsBackspaces() { XCTAssertEqual(typingDiff("abc", "ab"), "\u{8}") }
    func testReplacingAWordSendsTheMinimum() { XCTAssertEqual(typingDiff("teh", "the"), "\u{8}\u{8}he") }
    func testNoChange() { XCTAssertEqual(typingDiff("same", "same"), "") }
    func testEmoji() { XCTAssertEqual(typingDiff("a😀", "a"), "\u{8}") }
}

final class FrameProtocolTests: XCTestCase {
    private func u16(_ v: Int) -> [UInt8] { [UInt8(v >> 8 & 255), UInt8(v & 255)] }
    private func u32(_ v: Int) -> [UInt8] { u16(v >> 16) + u16(v & 0xFFFF) }
    private func packet(_ w: Int, _ h: Int, tiles: [(Int, Int, Int, Int, [UInt8])] = []) -> [UInt8] {
        var b = Array("FCT1".utf8) + u16(w) + u16(h) + u16(tiles.count)
        for t in tiles { b += u16(t.0) + u16(t.1) + u16(t.2) + u16(t.3) + u32(t.4.count) + t.4 }
        return b
    }
    private let jpeg: [UInt8] = [0xFF, 0xD8, 1, 2, 3, 4, 5, 6, 7, 8, 9]

    func testReadsTiles() throws {
        let p = try XCTUnwrap(FrameProtocol.parse(packet(640, 360, tiles: [(16, 32, 16, 16, [1, 2, 3])])))
        XCTAssertEqual(p.width, 640)
        XCTAssertEqual(p.tiles.count, 1)
        XCTAssertEqual(p.tiles[0].x, 16)
        XCTAssertEqual(p.tiles[0].length, 3)
    }

    func testHeartbeatHasNoTiles() { XCTAssertEqual(FrameProtocol.parse(packet(640, 360))?.tiles.count, 0) }

    func testCutShortOrOutOfBoundsPacketsAreRejected() {
        let good = packet(640, 360, tiles: [(0, 0, 16, 16, [1, 2, 3])])
        XCTAssertNil(FrameProtocol.parse(Array(good.dropLast())))
        XCTAssertNil(FrameProtocol.parse(packet(640, 360, tiles: [(630, 0, 16, 16, [1])])))
    }

    func testStamp() {
        let stamped = Array("FCT2".utf8) + u32(1234) + jpeg
        XCTAssertTrue(FrameProtocol.isStamped(stamped))
        XCTAssertEqual(FrameProtocol.stampMillis(stamped), 1234)
        XCTAssertEqual(FrameProtocol.unstamped(stamped), jpeg)
        XCTAssertTrue(FrameProtocol.isWhole(stamped))
        XCTAssertFalse(FrameProtocol.isWhole(Array("FCT2".utf8) + u32(5) + packet(640, 360)))
    }

    func testAWholePictureMakesQueuedMessagesBeforeItObsolete() {
        let q = ScreenQueue()
        let a = packet(640, 360, tiles: [(0, 0, 16, 16, [1])]), b = packet(640, 360, tiles: [(16, 0, 16, 16, [2])])
        q.push(a); q.push(jpeg); q.push(b)
        XCTAssertEqual(q.pop(), jpeg)
        XCTAssertEqual(q.pop(), b)
        XCTAssertNil(q.pop())
    }

    func testPartialUpdatesAreNeverDroppedOnTheirOwn() {
        let q = ScreenQueue()
        for i in 0..<50 { q.push(packet(640, 360, tiles: [(0, 0, 16, 16, [UInt8(i)])])) }
        XCTAssertEqual(q.count, 50)
    }
}

final class AssemblerTests: XCTestCase {
    /// A solid-colour JPEG made with ImageIO.
    private func jpeg(width: Int, height: Int, red: CGFloat, green: CGFloat, blue: CGFloat) -> [UInt8] {
        let ctx = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                            bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
        ctx.setFillColor(red: red, green: green, blue: blue, alpha: 1)
        ctx.fill(CGRect(x: 0, y: 0, width: width, height: height))
        let data = NSMutableData()
        let dest = CGImageDestinationCreateWithData(data, "public.jpeg" as CFString, 1, nil)!
        CGImageDestinationAddImage(dest, ctx.makeImage()!, [kCGImageDestinationLossyCompressionQuality: 1.0] as CFDictionary)
        CGImageDestinationFinalize(dest)
        return [UInt8](data as Data)
    }

    private func pixel(_ image: CGImage, _ x: Int, _ y: Int) -> (Int, Int, Int) {
        var px = [UInt8](repeating: 0, count: 4)
        let ctx = CGContext(data: &px, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpaceCreateDeviceRGB(),
                            bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
        ctx.draw(image, in: CGRect(x: -x, y: -(image.height - 1 - y), width: image.width, height: image.height))
        return (Int(px[0]), Int(px[1]), Int(px[2]))
    }

    private func u16(_ v: Int) -> [UInt8] { [UInt8(v >> 8 & 255), UInt8(v & 255)] }

    func testATileLandsWhereItBelongs() throws {
        let a = FrameAssembler()
        XCTAssertTrue(a.apply(jpeg(width: 64, height: 64, red: 0, green: 0, blue: 1)))   // whole picture, blue
        let tile = jpeg(width: 16, height: 16, red: 1, green: 0, blue: 0)                // red tile at the top left
        var p = Array("FCT1".utf8) + u16(64) + u16(64) + u16(1) + u16(0) + u16(0) + u16(16) + u16(16)
        p += [0, 0, UInt8(tile.count >> 8 & 255), UInt8(tile.count & 255)] + tile
        XCTAssertTrue(a.apply(p))
        let image = try XCTUnwrap(a.snapshot())
        let topLeft = pixel(image, 4, 4), elsewhere = pixel(image, 40, 40)
        XCTAssertGreaterThan(topLeft.0, 200); XCTAssertLessThan(topLeft.2, 60)           // red at the top (not the bottom) left
        XCTAssertGreaterThan(elsewhere.2, 200); XCTAssertLessThan(elsewhere.0, 60)       // blue everywhere else
        XCTAssertGreaterThan(pixel(image, 4, 60).2, 200)                                   // bottom left is still blue
    }

    func testATilePacketBeforeAnyPictureIsIgnored() {
        let a = FrameAssembler()
        let p = Array("FCT1".utf8) + u16(64) + u16(64) + u16(0)
        XCTAssertFalse(a.apply(p))
        XCTAssertNil(a.snapshot())
    }
}

final class PinningTests: XCTestCase {
    func testSha256Hex() {
        XCTAssertEqual(sha256Hex(Data("abc".utf8)), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
    }

    func testStoreKeepsTokenOutOfDefaults() {
        let defaults = UserDefaults(suiteName: "fc-test-\(UUID().uuidString)")!
        let store = PcStore(defaults: defaults, service: "app.fullcontrol.ios.tests.\(UUID().uuidString)")
        let pc = Pc(id: "1", name: "Desk", host: "10.0.0.2", port: 8443, token: String(repeating: "a", count: 64), fingerprint: String(repeating: "b", count: 64))
        store.save([pc])
        // the list itself never holds the token (it is in the Keychain, or in a separate private entry if the Keychain refuses)
        XCTAssertFalse(String(decoding: defaults.data(forKey: "pcs") ?? Data(), as: UTF8.self).contains(pc.token))
        XCTAssertEqual(store.load().first, pc)
        store.save([])
        XCTAssertTrue(store.load().isEmpty)
    }
}

final class DiscoveryTests: XCTestCase {
    let net24 = Discovery.Network(address: "192.168.1.20", prefix: 24)

    func testASlash24HasEveryOtherAddressButNotTheNetworkOrBroadcast() {
        let c = Discovery.candidates(net24)
        XCTAssertEqual(c.count, 253)
        XCTAssertFalse(c.contains("192.168.1.20"))
        XCTAssertFalse(c.contains("192.168.1.0"))
        XCTAssertFalse(c.contains("192.168.1.255"))
        XCTAssertTrue(c.contains("192.168.1.1") && c.contains("192.168.1.254"))
    }

    func testBigNetworksAreCutDown() {
        let c = Discovery.candidates(Discovery.Network(address: "10.1.2.3", prefix: 8))
        XCTAssertEqual(c.count, 1021)
        XCTAssertTrue(c.allSatisfy { $0.hasPrefix("10.1.") })
    }

    func testOnlyHomeNetworksAreScanned() {
        XCTAssertTrue(Discovery.isHomeAddress("192.168.0.5") && Discovery.isHomeAddress("10.0.0.7") && Discovery.isHomeAddress("172.16.3.4"))
        XCTAssertFalse(Discovery.isHomeAddress("100.101.102.103"))
        XCTAssertFalse(Discovery.isHomeAddress("172.32.0.1"))
        XCTAssertFalse(Discovery.isHomeAddress("8.8.8.8"))
    }

    func testFindsThePcByItsCertificateNotAnotherMachine() async {
        let found = await Discovery.find(fingerprint: "abc123", networks: [net24]) { host in
            host == "192.168.1.77" ? "ABC123" : (host == "192.168.1.5" ? "ffff" : nil)
        }
        XCTAssertEqual(found, "192.168.1.77")
    }

    func testNothingMatchingGivesNil() async {
        let found = await Discovery.find(fingerprint: "abc", networks: [net24], except: ["192.168.1.9"]) { _ in nil }
        XCTAssertNil(found)
    }
}

final class WakeOnLanTests: XCTestCase {
    func testParsesHardwareAddresses() {
        XCTAssertEqual(WakeOnLan.parseMac("0a:1b:2c:3d:4e:5f"), [0x0A, 0x1B, 0x2C, 0x3D, 0x4E, 0x5F])
        XCTAssertEqual(WakeOnLan.parseMac("0A-1B-2C-3D-4E-5F"), [0x0A, 0x1B, 0x2C, 0x3D, 0x4E, 0x5F])
        XCTAssertNil(WakeOnLan.parseMac("0a:1b:2c"))
        XCTAssertNil(WakeOnLan.parseMac("zz:1b:2c:3d:4e:5f"))
        XCTAssertNil(WakeOnLan.parseMac(""))
    }

    func testTheMagicPacketIsSixFFsThenTheAddressSixteenTimes() {
        let mac: [UInt8] = [1, 2, 3, 4, 5, 6]
        let p = WakeOnLan.magicPacket(mac)
        XCTAssertEqual(p.count, 102)
        XCTAssertEqual(Array(p[0..<6]), [UInt8](repeating: 0xFF, count: 6))
        for i in 0..<16 { XCTAssertEqual(Array(p[(6 + i * 6)..<(12 + i * 6)]), mac) }
    }

    func testBroadcastAddressesAndTargets() {
        XCTAssertEqual(WakeOnLan.broadcast(of: .init(address: "192.168.1.20", prefix: 24)), "192.168.1.255")
        XCTAssertEqual(WakeOnLan.broadcast(of: .init(address: "10.0.2.9", prefix: 23)), "10.0.3.255")
        XCTAssertEqual(WakeOnLan.targets([.init(address: "192.168.1.20", prefix: 24)]), ["255.255.255.255", "192.168.1.255"])
        XCTAssertEqual(WakeOnLan.targets([]), ["255.255.255.255"])
    }
}
