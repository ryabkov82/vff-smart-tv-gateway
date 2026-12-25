package com.vpnforfriends.gateway.compatibility

object ReportFormatter {
    fun formatShareReport(session: DiagnosticSession): String {
        val device = session.device
        val tcp443 = session.tcp.firstOrNull { it.port == 443 }
        return buildString {
            appendLine("VFF Gateway Compatibility Test")
            appendLine("Version: ${device.appVersion}")
            appendLine()
            appendLine("Manufacturer: ${device.manufacturer}")
            appendLine("Model: ${device.model}")
            appendLine("Android: ${device.androidRelease}")
            appendLine("SDK: ${device.sdkInt}")
            appendLine("Security patch: ${device.securityPatch}")
            appendLine("Google Play system update: ${device.playSystemUpdate}")
            appendLine("Kernel: ${device.kernel}")
            appendLine("ABI: ${device.abis}")
            appendLine("UID: ${device.uid}")
            appendLine("Checked at: ${device.checkedAt}")
            appendLine("Wi-Fi: ${if (device.wifiConnected) "yes" else "no"}")
            appendLine()
            session.tcp.forEach { appendLine(formatPortLine(it)) }
            appendLine()
            session.udp.forEach { appendLine(formatPortLine(it)) }
            appendLine()
            appendLine("TCP/443 local connection: ${formatLocal(tcp443)}")
            appendLine("TCP/443 LAN external connection: ${session.lanExternal} (${session.lanExternalSummary})")
            appendLine()
            appendLine("Result: ${OverallStatusEvaluator.label(session.overall)}")
            session.tcp.plus(session.udp).forEach { result ->
                result.error?.let { error ->
                    appendLine()
                    appendLine("${result.protocol}/${result.port} error:")
                    appendLine("  exception: ${error.exceptionType}")
                    appendLine("  message: ${error.message}")
                    appendLine("  errno: ${formatErrno(error)}")
                }
            }
        }.trimEnd() + "\n"
    }

    fun formatDeviceInfo(device: DeviceInfo, includeLocalIp: Boolean): String {
        return buildString {
            appendLine("Производитель: ${device.manufacturer}")
            appendLine("Модель: ${device.model}")
            appendLine("Android: ${device.androidRelease}")
            appendLine("API level: ${device.sdkInt}")
            appendLine("Обновление безопасности: ${device.securityPatch}")
            appendLine("Google Play system update: ${device.playSystemUpdate}")
            appendLine("Ядро Linux: ${device.kernel}")
            appendLine("ABI: ${device.abis}")
            appendLine("UID процесса: ${device.uid}")
            appendLine("Версия приложения: ${device.appVersion}")
            appendLine("Дата и время: ${device.checkedAt}")
            appendLine("Wi-Fi: ${if (device.wifiConnected) "активен" else "нет"}")
            if (includeLocalIp) {
                val addresses = if (device.wifiIpv4.isEmpty()) "нет" else device.wifiIpv4.joinToString(", ")
                append("Локальные IPv4 Wi-Fi: $addresses")
            } else {
                append("Локальные IPv4 Wi-Fi: скрыты в отчёте")
            }
        }
    }

    fun formatPortLine(result: PortCheckResult): String {
        val errorSuffix = result.error?.let { " [${it.exceptionType}; errno=${formatErrno(it)}; ${it.message}]" } ?: ""
        return "${result.protocol}/${result.port}: ${result.status} — ${result.summary}$errorSuffix"
    }

    fun formatUiResults(session: DiagnosticSession): String {
        return buildString {
            session.tcp.forEach { result ->
                appendLine(uiMark(result.status) + " " + formatPortLine(result))
                if (result.wifiLocalStatus != CheckStatus.NOT_TESTED) {
                    appendLine("    Wi-Fi local: ${result.wifiLocalStatus} — ${result.wifiLocalSummary}")
                }
            }
            appendLine()
            session.udp.forEach { result ->
                appendLine(uiMark(result.status) + " " + formatPortLine(result))
            }
            appendLine()
            append("TCP/443 LAN external: ${session.lanExternal} — ${session.lanExternalSummary}")
        }
    }

    private fun formatLocal(tcp443: PortCheckResult?): String {
        if (tcp443 == null) return "NOT_TESTED"
        return "${tcp443.wifiLocalStatus} (${tcp443.wifiLocalSummary})"
    }

    private fun formatErrno(error: ErrorDetails): String {
        return when {
            error.errno != null && error.errnoName != null -> "${error.errno} ${error.errnoName}"
            error.errno != null -> error.errno.toString()
            error.errnoName != null -> error.errnoName
            else -> "unavailable"
        }
    }

    private fun uiMark(status: CheckStatus): String = when (status) {
        CheckStatus.PASS -> "[PASS]"
        CheckStatus.NOT_TESTED -> "[----]"
        CheckStatus.ADDRESS_IN_USE, CheckStatus.TIMEOUT, CheckStatus.NETWORK_UNAVAILABLE -> "[WARN]"
        else -> "[FAIL]"
    }
}
