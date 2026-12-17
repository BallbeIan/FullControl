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
    }

    @Test fun greenAtHomeOrOnTheVpnRedOtherwise() {
        val wifi = NetworkState(wifi = true)
        assertEquals(Reach("Not connected to a network", false), NetworkState().reach(false))
        assertTrue(wifi.reach(true).good) // same network
        assertTrue(NetworkState(wifi = true, vpn = true).reach(false).good) // another network, VPN on
        assertTrue(NetworkState(mobile = true, vpn = true).reach(false).good)
        assertFalse(wifi.reach(false).good) // another Wi-Fi, no VPN
        assertFalse(NetworkState(mobile = true).reach(false).good)
        assertTrue(NetworkState(vpn = true).reach(false).good)
    }

    @Test fun sameNetworkMeansTheSameSubnetAsASavedPc() {
        val home = listOf("192.168.1.50" to 24)
        assertEquals(true, PcPath.onSameNetwork(listOf("192.168.1.20", "desk"), home))
        assertEquals(false, PcPath.onSameNetwork(listOf("192.168.1.20"), listOf("192.168.0.77" to 24))) // a café with the same kind of address
        assertEquals(false, PcPath.onSameNetwork(listOf("192.168.1.20"), emptyList())) // mobile data: no local address
        assertEquals(true, PcPath.onSameNetwork(listOf("100.64.0.5", "10.0.5.9"), listOf("10.0.4.2" to 22))) // /22 covers 10.0.4-7
        assertEquals(null, PcPath.onSameNetwork(listOf("100.64.0.5", "desk"), home)) // nothing local saved to compare with
    }
}
