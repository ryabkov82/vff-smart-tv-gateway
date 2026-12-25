package com.vpnforfriends.gateway.compatibility

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class WifiIpv4SelectorTest {
    @Test
    fun prefersPhysicalWifiWhenVpnInheritsWifiTransport() {
        val selected = WifiIpv4Selector.select(
            listOf(
                ObservedNetwork(
                    hasWifiTransport = true,
                    hasVpnTransport = true,
                    hasNotVpnCapability = false,
                    interfaceName = "tun0",
                    ipv4 = listOf(ObservedIpv4("10.0.42.2", 32)),
                ),
                ObservedNetwork(
                    hasWifiTransport = true,
                    hasVpnTransport = false,
                    hasNotVpnCapability = true,
                    interfaceName = "wlan0",
                    ipv4 = listOf(ObservedIpv4("192.168.0.144", 24)),
                ),
            ),
        )
        assertTrue(selected.connected)
        assertEquals("192.168.0.144", selected.primaryAddress)
        assertEquals(listOf("192.168.0.144"), selected.addresses)
        assertEquals(24, selected.prefixLength)
        assertEquals("wlan0", selected.interfaceName)
    }

    @Test
    fun doesNotTreatPrivateVpnAddressAsPhysicalLan() {
        val selected = WifiIpv4Selector.select(
            listOf(
                ObservedNetwork(
                    hasWifiTransport = true,
                    hasVpnTransport = true,
                    hasNotVpnCapability = false,
                    interfaceName = "tun0",
                    ipv4 = listOf(ObservedIpv4("192.168.0.2", 32)),
                ),
            ),
        )
        assertFalse(selected.addresses.contains("192.168.0.2"))
        assertNull(selected.primaryAddress)
    }

    @Test
    fun keepsPhysicalLanEvenWhenAddressLooksLikeVpnRange() {
        val selected = WifiIpv4Selector.select(
            listOf(
                ObservedNetwork(
                    hasWifiTransport = true,
                    hasVpnTransport = false,
                    hasNotVpnCapability = true,
                    interfaceName = "wlan0",
                    ipv4 = listOf(ObservedIpv4("10.0.2.16", 24)),
                ),
            ),
        )
        assertEquals("10.0.2.16", selected.primaryAddress)
    }

    @Test
    fun wifiWithoutInternetStillReturnsAddress() {
        val selected = WifiIpv4Selector.select(
            listOf(
                ObservedNetwork(
                    hasWifiTransport = true,
                    hasVpnTransport = false,
                    hasNotVpnCapability = true,
                    interfaceName = "wlan0",
                    ipv4 = listOf(ObservedIpv4("192.168.10.20", 24)),
                ),
            ),
        )
        assertTrue(selected.connected)
        assertEquals("192.168.10.20", selected.primaryAddress)
    }

    @Test
    fun ignoresCellularWhenWifiIsPresent() {
        val selected = WifiIpv4Selector.select(
            listOf(
                ObservedNetwork(
                    hasWifiTransport = false,
                    hasVpnTransport = false,
                    hasNotVpnCapability = true,
                    interfaceName = "rmnet0",
                    ipv4 = listOf(ObservedIpv4("10.8.0.12", 32)),
                ),
                ObservedNetwork(
                    hasWifiTransport = true,
                    hasVpnTransport = false,
                    hasNotVpnCapability = true,
                    interfaceName = "wlan0",
                    ipv4 = listOf(ObservedIpv4("192.168.0.50", 24)),
                ),
            ),
        )
        assertEquals("192.168.0.50", selected.primaryAddress)
        assertFalse(selected.addresses.contains("10.8.0.12"))
    }

    @Test
    fun reportsDisconnectedWhenWifiIsGone() {
        val selected = WifiIpv4Selector.select(
            listOf(
                ObservedNetwork(
                    hasWifiTransport = false,
                    hasVpnTransport = false,
                    hasNotVpnCapability = true,
                    interfaceName = "rmnet0",
                    ipv4 = listOf(ObservedIpv4("10.8.0.12", 32)),
                ),
            ),
        )
        assertFalse(selected.connected)
        assertTrue(selected.addresses.isEmpty())
        assertNull(selected.primaryAddress)
    }
}
