package com.vpnforfriends.gateway.compatibility

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.ProgressBar
import android.widget.TextView
import android.widget.Toast
import java.util.concurrent.Executors

class MainActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private lateinit var deviceInfoView: TextView
    private lateinit var resultsView: TextView
    private lateinit var overallView: TextView
    private lateinit var lanStatusView: TextView
    private lateinit var versionView: TextView
    private lateinit var progress: ProgressBar
    private lateinit var checkButton: Button
    private lateinit var repeatButton: Button
    private lateinit var shareButton: Button
    private lateinit var lanButton: Button
    private lateinit var lanStopButton: Button

    private var lastSession: DiagnosticSession? = null
    private var lanServer: LanHttpServer? = null
    private var lanExternalStatus: CheckStatus = CheckStatus.NOT_TESTED
    private var lanExternalSummary: String = "не выполнялась"
    private var busy = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        deviceInfoView = findViewById(R.id.deviceInfo)
        resultsView = findViewById(R.id.results)
        overallView = findViewById(R.id.overall)
        lanStatusView = findViewById(R.id.lanStatus)
        versionView = findViewById(R.id.version)
        progress = findViewById(R.id.progress)
        checkButton = findViewById(R.id.checkButton)
        repeatButton = findViewById(R.id.repeatButton)
        shareButton = findViewById(R.id.shareButton)
        lanButton = findViewById(R.id.lanButton)
        lanStopButton = findViewById(R.id.lanStopButton)

        versionView.text = getString(R.string.version_label, appVersion())
        requestLocalNetworkPermission()
        refreshDeviceInfo()

        checkButton.setOnClickListener { runDiagnostics() }
        repeatButton.setOnClickListener { runDiagnostics() }
        shareButton.setOnClickListener { shareResult() }
        lanButton.setOnClickListener { startLanTest() }
        lanStopButton.setOnClickListener { stopLanTest("остановлен пользователем") }
    }

    override fun onDestroy() {
        stopLanTest("приложение закрыто")
        executor.shutdownNow()
        super.onDestroy()
    }

    private fun refreshDeviceInfo() {
        val info = DeviceInfoCollector.collect(this, appVersion())
        deviceInfoView.text = ReportFormatter.formatDeviceInfo(info, includeLocalIp = true)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode == REQ_LOCAL_NETWORK && LocalNetworkPermission.granted(this)) {
            runDiagnostics()
        } else if (requestCode == REQ_LOCAL_NETWORK) {
            showLanPermissionNeeded()
        }
    }

    private fun runDiagnostics() {
        if (busy) return
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            requestLocalNetworkPermission()
            showLanPermissionNeeded()
            return
        }
        stopLanTest("проверка перезапущена")
        busy = true
        setBusyUi(true)
        overallView.setText(R.string.status_running)
        overallView.setTextColor(getColor(R.color.idle))
        executor.execute {
            val device = DeviceInfoCollector.collect(this, appVersion())
            val wifiIp = device.wifiIpv4.firstOrNull()
            val (tcp, udp) = PortDiagnostics.runAll(wifiIp)
            val tcp443 = tcp.firstOrNull { it.port == 443 }
            val overall = OverallStatusEvaluator.evaluate(tcp443)
            val session = DiagnosticSession(
                device = device,
                tcp = tcp,
                udp = udp,
                tcp443Local = tcp443,
                lanExternal = lanExternalStatus,
                lanExternalSummary = lanExternalSummary,
                overall = overall,
            )
            runOnUiThread {
                lastSession = session
                deviceInfoView.text = ReportFormatter.formatDeviceInfo(device, includeLocalIp = true)
                resultsView.text = ReportFormatter.formatUiResults(session)
                overallView.text = OverallStatusEvaluator.label(overall)
                overallView.setTextColor(
                    getColor(
                        when (overall) {
                            OverallStatus.PRELIMINARY_COMPATIBLE -> R.color.pass
                            OverallStatus.INCOMPATIBLE_TCP_443 -> R.color.fail
                            OverallStatus.NEEDS_FURTHER_CHECK -> R.color.warn
                        },
                    ),
                )
                busy = false
                setBusyUi(false)
                shareButton.isEnabled = true
                repeatButton.isEnabled = true
                lanButton.isEnabled = tcp443?.status == CheckStatus.PASS && device.wifiIpv4.isNotEmpty()
            }
        }
    }

    private fun startLanTest() {
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            requestLocalNetworkPermission()
            Toast.makeText(this, "Для LAN-проверки нужно разрешение на локальную сеть.", Toast.LENGTH_LONG).show()
            return
        }
        val session = lastSession
        val wifiIp = session?.device?.wifiIpv4?.firstOrNull()
        if (session?.tcp?.firstOrNull { it.port == 443 }?.status != CheckStatus.PASS) {
            Toast.makeText(this, R.string.lan_need_443, Toast.LENGTH_LONG).show()
            return
        }
        if (wifiIp.isNullOrBlank()) {
            Toast.makeText(this, R.string.lan_need_wifi, Toast.LENGTH_LONG).show()
            return
        }
        stopLanTest("перезапуск LAN-проверки")
        lanExternalStatus = CheckStatus.NOT_TESTED
        lanExternalSummary = "ожидается подключение с другого устройства"
        val server = LanHttpServer(
            bindAddress = wifiIp,
            onRequestServed = {
                lanExternalStatus = CheckStatus.PASS
                lanExternalSummary = "получен HTTP-запрос и отправлен фиксированный ответ"
            },
            onStopped = { reason ->
                runOnUiThread {
                    lanServer = null
                    lanStopButton.isEnabled = false
                    lanStopButton.visibility = View.GONE
                    lanButton.isEnabled = lastSession?.tcp?.firstOrNull { it.port == 443 }?.status == CheckStatus.PASS
                    if (lanExternalStatus != CheckStatus.PASS) {
                        lanExternalSummary = reason
                    }
                    lanStatusView.text = "LAN-сервер $reason.\n${getString(R.string.lan_note)}"
                    lastSession = lastSession?.copy(
                        lanExternal = lanExternalStatus,
                        lanExternalSummary = lanExternalSummary,
                    )
                    lastSession?.let { resultsView.text = ReportFormatter.formatUiResults(it) }
                }
            },
        )
        lanServer = server
        lanButton.isEnabled = false
        lanStopButton.visibility = View.VISIBLE
        lanStopButton.isEnabled = true
        lanStatusView.text = "${getString(R.string.lan_running)}\n${server.url}\n${getString(R.string.lan_note)}"
        server.start()
        executor.execute {
            // Mark external check as started; actual remote success is confirmed by the user.
            lanExternalSummary = "сервер запущен, ожидается проверка с другого устройства"
        }
    }

    private fun stopLanTest(reason: String) {
        lanServer?.stop()
        lanServer = null
        lanStopButton.isEnabled = false
        lanStopButton.visibility = View.GONE
        if (reason.isNotBlank() && lanStatusView.text.contains("http://")) {
            lanStatusView.text = "LAN-сервер $reason.\n${getString(R.string.lan_note)}"
        }
    }

    private fun shareResult() {
        val session = lastSession
        if (session == null) {
            Toast.makeText(this, R.string.share_need_result, Toast.LENGTH_SHORT).show()
            return
        }
        val report = ReportFormatter.formatShareReport(
            session.copy(
                lanExternal = lanExternalStatus,
                lanExternalSummary = lanExternalSummary,
            ),
        )
        val intent = Intent(Intent.ACTION_SEND).apply {
            type = "text/plain"
            putExtra(Intent.EXTRA_SUBJECT, "VFF Gateway Compatibility Test")
            putExtra(Intent.EXTRA_TEXT, report)
        }
        startActivity(Intent.createChooser(intent, getString(R.string.share_result)))
    }

    private fun setBusyUi(running: Boolean) {
        progress.visibility = if (running) View.VISIBLE else View.GONE
        checkButton.isEnabled = !running
        repeatButton.isEnabled = !running && lastSession != null
        shareButton.isEnabled = !running && lastSession != null
        lanButton.isEnabled = !running && lastSession?.tcp?.firstOrNull { it.port == 443 }?.status == CheckStatus.PASS
    }

    private fun requestLocalNetworkPermission() {
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            requestPermissions(arrayOf(LocalNetworkPermission.permissionName()), REQ_LOCAL_NETWORK)
        }
    }

    private fun showLanPermissionNeeded() {
        overallView.text = "Требуется дополнительная проверка"
        overallView.setTextColor(getColor(R.color.warn))
        resultsView.text = "На Android 17 нужно разрешение ACCESS_LOCAL_NETWORK. Отказ в этом разрешении не означает несовместимость TCP/443."
        lanButton.isEnabled = false
    }

    private fun appVersion(): String {
        return try {
            packageManager.getPackageInfo(packageName, 0).versionName ?: "0.1.0"
        } catch (_: Exception) {
            "0.1.0"
        }
    }

    companion object {
        private const val REQ_LOCAL_NETWORK = 17
    }
}
