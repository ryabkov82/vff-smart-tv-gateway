package com.vpnforfriends.gateway

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import java.net.Inet4Address

object WifiCollector {
    fun observe(context: Context): List<ObservedNetwork> {
        val manager = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            ?: return emptyList()
        val observed = mutableListOf<ObservedNetwork>()
        @Suppress("DEPRECATION")
        val networks = manager.allNetworks
        for (network in networks) {
            val capabilities = manager.getNetworkCapabilities(network) ?: continue
            val properties = manager.getLinkProperties(network)
            val ipv4 = properties?.linkAddresses
                ?.mapNotNull { link ->
                    val address = link.address as? Inet4Address ?: return@mapNotNull null
                    if (address.isLoopbackAddress) return@mapNotNull null
                    val host = address.hostAddress ?: return@mapNotNull null
                    ObservedIpv4(host, link.prefixLength)
                }
                .orEmpty()
            val interfaceName = if (Build.VERSION.SDK_INT >= 29) properties?.interfaceName else null
            observed.add(
                ObservedNetwork(
                    hasWifiTransport = capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI),
                    hasVpnTransport = capabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN),
                    hasNotVpnCapability = capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN),
                    interfaceName = interfaceName,
                    ipv4 = ipv4,
                ),
            )
        }
        return observed
    }

    fun select(context: Context): SelectedWifi = WifiIpv4Selector.select(observe(context))
}
