package com.vpnforfriends.gateway.compatibility

import android.util.Log
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.net.InetSocketAddress
import java.net.ServerSocket

@RunWith(AndroidJUnit4::class)
class DiagnosticsInstrumentedTest {
    @Test
    fun collectsDeviceInfoWithoutForbiddenIdentifiers() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val info = DeviceInfoCollector.collect(context, "0.1.0")
        val text = ReportFormatter.formatDeviceInfo(info, includeLocalIp = true)
        Log.i(TAG, text)
        assertTrue(info.manufacturer.isNotBlank())
        assertTrue(info.model.isNotBlank())
        assertTrue(info.sdkInt >= 28)
        assertEquals("Недоступно", info.playSystemUpdate)
        assertFalse(text.contains("IMEI", ignoreCase = true))
        assertTrue(info.uid > 0)
    }

    @Test
    fun runsPortDiagnosticsAndReleasesPorts() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val info = DeviceInfoCollector.collect(context, "0.1.0")
        val (tcp, udp) = PortDiagnostics.runAll(info.wifiIpv4.firstOrNull())
        tcp.forEach { Log.i(TAG, ReportFormatter.formatPortLine(it) + " wifi=" + it.wifiLocalStatus) }
        udp.forEach { Log.i(TAG, ReportFormatter.formatPortLine(it)) }

        assertEquals(PortDiagnostics.TCP_PORTS.size, tcp.size)
        assertEquals(PortDiagnostics.UDP_PORTS.size, udp.size)
        tcp.forEach { result ->
            assertTrue(result.status in CheckStatus.entries)
            if (result.status == CheckStatus.PASS) {
                assertTrue("TCP/${result.port} stayed occupied", PortDiagnostics.canBindTcp(result.port))
            }
        }
        val (tcpAgain, _) = PortDiagnostics.runAll(info.wifiIpv4.firstOrNull())
        tcp.zip(tcpAgain).forEach { (first, second) ->
            if (first.status == CheckStatus.PASS) {
                assertEquals("repeat TCP/${first.port}", CheckStatus.PASS, second.status)
            }
        }
        udp.forEach { result ->
            assertTrue(result.status in CheckStatus.entries)
        }
        val tcp443 = tcp.first { it.port == 443 }
        val overall = OverallStatusEvaluator.evaluate(tcp443)
        Log.i(TAG, "overall=$overall tcp443=${tcp443.status}")
        if (tcp443.status == CheckStatus.PERMISSION_DENIED) {
            assertEquals(OverallStatus.INCOMPATIBLE_TCP_443, overall)
        }
        if (tcp443.status == CheckStatus.PASS) {
            assertEquals(OverallStatus.PRELIMINARY_COMPATIBLE, overall)
        }
    }

    @Test
    fun occupiedPortIsReportedAsAddressInUse() {
        val holder = ServerSocket()
        holder.reuseAddress = true
        holder.bind(InetSocketAddress("0.0.0.0", 18443), 1)
        try {
            val result = PortDiagnostics.testTcp(18443, null)
            Log.i(TAG, ReportFormatter.formatPortLine(result))
            assertEquals(CheckStatus.ADDRESS_IN_USE, result.status)
        } finally {
            holder.close()
        }
        assertTrue(PortDiagnostics.canBindTcp(18443))
    }

    @Test
    fun lanServerServesFixedMessageAndStops() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val info = DeviceInfoCollector.collect(context, "0.1.0")
        val wifiIp = info.wifiIpv4.firstOrNull() ?: "127.0.0.1"
        val probe = PortDiagnostics.testTcp(443, info.wifiIpv4.firstOrNull())
        val port = if (probe.status == CheckStatus.PASS) 443 else 18080
        if (probe.status != CheckStatus.PASS) {
            Log.i(TAG, "TCP/443 is ${probe.status}; LAN server mechanics checked on $port")
        }
        var served = false
        var stopped = false
        val server = LanHttpServer(
            bindAddress = wifiIp,
            port = port,
            lifetimeMs = 8_000L,
            onRequestServed = { served = true },
            onStopped = { stopped = true },
        )
        server.start()
        Thread.sleep(300)
        java.net.Socket().use { socket ->
            socket.connect(InetSocketAddress(wifiIp, port), 3000)
            socket.getOutputStream().write("GET / HTTP/1.1\r\nHost: test\r\n\r\n".toByteArray())
            val body = socket.getInputStream().bufferedReader().readText()
            assertTrue(body.contains("VFF Gateway LAN Test: OK"))
        }
        server.stop()
        Thread.sleep(500)
        assertTrue(served)
        assertTrue(stopped)
        assertTrue(PortDiagnostics.canBindTcp(port))
    }

    @Test
    fun lanServerStopsOnTimeout() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val info = DeviceInfoCollector.collect(context, "0.1.0")
        val wifiIp = info.wifiIpv4.firstOrNull() ?: "127.0.0.1"
        var stopReason = ""
        val server = LanHttpServer(
            bindAddress = wifiIp,
            port = 18081,
            lifetimeMs = 2_000L,
            onStopped = { stopReason = it },
        )
        server.start()
        Thread.sleep(3_500)
        assertTrue(stopReason.contains("таймауту"))
        assertTrue(PortDiagnostics.canBindTcp(18081))
    }

    companion object {
        private const val TAG = "VffCompatTest"
    }
}
