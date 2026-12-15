package app.fullcontrol.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PairingLinkTest {
    private val token = "ab".repeat(32)
    private val fp = "CD".repeat(32)
    private fun link(extra: String = "") =
        "fullcontrol://pair?v=1&name=Tom%27s+PC+%26+more&host=192.168.1.5&host=100.101.102.103&port=8443&token=$token&fp=$fp$extra"

    @Test
    fun readsEverythingFromAValidLink() {
        val p = PairingLink.parse(link())!!
        assertEquals("Tom's PC & more", p.name)
        assertEquals(listOf("192.168.1.5", "100.101.102.103"), p.hosts)
        assertEquals(8443, p.port)
        assertEquals(token, p.token)
        assertEquals(fp.lowercase(), p.fingerprint)
    }

    @Test
    fun toleratesSurroundingWhitespace() {
        assertEquals(8443, PairingLink.parse("  ${link()}\n")!!.port)
    }

    @Test
    fun rejectsAnythingElse() {
        assertNull(PairingLink.parse("https://example.com/"))
        assertNull(PairingLink.parse("fullcontrol://other?x=1"))
        assertNull(PairingLink.parse("not a link at all"))
        assertNull(PairingLink.parse("fullcontrol://pair"))
        assertNull(PairingLink.parse(link().replace(token, "short")))              // token must be 64 hex characters
        assertNull(PairingLink.parse(link().replace(fp, "zz".repeat(32))))         // so must the fingerprint
        assertNull(PairingLink.parse(link().replace("port=8443", "port=99999")))
        assertNull(PairingLink.parse(link().replace("port=8443", "port=abc")))
        assertNull(PairingLink.parse(link().replace("&host=192.168.1.5&host=100.101.102.103", "")))  // no address
    }
}
