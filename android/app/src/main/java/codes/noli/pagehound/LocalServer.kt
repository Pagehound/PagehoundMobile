package codes.noli.pagehound

import java.net.InetAddress
import java.net.URI
import java.net.UnknownHostException

// Run before opening a socket. Never use multicast DNS for .local until
// Android has approved local access. Ordinary DNS can also return a LAN IP.
internal fun localServer(
    input: String,
    resolve: (String) -> Array<InetAddress> = InetAddress::getAllByName,
): Boolean {
    val address = input.trim()
    val url =
        runCatching { URI(if (address.contains("://")) address else "https://$address") }
            .getOrNull() ?: return false
    if (
        !url.scheme.equals("https", true) ||
            url.userInfo != null ||
            url.path !in listOf("", "/") ||
            url.fragment != null ||
            url.query != null
    )
        return false
    val host = url.host?.trim('[', ']')?.trimEnd('.')?.lowercase() ?: return false
    if (host == "localhost" || host == "::1" || host == "127.0.0.1") return false
    if (host.endsWith(".local") || host.endsWith(".home.arpa") || ('.' !in host && ':' !in host))
        return true
    return try {
        resolve(host).any { ip ->
            val bytes = ip.address
            !ip.isLoopbackAddress &&
                (ip.isSiteLocalAddress ||
                    ip.isLinkLocalAddress ||
                    bytes.size == 16 && (bytes[0].toInt() and 0xfe) == 0xfc)
        }
    } catch (_: UnknownHostException) {
        false
    }
}
