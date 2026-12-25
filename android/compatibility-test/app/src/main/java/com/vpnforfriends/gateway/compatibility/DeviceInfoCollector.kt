package com.vpnforfriends.gateway.compatibility

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.os.Process
import java.io.File
import java.net.Inet4Address
import java.time.OffsetDateTime
import java.time.format.DateTimeFormatter

object DeviceInfoCollector {
    fun collect(context: Context, appVersion: String): DeviceInfo {
        val wifi = wifiState(context)
        return DeviceInfo(
            manufacturer = Build.MANUFACTURER.orUnavailable(),
            model = Build.MODEL.orUnavailable(),
            androidRelease = Build.VERSION.RELEASE.orUnavailable(),
            sdkInt = Build.VERSION.SDK_INT,
            securityPatch = Build.VERSION.SECURITY_PATCH.orUnavailable(),
            playSystemUpdate = playSystemUpdate(),
            kernel = kernelVersion(),
            abis = Build.SUPPORTED_ABIS.joinToString(", ").ifBlank { "Недоступно" },
            uid = Process.myUid(),
            appVersion = appVersion,
            checkedAt = OffsetDateTime.now().format(DateTimeFormatter.ISO_OFFSET_DATE_TIME),
            wifiConnected = wifi.first,
            wifiIpv4 = wifi.second,
        )
    }

    private fun playSystemUpdate(): String {
        // Public APIs do not expose a trustworthy Google Play system update date.
        // Do not substitute the Android security patch for this value.
        return "Недоступно"
    }

    private fun kernelVersion(): String {
        val fromProc = try {
            File("/proc/version").takeIf { it.canRead() }?.readText()?.trim()
        } catch (_: Exception) {
            null
        }
        if (!fromProc.isNullOrBlank()) return fromProc
        return System.getProperty("os.version").orUnavailable()
    }

    fun observeNetworks(context: Context): List<ObservedNetwork> {
        val manager = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            ?: return emptyList()
        val observed = mutableListOf<ObservedNetwork>()
        for (network in manager.allNetworks) {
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
            val interfaceName = if (Build.VERSION.SDK_INT >= 29) {
                properties?.interfaceName
            } else {
                null
            }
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

    private fun wifiState(context: Context): Pair<Boolean, List<String>> {
        val selected = WifiIpv4Selector.select(observeNetworks(context))
        return selected.connected to selected.addresses
    }

    private fun String?.orUnavailable(): String = if (this.isNullOrBlank()) "Недоступно" else this
}
