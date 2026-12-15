package app.fullcontrol.data

/** A Windows PC the user has added. [fingerprint] is the SHA-256 of the agent's TLS certificate (lowercase hex). */
data class Pc(
    val id: String,
    val name: String,
    val host: String,
    val port: Int,
    val token: String,
    val fingerprint: String,
    /** A made-up PC for trying out the app: never contacts the network. */
    val demo: Boolean = false,
)
