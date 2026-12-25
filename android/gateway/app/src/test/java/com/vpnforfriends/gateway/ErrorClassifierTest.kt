package com.vpnforfriends.gateway

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.BindException
import java.net.SocketTimeoutException

class ErrorClassifierTest {
    @Test
    fun classifiesPermissionDeniedFromErrnoMessage() {
        val (status, details) = ErrorClassifier.classify(BindException("bind failed: EACCES (Permission denied)"))
        assertEquals(CheckStatus.PERMISSION_DENIED, status)
        assertEquals("BindException", details.exceptionType.substringAfterLast('.'))
        assertEquals(ErrorClassifier.EACCES, details.errno)
    }

    @Test
    fun classifiesAddressInUseSeparatelyFromPermissionDenied() {
        val (status, details) = ErrorClassifier.classify(BindException("bind failed: EADDRINUSE (Address already in use)"))
        assertEquals(CheckStatus.ADDRESS_IN_USE, status)
        assertEquals(ErrorClassifier.EADDRINUSE, details.errno)
    }

    @Test
    fun classifiesTimeout() {
        val (status, _) = ErrorClassifier.classify(SocketTimeoutException("connect timed out"))
        assertEquals(CheckStatus.TIMEOUT, status)
    }

    @Test
    fun occupiedPortIsNotPermissionDenied() {
        val (status, _) = ErrorClassifier.classify(BindException("Address already in use"))
        assertEquals(CheckStatus.ADDRESS_IN_USE, status)
        assertTrue(status != CheckStatus.PERMISSION_DENIED)
    }

    @Test
    fun classifiesNetworkUnavailable() {
        val (status, _) = ErrorClassifier.classify(BindException("bind failed: EADDRNOTAVAIL (Cannot assign requested address)"))
        assertEquals(CheckStatus.NETWORK_UNAVAILABLE, status)
    }
}
