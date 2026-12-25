package com.vpnforfriends.gateway

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class GatewayInstrumentedTest {
    @Test
    fun compatibilityCheckDoesNotCrashAndHidesSecrets() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        GatewayCore.init(context)
        val wifi = WifiCollector.select(context)
        val result = CompatibilityChecker.run(wifi)
        assertTrue(result.details.isNotBlank())
        val diagnostics = GatewayCore.redact("https://example.test/secret-token")
        assertFalse(diagnostics.contains("secret-token"))
        assertFalse(GatewayCore.snapshot().toString().contains("https://"))
    }
}
