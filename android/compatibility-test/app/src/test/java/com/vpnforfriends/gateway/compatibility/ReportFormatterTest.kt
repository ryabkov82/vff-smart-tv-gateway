package com.vpnforfriends.gateway.compatibility

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ReportFormatterTest {
    @Test
    fun shareReportOmitsLocalIpAndUserIdentifiers() {
        val report = ReportFormatter.formatShareReport(sampleSession())
        assertTrue(report.contains("VFF Gateway Compatibility Test"))
        assertTrue(report.contains("TCP/443: PASS"))
        assertTrue(report.contains("UDP/53: PERMISSION_DENIED"))
        assertTrue(report.contains("Google Play system update: Недоступно"))
        assertTrue(report.contains("Result: Предварительно совместимо"))
        assertFalse(report.contains("192.168.0.144"))
        assertFalse(report.contains("IMEI"))
        assertFalse(report.contains("Android ID"))
        assertFalse(report.contains("SSID"))
        assertFalse(report.contains("BSSID"))
        assertFalse(report.contains("MAC"))
    }

    private fun sampleSession(): DiagnosticSession {
        val device = DeviceInfo(
            manufacturer = "Google",
            model = "sdk",
            androidRelease = "16",
            sdkInt = 36,
            securityPatch = "2026-01-05",
            playSystemUpdate = "Недоступно",
            kernel = "Linux",
            abis = "x86_64",
            uid = 10123,
            appVersion = "0.1.0",
            checkedAt = "2026-12-25T22:00:00+03:00",
            wifiConnected = true,
            wifiIpv4 = listOf("192.168.0.144"),
        )
        val tcp443 = PortCheckResult(
            protocol = "TCP",
            port = 443,
            status = CheckStatus.PASS,
            summary = "ok",
            wifiLocalStatus = CheckStatus.PASS,
            wifiLocalSummary = "local ok",
        )
        return DiagnosticSession(
            device = device,
            tcp = listOf(
                PortCheckResult("TCP", 53, CheckStatus.PERMISSION_DENIED, "denied"),
                tcp443,
            ),
            udp = listOf(PortCheckResult("UDP", 53, CheckStatus.PERMISSION_DENIED, "denied")),
            tcp443Local = tcp443,
            lanExternal = CheckStatus.NOT_TESTED,
            lanExternalSummary = "не выполнялась",
            overall = OverallStatus.PRELIMINARY_COMPATIBLE,
        )
    }
}
