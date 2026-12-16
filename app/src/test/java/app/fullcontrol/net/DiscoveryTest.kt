package app.fullcontrol.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DiscoveryTest {
    private val net24 = Discovery.Network("192.168.1.20", 24)

    @Test
    fun aSlash24HasEveryOtherAddressOnTheNetworkButNotTheNetworkOrBroadcast() {
        val c = Discovery.candidates(net24)
        assertEquals(253, c.size)
        assertFalse("192.168.1.20" in c)
        assertFalse("192.168.1.0" in c)
        assertFalse("192.168.1.255" in c)
        assertTrue("192.168.1.1" in c && "192.168.1.254" in c)
    }

    @Test
    fun bigNetworksAreCutDownToAFewHundredAddresses() {
        val c = Discovery.candidates(Discovery.Network("10.1.2.3", 8))
        assertEquals(1021, c.size) // a /22 around the device
        assertTrue(c.all { it.startsWith("10.1.") })
    }

    @Test
    fun onlyHomeNetworksAreScanned() {
        assertTrue(Discovery.isHomeAddress("192.168.0.5") && Discovery.isHomeAddress("10.0.0.7") && Discovery.isHomeAddress("172.16.3.4"))
        assertFalse(Discovery.isHomeAddress("100.101.102.103")) // Tailscale
        assertFalse(Discovery.isHomeAddress("172.32.0.1"))
        assertFalse(Discovery.isHomeAddress("8.8.8.8"))
    }

    @Test
    fun findsThePcByItsCertificateAndNotAnotherMachine() {
        val probed = java.util.concurrent.ConcurrentLinkedQueue<String>()
        val found = Discovery.find("abc123", listOf(net24)) { host ->
            probed += host
            when (host) {
                "192.168.1.77" -> "ABC123" // the PC at its new address
                "192.168.1.5" -> "ffff"    // some other machine that also answers
                else -> null
            }
        }
        assertEquals("192.168.1.77", found)
    }

    @Test
    fun returnsNullWhenNothingMatchesAndSkipsAddressesAlreadyTried() {
        val seen = java.util.concurrent.ConcurrentLinkedQueue<String>()
        val found = Discovery.find("abc", listOf(net24), except = setOf("192.168.1.9")) { seen += it; null }
        assertNull(found)
        assertFalse("192.168.1.9" in seen)
        assertEquals(252, seen.size)
    }

    @Test
    fun aProbeThatThrowsIsJustNoAnswer() {
        assertNull(Discovery.find("abc", listOf(net24)) { error("boom") })
    }
}
