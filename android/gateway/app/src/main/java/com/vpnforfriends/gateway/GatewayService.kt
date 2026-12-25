package com.vpnforfriends.gateway

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

class GatewayService : Service() {
    private val executor = Executors.newSingleThreadScheduledExecutor()
    private var watch: ScheduledFuture<*>? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                executor.execute {
                    runCatching { GatewayCore.stop() }
                    stopForeground(STOP_FOREGROUND_REMOVE)
                    stopSelf()
                }
                return START_NOT_STICKY
            }
            else -> {
                val lanIp = intent?.getStringExtra(EXTRA_LAN_IP).orEmpty()
                val prefix = intent?.getIntExtra(EXTRA_PREFIX, 24) ?: 24
                startInForeground("запуск", "", lanIp)
                executor.execute { startGateway(lanIp, prefix) }
            }
        }
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        watch?.cancel(true)
        runCatching { GatewayCore.stop() }
        executor.shutdownNow()
        super.onDestroy()
    }

    private fun startGateway(lanIp: String, prefix: Int) {
        try {
            GatewayCore.init(this)
            GatewayCore.start(lanIp, prefix)
            val snap = GatewayCore.snapshot()
            startInForeground(stateLabel(snap.state), snap.selectedName, lanIp)
            watch?.cancel(true)
            watch = executor.scheduleAtFixedRate({
                try {
                    GatewayCore.healthy()
                    val current = GatewayCore.snapshot()
                    startInForeground(stateLabel(current.state), current.selectedName, current.lanIp.ifBlank { lanIp })
                } catch (error: Exception) {
                    android.util.Log.e("VFFGateway", "health failed: ${GatewayCore.redact(error.message ?: "ошибка")}")
                    runCatching { GatewayCore.stop() }
                    startInForeground("ошибка", GatewayCore.redact(error.message ?: "ошибка"), lanIp)
                    stopForeground(STOP_FOREGROUND_REMOVE)
                    stopSelf()
                }
            }, 2, 2, TimeUnit.SECONDS)
        } catch (error: Exception) {
            runCatching { GatewayCore.stop() }
            startInForeground("ошибка", GatewayCore.redact(error.message ?: "ошибка запуска"), lanIp)
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf()
        }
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
        const val EXTRA_LAN_IP = "lan_ip"
        const val EXTRA_PREFIX = "prefix"
        private const val CHANNEL_ID = "vff-gateway"
        private const val NOTIFY_ID = 443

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
