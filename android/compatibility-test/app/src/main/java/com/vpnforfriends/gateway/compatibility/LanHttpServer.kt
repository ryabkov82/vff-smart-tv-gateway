package com.vpnforfriends.gateway.compatibility

import java.io.ByteArrayOutputStream
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketException
import java.net.SocketTimeoutException
import java.nio.charset.StandardCharsets
import java.util.concurrent.atomic.AtomicBoolean

class LanHttpServer(
    private val bindAddress: String,
    private val port: Int = 443,
    private val lifetimeMs: Long = 120_000L,
    private val connectionTimeoutMs: Int = 5_000,
    private val maxRequestBytes: Int = 8_192,
    private val onRequestServed: () -> Unit = {},
    private val onStopped: (String) -> Unit,
) {
    private val running = AtomicBoolean(false)
    private var serverSocket: ServerSocket? = null
    private var acceptThread: Thread? = null

    val url: String
        get() = "http://$bindAddress:$port/"

    fun start() {
        if (!running.compareAndSet(false, true)) return
        acceptThread = Thread({ serve() }, "vff-lan-http").also { it.start() }
    }

    fun stop() {
        running.set(false)
        try {
            serverSocket?.close()
        } catch (_: Exception) {
        }
    }

    private fun serve() {
        var reason = "остановлен"
        try {
            val socket = ServerSocket()
            socket.reuseAddress = true
            socket.bind(InetSocketAddress(InetAddress.getByName(bindAddress), port), 8)
            socket.soTimeout = 1_000
            serverSocket = socket
            val deadline = System.currentTimeMillis() + lifetimeMs
            while (running.get() && System.currentTimeMillis() < deadline) {
                try {
                    val client = socket.accept()
                    Thread({ handleClient(client) }, "vff-lan-client").start()
                } catch (_: SocketTimeoutException) {
                    // Wake up to re-check lifetime and the stop flag.
                }
            }
            if (running.get() && System.currentTimeMillis() >= deadline) {
                reason = "остановлен по таймауту 120 секунд"
            }
        } catch (error: Exception) {
            if (running.get()) {
                reason = "ошибка сервера: ${error.message ?: error.javaClass.simpleName}"
            }
        } finally {
            running.set(false)
            try {
                serverSocket?.close()
            } catch (_: SocketException) {
            } catch (_: Exception) {
            }
            serverSocket = null
            onStopped(reason)
        }
    }

    private fun handleClient(client: Socket) {
        client.use { socket ->
            try {
                socket.soTimeout = connectionTimeoutMs
                val input = socket.getInputStream()
                val buffer = ByteArrayOutputStream()
                val chunk = ByteArray(512)
                while (buffer.size() < maxRequestBytes) {
                    val read = input.read(chunk)
                    if (read < 0) break
                    buffer.write(chunk, 0, read)
                    val text = buffer.toString(StandardCharsets.US_ASCII.name())
                    if (text.contains("\r\n\r\n") || text.contains("\n\n")) break
                }
                val body = "VFF Gateway LAN Test: OK"
                val bodyBytes = body.toByteArray(StandardCharsets.UTF_8)
                val header = "HTTP/1.1 200 OK\r\n" +
                    "Content-Type: text/plain; charset=utf-8\r\n" +
                    "Content-Length: ${bodyBytes.size}\r\n" +
                    "Connection: close\r\n" +
                    "Cache-Control: no-store\r\n" +
                    "\r\n"
                socket.getOutputStream().write(header.toByteArray(StandardCharsets.US_ASCII))
                socket.getOutputStream().write(bodyBytes)
                socket.getOutputStream().flush()
                onRequestServed()
            } catch (_: Exception) {
                // Drop malformed or slow clients without exposing internals.
            }
        }
    }
}
