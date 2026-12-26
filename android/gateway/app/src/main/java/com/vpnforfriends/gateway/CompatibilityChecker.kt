package com.vpnforfriends.gateway

import android.os.Build
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.nio.charset.StandardCharsets
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

object CompatibilityChecker {
    private const val TIMEOUT_MS = 3000
    private val supportedAbis = setOf("arm64-v8a", "x86_64")

    fun run(wifi: SelectedWifi, lanPermissionGranted: Boolean = true): CompatibilityResult {
        if (LocalNetworkPermission.required() && !lanPermissionGranted) {
            return CompatibilityResult(
                abiSupported = true,
                wifiConnected = wifi.connected,
                wifiIpv4 = wifi.primaryAddress,
                prefixLength = wifi.prefixLength,
                tcp443 = CheckStatus.NOT_TESTED,
                tcp443Summary = "ожидается разрешение на локальную сеть",
                overall = "Нужна проверка",
                details = "На Android 17 нужно разрешение на доступ к локальной сети. Отказ в этом разрешении не означает несовместимость TCP/443.",
            )
        }
        val abiOk = Build.SUPPORTED_ABIS.any { supportedAbis.contains(it) }
        if (!abiOk) {
            return CompatibilityResult(
                abiSupported = false,
                wifiConnected = wifi.connected,
                wifiIpv4 = wifi.primaryAddress,
                prefixLength = wifi.prefixLength,
                tcp443 = CheckStatus.NOT_TESTED,
                tcp443Summary = "ABI не поддерживается",
                overall = "Несовместимо",
                details = "Нужен ABI arm64-v8a. 32-битные устройства в этот этап не входят.",
            )
        }
        if (!wifi.connected || wifi.primaryAddress.isNullOrBlank()) {
            return CompatibilityResult(
                abiSupported = true,
                wifiConnected = wifi.connected,
                wifiIpv4 = wifi.primaryAddress,
                prefixLength = wifi.prefixLength,
                tcp443 = CheckStatus.NETWORK_UNAVAILABLE,
                tcp443Summary = "Wi-Fi IPv4 не определён",
                overall = "Нужна проверка",
                details = "Подключите смартфон к Wi-Fi домашней сети.",
            )
        }
        val tcp = testTcp443(wifi.primaryAddress)
        val overall = when (tcp.first) {
            CheckStatus.PASS -> "Совместимо"
            CheckStatus.PERMISSION_DENIED -> "Несовместимо"
            CheckStatus.ADDRESS_IN_USE -> "Порт занят"
            else -> "Нужна проверка"
        }
        val details = when (tcp.first) {
            CheckStatus.PASS -> "TCP/443 открыт, контрольное соединение и двусторонний обмен выполнены."
            CheckStatus.PERMISSION_DENIED ->
                "Это устройство не может открыть TCP/443 из обычного приложения. Root и обход ограничений ОС не предлагаются."
            CheckStatus.ADDRESS_IN_USE ->
                "TCP/443 занят другим процессом. Это не означает несовместимость устройства. Освободите порт и повторите проверку."
            CheckStatus.NETWORK_UNAVAILABLE -> "Сеть недоступна. Проверьте Wi-Fi и повторите проверку."
            CheckStatus.TIMEOUT -> "Проверка TCP/443 не завершилась вовремя. Повторите проверку."
            else -> "Проверка TCP/443 завершилась ошибкой. Повторите проверку."
        }
        return CompatibilityResult(
            abiSupported = true,
            wifiConnected = true,
            wifiIpv4 = wifi.primaryAddress,
            prefixLength = wifi.prefixLength,
            tcp443 = tcp.first,
            tcp443Summary = tcp.second,
            overall = overall,
            details = details,
        )
    }

    private fun testTcp443(wifiIpv4: String): Pair<CheckStatus, String> {
        var server: ServerSocket? = null
        val executor = Executors.newSingleThreadExecutor()
        var client: Socket? = null
        var accepted: Socket? = null
        return try {
            server = ServerSocket()
            server.reuseAddress = true
            server.soTimeout = TIMEOUT_MS
            server.bind(InetSocketAddress(InetAddress.getByName("0.0.0.0"), 443), 8)
            val acceptFuture = executor.submit<Socket> { server.accept() }
            client = Socket()
            client.soTimeout = TIMEOUT_MS
            client.connect(InetSocketAddress(wifiIpv4, 443), TIMEOUT_MS)
            accepted = acceptFuture.get(TIMEOUT_MS.toLong(), TimeUnit.MILLISECONDS)
            accepted.soTimeout = TIMEOUT_MS
            client.getOutputStream().write("VFF-PING\n".toByteArray(StandardCharsets.US_ASCII))
            client.getOutputStream().flush()
            val ping = readLine(accepted)
            if (ping != "VFF-PING") {
                return CheckStatus.ERROR to "сервер получил неожиданное сообщение"
            }
            accepted.getOutputStream().write("VFF-PONG\n".toByteArray(StandardCharsets.US_ASCII))
            accepted.getOutputStream().flush()
            val pong = readLine(client)
            if (pong != "VFF-PONG") {
                return CheckStatus.ERROR to "клиент получил неожиданный ответ"
            }
            CheckStatus.PASS to "bind, listen, контрольное соединение и двусторонний обмен выполнены"
        } catch (error: Exception) {
            val (status, _) = ErrorClassifier.classify(error)
            status to summary(status)
        } finally {
            closeQuietly(accepted)
            closeQuietly(client)
            closeQuietly(server)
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
        return buffer.toString()
    }

    private fun summary(status: CheckStatus): String = when (status) {
        CheckStatus.PASS -> "успешно"
        CheckStatus.PERMISSION_DENIED -> "PERMISSION_DENIED"
        CheckStatus.ADDRESS_IN_USE -> "ADDRESS_IN_USE"
        CheckStatus.TIMEOUT -> "TIMEOUT"
        CheckStatus.NETWORK_UNAVAILABLE -> "NETWORK_UNAVAILABLE"
        CheckStatus.ERROR -> "ERROR"
        CheckStatus.NOT_TESTED -> "NOT_TESTED"
    }

    private fun closeQuietly(closeable: AutoCloseable?) {
        try {
            closeable?.close()
        } catch (_: Exception) {
        }
    }
}
