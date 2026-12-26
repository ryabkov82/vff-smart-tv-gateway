package com.vpnforfriends.gateway.compatibility

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LocalNetworkPermissionTest {
    @Test
    fun requiredOnlyOnAndroid17AndNewer() {
        assertFalse(LocalNetworkPermission.required(28))
        assertFalse(LocalNetworkPermission.required(36))
        assertTrue(LocalNetworkPermission.required(37))
    }
}
