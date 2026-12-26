package com.vpnforfriends.gateway

import android.content.Context
import com.vpnforfriends.mobile.Mobile
import org.json.JSONArray
import org.json.JSONObject

object GatewayCore {
    @Volatile
    private var initialized = false

    @Synchronized
    fun init(context: Context) {
        if (initialized) return
        Mobile.touch()
        val home = context.noBackupFilesDir.resolve("gateway").absolutePath
        Mobile.init(home)
        initialized = true
    }

    fun snapshot(): GatewaySnapshot {
        val obj = JSONObject(Mobile.snapshotJSON())
        return GatewaySnapshot(
            state = obj.optString("state", "stopped"),
            message = obj.optString("message"),
            hasSubscription = obj.optBoolean("has_subscription"),
            subscriptionState = obj.optString("subscription_state", "missing"),
            selectedIndex = obj.optInt("selected_index", -1),
            selectedName = obj.optString("selected_name"),
            selectedTransport = obj.optString("selected_transport"),
            lanIp = obj.optString("lan_ip"),
            prefixLength = obj.optInt("prefix_length", 24),
            sniPort = obj.optInt("sni_port", 443),
            coreRunning = obj.optBoolean("core_running"),
            sniListening = obj.optBoolean("sni_listening"),
            vpnReady = obj.optBoolean("vpn_ready"),
            vpnMessage = obj.optString("vpn_message"),
            configLocked = obj.optBoolean("config_locked"),
            externalDns = obj.optString("external_dns"),
            version = obj.optString("version", Mobile.version()),
        )
    }

    fun importUrl(url: String) {
        Mobile.importURL(url)
    }

    fun refresh() {
        Mobile.refresh()
    }

    fun deleteSubscription() {
        Mobile.deleteSubscription()
    }

    fun servers(): List<ServerItem> {
        val array = JSONArray(Mobile.serversJSON())
        val out = mutableListOf<ServerItem>()
        for (i in 0 until array.length()) {
            val item = array.getJSONObject(i)
            out.add(
                ServerItem(
                    index = item.getInt("index"),
                    name = item.optString("name"),
                    transport = item.optString("transport"),
                ),
            )
        }
        return out
    }

    fun select(index: Int) {
        Mobile.select(index.toLong())
    }

    fun setExternalDns(value: String) {
        Mobile.setExternalDNS(value)
    }

    fun start(lanIp: String, prefix: Int) {
        Mobile.start(lanIp, prefix.toLong())
    }

    fun stop() {
        Mobile.stop()
    }

    fun stopWithReason(reason: String) {
        Mobile.stopWithReason(reason)
    }

    fun healthy() {
        Mobile.healthy()
    }

    fun probeHttps() {
        Mobile.probeHTTPS()
    }

    fun redact(value: String): String = Mobile.redact(value)

    fun version(): String = Mobile.version()
}
