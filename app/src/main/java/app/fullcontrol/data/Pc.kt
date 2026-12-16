package app.fullcontrol.data

/** A Windows PC the user has added. [fingerprint] is the SHA-256 of the agent's TLS certificate (lowercase hex). */
data class Pc(
    val id: String,
    val name: String,
    val host: String,
    val port: Int,
    val token: String,
    val fingerprint: String,
    /** Every address this PC has been seen at (and its name), tried when [host] stops answering. */
    val knownHosts: List<String> = emptyList(),
    /** A made-up PC for trying out the app: never contacts the network. */
)
