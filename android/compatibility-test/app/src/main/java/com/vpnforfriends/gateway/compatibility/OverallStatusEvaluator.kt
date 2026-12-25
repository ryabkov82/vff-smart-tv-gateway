package com.vpnforfriends.gateway.compatibility

object OverallStatusEvaluator {
    fun evaluate(tcp443: PortCheckResult?): OverallStatus {
        if (tcp443 == null || tcp443.status == CheckStatus.NOT_TESTED) {
            return OverallStatus.NEEDS_FURTHER_CHECK
        }
        return when (tcp443.status) {
            CheckStatus.PASS -> OverallStatus.PRELIMINARY_COMPATIBLE
            CheckStatus.PERMISSION_DENIED -> OverallStatus.INCOMPATIBLE_TCP_443
            else -> OverallStatus.NEEDS_FURTHER_CHECK
        }
    }

    fun label(status: OverallStatus): String = when (status) {
        OverallStatus.PRELIMINARY_COMPATIBLE -> "Предварительно совместимо"
        OverallStatus.INCOMPATIBLE_TCP_443 -> "Не совместимо по TCP/443"
        OverallStatus.NEEDS_FURTHER_CHECK -> "Требуется дополнительная проверка"
    }
}
