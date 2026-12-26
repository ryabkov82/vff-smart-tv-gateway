package com.vpnforfriends.gateway

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.os.IBinder
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

class GatewayService : Service() {
    private val executor = Executors.newSingleThreadScheduledExecutor()
    private val stopExecutor = Executors.newSingleThreadExecutor()
    private var watch: ScheduledFuture<*>? = null
    private var callback: ConnectivityManager.NetworkCallback? = null
    private val startInFlight = AtomicBoolean(false)
    private var lastProbeAt = 0L
    private var lanIp: String = ""
    private var prefix: Int = 24

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        registerNetworkCallback()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                startInFlight.set(false)
                startInForeground("остановка", "", lanIp)
                stopExecutor.execute {
                    runCatching { GatewayCore.stop() }
                    executor.execute { finishStop() }
                }
                return START_NOT_STICKY
            }
            ACTION_STOP_REASON -> {
                val reason = intent.getStringExtra(EXTRA_REASON).orEmpty()
                startInFlight.set(false)
                startInForeground("ошибка", reason, lanIp)
                stopExecutor.execute {
                    runCatching { GatewayCore.stopWithReason(reason) }
                    executor.execute { finishStop(keepNotification = true) }
                }
                return START_NOT_STICKY
            }
            else -> {
                val requestedIp = intent?.getStringExtra(EXTRA_LAN_IP).orEmpty()
                val requestedPrefix = intent?.getIntExtra(EXTRA_PREFIX, 24) ?: 24
                startInForeground("запуск", "", requestedIp)
                if (!startInFlight.compareAndSet(false, true)) {
                    return START_NOT_STICKY
                }
                executor.execute { startGateway(requestedIp, requestedPrefix) }
            }
        }
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        watch?.cancel(true)
        callback?.let {
            val manager = getSystemService(ConnectivityManager::class.java)
            runCatching { manager.unregisterNetworkCallback(it) }
        }
        runCatching { GatewayCore.stop() }
        executor.shutdownNow()
        stopExecutor.shutdownNow()
        super.onDestroy()
    }

    private fun startGateway(requestedIp: String, requestedPrefix: Int) {
        try {
            if (!LocalNetworkPermission.granted(this)) {
                failStart("Нужно разрешение на доступ к локальной сети.")
                return
            }
            GatewayCore.init(this)
            val current = GatewayCore.snapshot()
            if (current.state == "running" || current.state == "starting") {
                lanIp = current.lanIp.ifBlank { requestedIp }
                prefix = current.prefixLength
                startWatch()
                startInForeground(stateLabel(current.state), current.selectedName, lanIp)
                return
            }
            lanIp = requestedIp
            prefix = requestedPrefix
            GatewayCore.start(lanIp, prefix)
            val snap = GatewayCore.snapshot()
            if (snap.state == "stopped" || snap.state == "stopping") {
                finishStop()
                return
            }
            if (snap.state != "running") {
                failStart(snap.message.ifBlank { "Не удалось запустить шлюз." })
                return
            }
            startInForeground(stateLabel(snap.state), snap.selectedName, lanIp)
            startWatch()
        } catch (error: Exception) {
            val snap = runCatching { GatewayCore.snapshot() }.getOrNull()
            if (snap?.state == "stopped" || snap?.state == "stopping") {
                finishStop()
                return
            }
            failStart(GatewayCore.redact(snap?.message?.ifBlank { null } ?: error.message ?: "ошибка запуска"))
        } finally {
            startInFlight.set(false)
        }
    }

    private fun startWatch() {
        watch?.cancel(true)
        lastProbeAt = System.currentTimeMillis()
        watch = executor.scheduleAtFixedRate({
            try {
                if (!LocalNetworkPermission.granted(this)) {
                    GatewayCore.stopWithReason("Доступ к локальной сети отозван. Шлюз остановлен.")
                    startInForeground("ошибка", "Доступ к локальной сети отозван.", lanIp)
                    finishStop(keepNotification = true)
                    return@scheduleAtFixedRate
                }
                handleNetworkChange()
                val current = GatewayCore.snapshot()
                if (current.state != "running") {
                    return@scheduleAtFixedRate
                }
                GatewayCore.healthy()
                val now = System.currentTimeMillis()
                if (now - lastProbeAt >= VPN_PROBE_MS) {
                    lastProbeAt = now
                    runCatching { GatewayCore.probeHttps() }
                }
                val updated = GatewayCore.snapshot()
                startInForeground(stateLabel(updated.state), updated.selectedName, updated.lanIp.ifBlank { lanIp })
            } catch (error: Exception) {
                android.util.Log.e("VFFGateway", "health failed: ${GatewayCore.redact(error.message ?: "ошибка")}")
                runCatching { GatewayCore.stopWithReason(GatewayCore.redact(error.message ?: "Локальный шлюз недоступен.")) }
                startInForeground("ошибка", GatewayCore.redact(error.message ?: "ошибка"), lanIp)
                finishStop(keepNotification = true)
            }
        }, 2, 2, TimeUnit.SECONDS)
    }

    private fun handleNetworkChange() {
        val snap = GatewayCore.snapshot()
        if (snap.state != "running" && snap.state != "starting") return
        val wifi = WifiCollector.select(this)
        val currentIp = wifi.primaryAddress
        val currentPrefix = wifi.prefixLength ?: 24
        if (currentIp.isNullOrBlank()) {
            GatewayCore.stopWithReason("Wi-Fi отключён. Шлюз остановлен. Подключите сеть и запустите снова.")
            startInForeground("ошибка", "Wi-Fi отключён.", lanIp)
            finishStop(keepNotification = true)
            return
        }
        if (currentIp != lanIp || currentPrefix != prefix) {
            GatewayCore.stopWithReason("Wi-Fi адрес или префикс изменился. Обновите экспериментальный DNS и запустите шлюз снова.")
            startInForeground("ошибка", "Wi-Fi конфигурация изменилась.", lanIp)
            finishStop(keepNotification = true)
        }
    }

    private fun failStart(message: String) {
        startInForeground("ошибка", message, lanIp)
        finishStop(keepNotification = true)
    }

    private fun finishStop(keepNotification: Boolean = false) {
        watch?.cancel(true)
        watch = null
        if (keepNotification) {
            return
        }
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun registerNetworkCallback() {
        val manager = getSystemService(ConnectivityManager::class.java)
        val request = NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .build()
        val cb = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) = executor.execute { handleNetworkChange() }
            override fun onLost(network: Network) = executor.execute { handleNetworkChange() }
            override fun onLinkPropertiesChanged(network: Network, linkProperties: android.net.LinkProperties) =
                executor.execute { handleNetworkChange() }
        }
        callback = cb
        manager.registerNetworkCallback(request, cb)
    }

    private fun startInForeground(state: String, server: String, lanIp: String) {
        createChannel()
        val launch = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val stop = PendingIntent.getService(
            this,
            1,
            Intent(this, GatewayService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val text = buildString {
            append("Состояние: ")
            append(state)
            if (server.isNotBlank()) {
                append(" · ")
                append(server)
            }
            if (lanIp.isNotBlank()) {
                append(" · ")
                append(lanIp)
            }
        }
        val notification = Notification.Builder(this, CHANNEL_ID)
            .setContentTitle("VFF Smart TV Gateway")
            .setContentText(text)
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentIntent(launch)
            .setOngoing(true)
            .addAction(Notification.Action.Builder(null, "Остановить", stop).build())
            .build()
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(NOTIFY_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIFY_ID, notification)
        }
    }

    private fun createChannel() {
        val manager = getSystemService(NotificationManager::class.java)
        val channel = NotificationChannel(CHANNEL_ID, "Шлюз Smart TV", NotificationManager.IMPORTANCE_LOW)
        manager.createNotificationChannel(channel)
    }

    companion object {
        const val ACTION_STOP = "com.vpnforfriends.gateway.STOP"
        const val ACTION_STOP_REASON = "com.vpnforfriends.gateway.STOP_REASON"
        const val EXTRA_LAN_IP = "lan_ip"
        const val EXTRA_PREFIX = "prefix"
        const val EXTRA_REASON = "reason"
        private const val CHANNEL_ID = "vff-gateway"
        private const val NOTIFY_ID = 443
        private const val VPN_PROBE_MS = 30_000L

        fun start(context: Context, lanIp: String, prefix: Int) {
            val intent = Intent(context, GatewayService::class.java)
                .putExtra(EXTRA_LAN_IP, lanIp)
                .putExtra(EXTRA_PREFIX, prefix)
            context.startForegroundService(intent)
        }

        fun stop(context: Context) {
            context.startService(Intent(context, GatewayService::class.java).setAction(ACTION_STOP))
        }

        fun stateLabel(state: String): String = when (state) {
            "starting" -> "запуск"
            "running" -> "работает"
            "stopping" -> "остановка"
            "error" -> "ошибка"
            else -> "остановлен"
        }
    }
}
