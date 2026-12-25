package com.vpnforfriends.gateway.compatibility

import java.io.IOException
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketTimeoutException
import java.nio.charset.StandardCharsets
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

object PortDiagnostics {
    val TCP_PORTS = listOf(53, 80, 81, 443, 444, 1023, 1024, 8443)
    val UDP_PORTS = listOf(53, 1053)

    private const val TIMEOUT_MS = 3000
    private const val TCP_PING = "VFF-PING"
    private const val TCP_PONG = "VFF-PONG"
    private const val UDP_PING = "VFF-UDP-PING"
    private const val UDP_PONG = "VFF-UDP-PONG"

    fun runAll(wifiIpv4: String?): Pair<List<PortCheckResult>, List<PortCheckResult>> {
        val tcp = TCP_PORTS.map { testTcp(it, wifiIpv4) }
        val udp = UDP_PORTS.map { testUdp(it) }
        return tcp to udp
    }

    fun testTcp(port: Int, wifiIpv4: String?): PortCheckResult {
        var server: ServerSocket? = null
        try {
            server = ServerSocket()
            // SO_REUSEADDR lets a later check rebind after TIME_WAIT, but an
            // actively listening socket still fails with EADDRINUSE.
            server.reuseAddress = true
            server.soTimeout = TIMEOUT_MS
            server.bind(InetSocketAddress(InetAddress.getByName("0.0.0.0"), port), 8)
            val loopback = exchangeTcp(server, "127.0.0.1", port)
            if (loopback.status != CheckStatus.PASS) {
                return PortCheckResult(
                    protocol = "TCP",
                    port = port,
                    status = loopback.status,
                    summary = loopback.summary,
                    error = loopback.error,
                )
            }
            var wifiStatus = CheckStatus.NOT_TESTED
            var wifiSummary = "Wi-Fi IPv4 отсутствует"
            if (!wifiIpv4.isNullOrBlank()) {
                val wifi = exchangeTcp(server, wifiIpv4, port)
                wifiStatus = wifi.status
                wifiSummary = wifi.summary
            }
            return PortCheckResult(
                protocol = "TCP",
                port = port,
                status = CheckStatus.PASS,
                summary = "bind 0.0.0.0, listen, контрольное соединение и двусторонний обмен выполнены",
                wifiLocalStatus = wifiStatus,
                wifiLocalSummary = wifiSummary,
            )
        } catch (error: Exception) {
            val (status, details) = ErrorClassifier.classify(error)
            return PortCheckResult(
                protocol = "TCP",
                port = port,
                status = status,
                summary = summaryFor(status),
                error = details,
            )
        } finally {
            closeQuietly(server)
        }
    }

    fun testUdp(port: Int): PortCheckResult {
        var server: DatagramSocket? = null
        var client: DatagramSocket? = null
        try {
            server = DatagramSocket(null)
            server.reuseAddress = true
            server.soTimeout = TIMEOUT_MS
            server.bind(InetSocketAddress(InetAddress.getByName("0.0.0.0"), port))

            client = DatagramSocket()
            client.soTimeout = TIMEOUT_MS
            val ping = UDP_PING.toByteArray(StandardCharsets.US_ASCII)
            client.send(
                DatagramPacket(
                    ping,
                    ping.size,
                    InetAddress.getByName("127.0.0.1"),
                    port,
                ),
            )

            val received = ByteArray(64)
            val incoming = DatagramPacket(received, received.size)
            server.receive(incoming)
            val payload = String(incoming.data, incoming.offset, incoming.length, StandardCharsets.US_ASCII)
            if (payload != UDP_PING) {
                return PortCheckResult("UDP", port, CheckStatus.ERROR, "получена неожиданная датаграмма")
            }

            val pong = UDP_PONG.toByteArray(StandardCharsets.US_ASCII)
            server.send(DatagramPacket(pong, pong.size, incoming.socketAddress))

            val replyBuf = ByteArray(64)
            val reply = DatagramPacket(replyBuf, replyBuf.size)
            client.receive(reply)
            val replyText = String(reply.data, reply.offset, reply.length, StandardCharsets.US_ASCII)
            if (replyText != UDP_PONG) {
                return PortCheckResult("UDP", port, CheckStatus.ERROR, "контрольный ответ не совпал")
            }
            return PortCheckResult(
                protocol = "UDP",
                port = port,
                status = CheckStatus.PASS,
                summary = "bind, отправка, получение и контрольный ответ выполнены",
            )
        } catch (error: Exception) {
            val (status, details) = ErrorClassifier.classify(error)
            return PortCheckResult(
                protocol = "UDP",
                port = port,
                status = status,
                summary = summaryFor(status),
                error = details,
            )
        } finally {
            closeQuietly(client)
            closeQuietly(server)
        }
    }

    fun canBindTcp(port: Int): Boolean {
        var server: ServerSocket? = null
        return try {
            server = ServerSocket()
            server.reuseAddress = true
            server.bind(InetSocketAddress(InetAddress.getByName("0.0.0.0"), port), 1)
            true
        } catch (_: Exception) {
            false
        } finally {
            closeQuietly(server)
        }
    }

    private data class ExchangeResult(
        val status: CheckStatus,
        val summary: String,
        val error: ErrorDetails? = null,
    )

    private fun exchangeTcp(server: ServerSocket, host: String, port: Int): ExchangeResult {
        val executor = Executors.newSingleThreadExecutor()
        var client: Socket? = null
        var accepted: Socket? = null
        try {
            val acceptFuture = executor.submit<Socket> { server.accept() }
            client = Socket()
            client.soTimeout = TIMEOUT_MS
            client.setSoLinger(true, 0)
            client.connect(InetSocketAddress(host, port), TIMEOUT_MS)
            accepted = acceptFuture.get(TIMEOUT_MS.toLong(), TimeUnit.MILLISECONDS)
            accepted.soTimeout = TIMEOUT_MS
            accepted.setSoLinger(true, 0)

            client.getOutputStream().write((TCP_PING + "\n").toByteArray(StandardCharsets.US_ASCII))
            client.getOutputStream().flush()
            val ping = readLine(accepted)
            if (ping != TCP_PING) {
                return ExchangeResult(CheckStatus.ERROR, "сервер получил неожиданное сообщение")
            }
            accepted.getOutputStream().write((TCP_PONG + "\n").toByteArray(StandardCharsets.US_ASCII))
            accepted.getOutputStream().flush()
            val pong = readLine(client)
            if (pong != TCP_PONG) {
                return ExchangeResult(CheckStatus.ERROR, "клиент получил неожиданный ответ")
            }
            return ExchangeResult(CheckStatus.PASS, "соединение с $host принято, обмен выполнен")
        } catch (error: Exception) {
            val (status, details) = ErrorClassifier.classify(error)
            return ExchangeResult(status, summaryFor(status) + " ($host)", details)
        } finally {
            closeQuietly(accepted)
            closeQuietly(client)
            executor.shutdownNow()
        }
    }

    private fun readLine(socket: Socket): String {
        val input = socket.getInputStream()
        val buffer = StringBuilder()
        while (true) {
            val value = input.read()
            if (value < 0) break
            if (value == '\n'.code) break
            if (value != '\r'.code) buffer.append(value.toChar())
            if (buffer.length > 64) break
        }
        if (buffer.isEmpty()) {
            throw SocketTimeoutException("empty TCP payload")
        }
        return buffer.toString()
    }

    private fun summaryFor(status: CheckStatus): String = when (status) {
        CheckStatus.PASS -> "успешно"
        CheckStatus.PERMISSION_DENIED -> "недостаточно разрешений"
        CheckStatus.ADDRESS_IN_USE -> "порт занят"
        CheckStatus.TIMEOUT -> "превышено время ожидания"
        CheckStatus.NETWORK_UNAVAILABLE -> "необходимый сетевой интерфейс отсутствует"
        CheckStatus.ERROR -> "другая ошибка"
        CheckStatus.NOT_TESTED -> "проверка не выполнялась"
    }

    private fun closeQuietly(closeable: AutoCloseable?) {
        try {
            closeable?.close()
        } catch (_: IOException) {
        } catch (_: Exception) {
        }
    }
}
