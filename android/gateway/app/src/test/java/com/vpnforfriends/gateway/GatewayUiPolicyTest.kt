package com.vpnforfriends.gateway

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class GatewayUiPolicyTest {
    @Test
    fun lanPermissionRequiredOnlyFromAndroid17() {
        assertFalse(LocalNetworkPermission.required(36))
        assertTrue(LocalNetworkPermission.required(37))
    }

    @Test
    fun startBlockedDuringTransitionsAndWithoutLanPermission() {
        assertFalse(GatewayUiPolicy.startEnabled("starting", true, true))
        assertFalse(GatewayUiPolicy.startEnabled("running", true, true))
        assertFalse(GatewayUiPolicy.startEnabled("stopped", false, true))
        assertTrue(GatewayUiPolicy.startEnabled("stopped", true, true))
        assertTrue(GatewayUiPolicy.startEnabled("error", true, true))
    }

    @Test
    fun configLockedWhileGatewayBusy() {
        assertFalse(GatewayUiPolicy.configEnabled("starting"))
        assertFalse(GatewayUiPolicy.configEnabled("running"))
        assertFalse(GatewayUiPolicy.configEnabled("stopping"))
        assertTrue(GatewayUiPolicy.configEnabled("stopped"))
        assertTrue(GatewayUiPolicy.configEnabled("error"))
    }

    @Test
    fun statusLineShowsDiagnosticMessage() {
        val line = GatewayUiPolicy.statusLine("error", "VPN-ядро запустилось, но контрольное HTTPS-соединение не удалось.")
        assertTrue(line.contains("ошибка"))
        assertTrue(line.contains("контрольное HTTPS-соединение не удалось"))
        assertFalse(line.contains("https://"))
    }

    @Test
    fun vpnLineDistinguishesCoreAndRemoteReachability() {
        assertEquals("VPN-ядро: остановлено", GatewayUiPolicy.vpnLine(false, false, ""))
        assertTrue(GatewayUiPolicy.vpnLine(true, true, "").contains("подтверждено"))
        assertTrue(GatewayUiPolicy.vpnLine(true, false, "временно недоступно").contains("временно недоступно"))
    }
}
