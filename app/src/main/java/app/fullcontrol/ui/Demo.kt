package app.fullcontrol.ui

import app.fullcontrol.control.DemoWorld
import app.fullcontrol.data.Pc
import app.fullcontrol.net.AgentInfo

private const val HOUR = 3600L
private const val DAY = 24 * HOUR

/** Made-up PCs, one per state the home screen can show. The state is chosen by [Pc.token]. */
fun demoPcs(): List<Pc> = listOf(
    demo("demo-1", "Gaming PC", "online-long"),
    demo("demo-2", "Office laptop", "online-short"),
    demo("demo-3", "Home server", "offline"),
    demo("demo-4", "Old desktop", "bad-token"),
    demo("demo-5", "Living room PC", "cert-changed"),
)

private fun demo(id: String, name: String, state: String) =
    Pc(id = id, name = name, host = "demo", port = 8443, token = state, fingerprint = "", demo = true)

fun demoStatus(pc: Pc): PcStatus = if (pc.id in DemoWorld.off) PcStatus.Offline else when (pc.token) {
    "online-long" -> PcStatus.Online(AgentInfo(pc.name, "windows", "amd64", "0.2", 3 * DAY + 4 * HOUR))
    "online-short" -> PcStatus.Online(AgentInfo(pc.name, "windows", "amd64", "0.2", 5 * HOUR + 12 * 60))
    "bad-token" -> PcStatus.BadToken
    "cert-changed" -> PcStatus.CertChanged
    else -> PcStatus.Offline
}
