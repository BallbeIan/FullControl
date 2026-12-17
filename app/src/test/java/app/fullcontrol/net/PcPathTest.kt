package app.fullcontrol.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PcPathTest {
    @Test fun addressesAreSortedByHowTheyAreReached() {
        assertEquals(PathKind.Local, PcPath.kind("192.168.1.20"))
        assertEquals(PathKind.Local, PcPath.kind("10.0.0.5"))
        assertEquals(PathKind.Local, PcPath.kind("172.20.1.1"))
        assertEquals(PathKind.Other, PcPath.kind("172.32.1.1"))
        assertEquals(PathKind.Vpn, PcPath.kind("100.101.102.103"))
        assertEquals(PathKind.Other, PcPath.kind("100.63.0.1"))
        assertEquals(PathKind.Other, PcPath.kind("100.128.0.1"))
        assertEquals(PathKind.Vpn, PcPath.kind("fd7a:115c:a1e0::1234"))
        assertEquals(PathKind.Vpn, PcPath.kind("desk.tail1234.ts.net"))
        assertEquals(PathKind.Local, PcPath.kind("desk.local"))
        assertEquals(PathKind.Other, PcPath.kind("8.8.8.8"))
        assertEquals(PathKind.Other, PcPath.kind("example.com"))
    }

    @Test fun theSentenceMatchesWhatThePhoneIsDoing() {
        val wifi = NetworkState(wifi = true)
        val wifiVpn = NetworkState(wifi = true, vpn = true)
        val mobile = NetworkState(mobile = true)
        val none = NetworkState()
        assertEquals("Direct, on the local network" to false, PcPath.describe("192.168.1.5", wifi))
        assertEquals("Through the VPN" to false, PcPath.describe("100.64.1.1", wifiVpn))
        assertTrue(PcPath.describe("100.64.1.1", wifi).second) // the VPN is off
        assertTrue(PcPath.describe("192.168.1.5", mobile).second) // not on the home network
        assertTrue(PcPath.describe("192.168.1.5", NetworkState(mobile = true, vpn = true)).second)
        assertEquals("No network" to true, PcPath.describe("192.168.1.5", none))
        assertFalse(none.connected)
        assertEquals("Not connected to a network", none.headline())
        assertEquals("Wi-Fi · no VPN", wifi.headline())
        assertEquals("Mobile data · VPN on", NetworkState(mobile = true, vpn = true).headline())
    }
}
