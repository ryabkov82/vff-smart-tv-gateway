package com.vpnforfriends.gateway.compatibility

/**
 * Selects a physical Wi-Fi IPv4 address from observed networks.
 *
 * VPN networks on Android 12+ may inherit the underlying Wi-Fi transport and
 * therefore look like Wi-Fi. Selection uses transport and VPN capabilities,
 * not IP ranges: 10.0.0.0/8, 172.16.0.0/12 and 192.168.0.0/16 are valid LAN
 * addresses on physical interfaces.
 */
data class ObservedNetwork(
    val hasWifiTransport: Boolean,
    val hasVpnTransport: Boolean,
    val hasNotVpnCapability: Boolean,
    val interfaceName: String?,
    val ipv4: List<ObservedIpv4>,
)

data class ObservedIpv4(
    val address: String,
    val prefixLength: Int,
)

data class SelectedWifi(
    val connected: Boolean,
    val addresses: List<String>,
    val primaryAddress: String?,
    val prefixLength: Int?,
    val interfaceName: String?,
)

object WifiIpv4Selector {
    fun select(networks: List<ObservedNetwork>): SelectedWifi {
        val physical = networks.filter { isPhysicalWifi(it) }
        val connected = physical.isNotEmpty() || networks.any { it.hasWifiTransport && !it.hasVpnTransport }
        val chosen = physical.firstOrNull { network ->
            network.ipv4.any { isUsableIpv4(it.address) }
        }
        val addresses = physical
            .flatMap { it.ipv4 }
            .filter { isUsableIpv4(it.address) }
            .map { it.address }
            .distinct()
        val primary = chosen?.ipv4?.firstOrNull { isUsableIpv4(it.address) }
        return SelectedWifi(
            connected = connected && (addresses.isNotEmpty() || physical.isNotEmpty()),
            addresses = addresses,
            primaryAddress = primary?.address,
            prefixLength = primary?.prefixLength,
            interfaceName = chosen?.interfaceName,
        )
    }

    fun isPhysicalWifi(network: ObservedNetwork): Boolean {
        if (!network.hasWifiTransport) return false
        if (network.hasVpnTransport) return false
        if (!network.hasNotVpnCapability) return false
        if (isVirtualInterface(network.interfaceName)) return false
        return true
    }

    fun isVirtualInterface(name: String?): Boolean {
        if (name.isNullOrBlank()) return false
        val lower = name.lowercase()
        return lower.startsWith("tun") ||
            lower.startsWith("ppp") ||
            lower.startsWith("wg") ||
            lower.startsWith("tap") ||
            lower.startsWith("ipsec") ||
            lower.contains("vpn")
    }

    private fun isUsableIpv4(address: String): Boolean {
        if (address.isBlank()) return false
        if (address.startsWith("127.")) return false
        if (address == "0.0.0.0") return false
        return address.count { it == '.' } == 3
    }
}
