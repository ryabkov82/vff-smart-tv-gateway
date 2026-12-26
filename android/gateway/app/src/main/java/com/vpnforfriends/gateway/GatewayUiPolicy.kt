package com.vpnforfriends.gateway

object GatewayUiPolicy {
    fun startEnabled(state: String, lanGranted: Boolean, tcpPass: Boolean): Boolean {
        return lanGranted && tcpPass && state != "running" && state != "starting" && state != "stopping"
    }

    fun stopEnabled(state: String): Boolean {
        return state == "running" || state == "starting" || state == "stopping" || state == "error"
    }

    fun configEnabled(state: String): Boolean {
        return state != "running" && state != "starting" && state != "stopping"
    }

    fun statusLine(state: String, message: String): String {
        val label = GatewayService.stateLabel(state)
        return if (message.isBlank()) "Состояние: $label" else "Состояние: $label. $message"
    }

    fun vpnLine(coreRunning: Boolean, vpnReady: Boolean, vpnMessage: String): String {
        return when {
            !coreRunning -> "VPN-ядро: остановлено"
            vpnReady -> "VPN-ядро: запущено, удалённое соединение подтверждено"
            vpnMessage.isNotBlank() -> "VPN-ядро: запущено. $vpnMessage"
            else -> "VPN-ядро: запущено, удалённое соединение не подтверждено"
        }
    }
}
