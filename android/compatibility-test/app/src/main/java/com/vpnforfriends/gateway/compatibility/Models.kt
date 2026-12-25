package com.vpnforfriends.gateway.compatibility

enum class CheckStatus {
    PASS,
    PERMISSION_DENIED,
    ADDRESS_IN_USE,
    TIMEOUT,
    NETWORK_UNAVAILABLE,
    ERROR,
    NOT_TESTED,
}

enum class OverallStatus {
    PRELIMINARY_COMPATIBLE,
    INCOMPATIBLE_TCP_443,
    NEEDS_FURTHER_CHECK,
}

data class ErrorDetails(
    val exceptionType: String,
    val message: String,
    val errno: Int? = null,
    val errnoName: String? = null,
)

data class PortCheckResult(
    val protocol: String,
    val port: Int,
    val status: CheckStatus,
    val summary: String,
    val error: ErrorDetails? = null,
    val wifiLocalStatus: CheckStatus = CheckStatus.NOT_TESTED,
    val wifiLocalSummary: String = "Не выполнялась",
)

data class DeviceInfo(
    val manufacturer: String,
    val model: String,
    val androidRelease: String,
    val sdkInt: Int,
    val securityPatch: String,
    val playSystemUpdate: String,
    val kernel: String,
    val abis: String,
    val uid: Int,
    val appVersion: String,
    val checkedAt: String,
    val wifiConnected: Boolean,
    val wifiIpv4: List<String>,
)

data class DiagnosticSession(
    val device: DeviceInfo,
    val tcp: List<PortCheckResult>,
    val udp: List<PortCheckResult>,
    val tcp443Local: PortCheckResult?,
    val lanExternal: CheckStatus,
    val lanExternalSummary: String,
    val overall: OverallStatus,
)
