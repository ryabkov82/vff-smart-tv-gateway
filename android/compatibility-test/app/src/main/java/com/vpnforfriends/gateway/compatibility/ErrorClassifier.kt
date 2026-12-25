package com.vpnforfriends.gateway.compatibility

object ErrorClassifier {
    const val EPERM = 1
    const val EACCES = 13
    const val EADDRINUSE = 98
    const val EADDRNOTAVAIL = 99
    const val ENETUNREACH = 101
    const val ETIMEDOUT = 110
    const val ECONNREFUSED = 111

    fun classify(error: Throwable): Pair<CheckStatus, ErrorDetails> {
        val details = detailsOf(error)
        val status = when {
            isTimeout(error, details) -> CheckStatus.TIMEOUT
            details.errno == EADDRINUSE || containsAny(details, "EADDRINUSE", "Address already in use") ->
                CheckStatus.ADDRESS_IN_USE
            details.errno == EACCES || details.errno == EPERM ||
                containsAny(details, "EACCES", "EPERM", "Permission denied", "permission denied") ->
                CheckStatus.PERMISSION_DENIED
            details.errno == ENETUNREACH || details.errno == EADDRNOTAVAIL ||
                containsAny(details, "ENETUNREACH", "EADDRNOTAVAIL", "Network is unreachable", "Cannot assign requested address") ->
                CheckStatus.NETWORK_UNAVAILABLE
            else -> CheckStatus.ERROR
        }
        return status to details
    }

    fun detailsOf(error: Throwable): ErrorDetails {
        val errnoHolder = findErrno(error)
        return ErrorDetails(
            exceptionType = error.javaClass.name,
            message = (error.message ?: "").ifBlank { error.toString() },
            errno = errnoHolder?.first,
            errnoName = errnoHolder?.second ?: errnoNameFromMessage(error),
        )
    }

    private fun isTimeout(error: Throwable, details: ErrorDetails): Boolean {
        if (details.errno == ETIMEDOUT) return true
        var current: Throwable? = error
        while (current != null) {
            val name = current.javaClass.name
            if (name.endsWith("SocketTimeoutException") || name.endsWith("TimeoutException")) {
                return true
            }
            val message = current.message ?: ""
            if (message.contains("timed out", ignoreCase = true) ||
                message.contains("timeout", ignoreCase = true)
            ) {
                return true
            }
            current = current.cause
        }
        return false
    }

    private fun containsAny(details: ErrorDetails, vararg needles: String): Boolean {
        val haystack = buildString {
            append(details.message)
            append(' ')
            append(details.errnoName ?: "")
            append(' ')
            append(details.exceptionType)
        }
        return needles.any { haystack.contains(it, ignoreCase = true) }
    }

    private fun findErrno(error: Throwable): Pair<Int, String?>? {
        var current: Throwable? = error
        while (current != null) {
            val errno = readErrno(current)
            if (errno != null) {
                return errno to errnoName(errno)
            }
            current = current.cause
        }
        val fromMessage = errnoNameFromMessage(error)
        val mapped = when (fromMessage) {
            "EPERM" -> EPERM
            "EACCES" -> EACCES
            "EADDRINUSE" -> EADDRINUSE
            "EADDRNOTAVAIL" -> EADDRNOTAVAIL
            "ENETUNREACH" -> ENETUNREACH
            "ETIMEDOUT" -> ETIMEDOUT
            "ECONNREFUSED" -> ECONNREFUSED
            else -> null
        }
        return mapped?.let { it to fromMessage }
    }

    private fun readErrno(error: Throwable): Int? {
        return try {
            val method = error.javaClass.methods.firstOrNull { it.name == "getErrno" && it.parameterCount == 0 }
            (method?.invoke(error) as? Int)
        } catch (_: Exception) {
            null
        } ?: try {
            val field = error.javaClass.fields.firstOrNull { it.name == "errno" }
            field?.getInt(error)
        } catch (_: Exception) {
            null
        }
    }

    private fun errnoNameFromMessage(error: Throwable): String? {
        var current: Throwable? = error
        val regex = Regex("\\bE[A-Z0-9]+\\b")
        while (current != null) {
            val match = regex.find(current.message ?: "")
            if (match != null) return match.value
            current = current.cause
        }
        return null
    }

    fun errnoName(errno: Int): String = when (errno) {
        EPERM -> "EPERM"
        EACCES -> "EACCES"
        EADDRINUSE -> "EADDRINUSE"
        EADDRNOTAVAIL -> "EADDRNOTAVAIL"
        ENETUNREACH -> "ENETUNREACH"
        ETIMEDOUT -> "ETIMEDOUT"
        ECONNREFUSED -> "ECONNREFUSED"
        else -> "errno=$errno"
    }
}
