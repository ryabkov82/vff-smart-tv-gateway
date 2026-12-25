package com.vpnforfriends.gateway.compatibility

import org.junit.Assert.assertEquals
import org.junit.Test

class OverallStatusEvaluatorTest {
    @Test
    fun passOnTcp443IsPreliminaryCompatibleEvenIfUdp53Failed() {
        val tcp443 = PortCheckResult("TCP", 443, CheckStatus.PASS, "ok")
        assertEquals(OverallStatus.PRELIMINARY_COMPATIBLE, OverallStatusEvaluator.evaluate(tcp443))
    }

    @Test
    fun permissionDeniedOnTcp443IsIncompatible() {
        val tcp443 = PortCheckResult("TCP", 443, CheckStatus.PERMISSION_DENIED, "denied")
        assertEquals(OverallStatus.INCOMPATIBLE_TCP_443, OverallStatusEvaluator.evaluate(tcp443))
    }

    @Test
    fun occupiedPortNeedsFurtherCheck() {
        val tcp443 = PortCheckResult("TCP", 443, CheckStatus.ADDRESS_IN_USE, "busy")
        assertEquals(OverallStatus.NEEDS_FURTHER_CHECK, OverallStatusEvaluator.evaluate(tcp443))
    }

    @Test
    fun missingResultNeedsFurtherCheck() {
        assertEquals(OverallStatus.NEEDS_FURTHER_CHECK, OverallStatusEvaluator.evaluate(null))
    }
}
