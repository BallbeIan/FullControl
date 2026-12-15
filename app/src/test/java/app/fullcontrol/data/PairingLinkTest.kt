package app.fullcontrol.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PairingLinkTest {
    private val token = "AB".repeat(32)
    private val fp = "CD".repeat(32)
    private val code = "FC1/$token/$fp/8443/192.168.1.5/100.101.102.103"

    @Test
    fun readsEverythingFromAValidCode() {
        val p = PairingLink.parse(code)!!
        assertEquals(listOf("192.168.1.5", "100.101.102.103"), p.hosts)
        assertEquals(8443, p.port)
        assertEquals(token.lowercase(), p.token) // the agent compares tokens as lower-case hex
        assertEquals(fp.lowercase(), p.fingerprint)
    }

    @Test
    fun acceptsOneAddressAndSurroundingWhitespace() {
        assertEquals(listOf("10.0.0.2"), PairingLink.parse("  FC1/$token/$fp/9000/10.0.0.2\n")!!.hosts)
    }

    @Test
    fun hostNamesComeOutLowerCase() {
        assertEquals(listOf("my-pc.tailnet.ts.net"), PairingLink.parse("FC1/$token/$fp/8443/MY-PC.TAILNET.TS.NET")!!.hosts)
    }

    @Test
    fun rejectsAnythingElse() {
        assertNull(PairingLink.parse("https://example.com/"))
        assertNull(PairingLink.parse("not a code at all"))
        assertNull(PairingLink.parse("FC1"))
        assertNull(PairingLink.parse("FC2/$token/$fp/8443/10.0.0.2"))
        assertNull(PairingLink.parse("FC1/$token/$fp/8443"))                       // no address
        assertNull(PairingLink.parse(code.replace(token, "SHORT")))                // token must be 64 hex characters
        assertNull(PairingLink.parse(code.replace(fp, "ZZ".repeat(32))))           // so must the fingerprint
        assertNull(PairingLink.parse(code.replace("/8443/", "/99999/")))
        assertNull(PairingLink.parse(code.replace("/8443/", "/abc/")))
        assertNull(PairingLink.parse("$code/bad host"))
    }
}
