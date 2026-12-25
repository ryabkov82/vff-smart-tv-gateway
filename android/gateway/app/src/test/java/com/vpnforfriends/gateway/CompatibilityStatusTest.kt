package com.vpnforfriends.gateway

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test
import java.net.BindException

class CompatibilityStatusTest {
    @Test
    fun permissionDeniedIsDistinctFromOccupiedPort() {
        val denied = ErrorClassifier.classify(BindException("bind failed: EACCES (Permission denied)")).first
        val busy = ErrorClassifier.classify(BindException("bind failed: EADDRINUSE (Address already in use)")).first
        assertEquals(CheckStatus.PERMISSION_DENIED, denied)
        assertEquals(CheckStatus.ADDRESS_IN_USE, busy)
        assertNotEquals(denied, busy)
    }
}
