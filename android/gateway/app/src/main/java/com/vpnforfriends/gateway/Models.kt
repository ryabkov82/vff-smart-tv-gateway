package com.vpnforfriends.gateway

enum class CheckStatus {
    PASS,
    PERMISSION_DENIED,
    ADDRESS_IN_USE,
    TIMEOUT,
    NETWORK_UNAVAILABLE,
    ERROR,
    NOT_TESTED,
}

data class ErrorDetails(
    val exceptionType: String,
    val message: String,
    val errno: Int? = null,
    val errnoName: String? = null,
)

data class CompatibilityResult(
    val abiSupported: Boolean,
    val wifiConnected: Boolean,
    val wifiIpv4: String?,
    val prefixLength: Int?,
    val tcp443: CheckStatus,
    val tcp443Summary: String,
    val overall: String,
    val details: String,
)

data class ServerItem(
    val index: Int,
    val name: String,
    val transport: String,
)

data class GatewaySnapshot(
    val state: String,
    val message: String,
    val hasSubscription: Boolean,
    val subscriptionState: String,
    val selectedIndex: Int,
    val selectedName: String,
    val selectedTransport: String,
    val lanIp: String,
    val prefixLength: Int,
    val sniPort: Int,
    val coreRunning: Boolean,
    val sniListening: Boolean,
    val vpnReady: Boolean,
    val vpnMessage: String,
    val configLocked: Boolean,
    val externalDns: String,
    val version: String,
)
