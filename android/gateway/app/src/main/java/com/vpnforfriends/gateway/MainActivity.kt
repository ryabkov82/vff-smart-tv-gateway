package com.vpnforfriends.gateway

import android.Manifest
import android.app.Activity
import android.content.ClipboardManager
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.EditText
import android.widget.Spinner
import android.widget.TextView
import android.widget.Toast
import java.util.concurrent.Executors

class MainActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private lateinit var statusView: TextView
    private lateinit var compatView: TextView
    private lateinit var subscriptionView: TextView
    private lateinit var wifiView: TextView
    private lateinit var tcpView: TextView
    private lateinit var coreView: TextView
    private lateinit var gatewayView: TextView
    private lateinit var protocolView: TextView
    private lateinit var diagnosticsView: TextView
    private lateinit var versionView: TextView
    private lateinit var urlInput: EditText
    private lateinit var dnsInput: EditText
    private lateinit var serverSpinner: Spinner
    private lateinit var startButton: Button
    private lateinit var stopButton: Button
    private lateinit var importButton: Button
    private lateinit var refreshButton: Button
    private lateinit var deleteButton: Button
    private lateinit var pasteButton: Button

    private var servers: List<ServerItem> = emptyList()
    private var lastCompat: CompatibilityResult? = null
    private var lastWifiIp: String? = null
    private var ignoreSpinner = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        bindViews()
        versionView.text = getString(R.string.version_label, appVersion())
        requestRuntimePermissions()
        executor.execute {
            runCatching { GatewayCore.init(this) }
            runOnUiThread { refreshAll() }
        }
        pasteButton.setOnClickListener { pasteUrl() }
        importButton.setOnClickListener { importSubscription() }
        refreshButton.setOnClickListener { refreshSubscription() }
        deleteButton.setOnClickListener { deleteSubscription() }
        findViewById<Button>(R.id.checkButton).setOnClickListener { runCompatibility() }
        startButton.setOnClickListener { startGateway() }
        stopButton.setOnClickListener { stopGateway() }
        serverSpinner.setOnItemSelectedListener(object : android.widget.AdapterView.OnItemSelectedListener {
            override fun onItemSelected(parent: android.widget.AdapterView<*>?, view: android.view.View?, position: Int, id: Long) {
                if (ignoreSpinner) return
                val item = servers.getOrNull(position) ?: return
                executor.execute {
                    runCatching { GatewayCore.select(item.index) }
                    runOnUiThread { refreshStatus() }
                }
            }
            override fun onNothingSelected(parent: android.widget.AdapterView<*>?) {}
        })
    }

    override fun onResume() {
        super.onResume()
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            lastCompat = null
        }
        refreshAll()
        statusView.post(statusPoll)
    }

    override fun onPause() {
        statusView.removeCallbacks(statusPoll)
        super.onPause()
    }

    override fun onDestroy() {
        executor.shutdownNow()
        super.onDestroy()
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode == REQ_LOCAL_NETWORK) {
            lastCompat = null
            refreshAll()
        }
    }

    private fun bindViews() {
        statusView = findViewById(R.id.status)
        compatView = findViewById(R.id.compat)
        subscriptionView = findViewById(R.id.subscription)
        wifiView = findViewById(R.id.wifi)
        tcpView = findViewById(R.id.tcp)
        coreView = findViewById(R.id.core)
        gatewayView = findViewById(R.id.gateway)
        protocolView = findViewById(R.id.protocol)
        diagnosticsView = findViewById(R.id.diagnostics)
        versionView = findViewById(R.id.version)
        urlInput = findViewById(R.id.urlInput)
        dnsInput = findViewById(R.id.dnsInput)
        serverSpinner = findViewById(R.id.serverSpinner)
        startButton = findViewById(R.id.startButton)
        stopButton = findViewById(R.id.stopButton)
        importButton = findViewById(R.id.importButton)
        refreshButton = findViewById(R.id.refreshButton)
        deleteButton = findViewById(R.id.deleteButton)
        pasteButton = findViewById(R.id.pasteButton)
    }

    private fun refreshAll() {
        executor.execute {
            val wifi = WifiCollector.select(this)
            val lanGranted = LocalNetworkPermission.granted(this)
            val compat = lastCompat ?: CompatibilityChecker.run(wifi, lanGranted)
            lastCompat = compat
            runOnUiThread {
                renderWifi(wifi)
                renderCompat(compat)
                refreshStatus()
                refreshServers()
            }
        }
    }

    private fun refreshStatus() {
        executor.execute {
            val snap = runCatching { GatewayCore.snapshot() }.getOrNull()
            runOnUiThread {
                if (snap == null) {
                    statusView.text = "Состояние: ошибка"
                    return@runOnUiThread
                }
                val running = snap.state == "running" && snap.coreRunning && snap.sniListening
                val state = if (snap.state == "running" && !running) "error" else snap.state
                statusView.text = GatewayUiPolicy.statusLine(state, snap.message)
                subscriptionView.text = when (snap.subscriptionState) {
                    "imported" -> "Подписка: импортирована"
                    else -> "Подписка: не импортирована"
                }
                protocolView.text = "Протокол: ${snap.selectedTransport.ifBlank { "не выбран" }}"
                coreView.text = GatewayUiPolicy.vpnLine(snap.coreRunning, snap.vpnReady, snap.vpnMessage)
                gatewayView.text = "Шлюз: ${GatewayService.stateLabel(snap.state)}"
                if (dnsInput.text.isNullOrBlank() && snap.externalDns.isNotBlank()) {
                    dnsInput.setText(snap.externalDns)
                }
                diagnosticsView.text = buildDiagnostics(snap)
                val lanGranted = LocalNetworkPermission.granted(this)
                val tcpPass = lastCompat?.tcp443 == CheckStatus.PASS
                startButton.isEnabled = GatewayUiPolicy.startEnabled(snap.state, lanGranted, tcpPass)
                stopButton.isEnabled = GatewayUiPolicy.stopEnabled(snap.state)
                val configEnabled = GatewayUiPolicy.configEnabled(snap.state)
                importButton.isEnabled = configEnabled
                refreshButton.isEnabled = configEnabled
                deleteButton.isEnabled = configEnabled
                pasteButton.isEnabled = configEnabled
                urlInput.isEnabled = configEnabled
                serverSpinner.isEnabled = configEnabled
            }
        }
    }

    private fun refreshServers() {
        executor.execute {
            val list = runCatching { GatewayCore.servers() }.getOrDefault(emptyList())
            servers = list
            runOnUiThread {
                ignoreSpinner = true
                val labels = if (list.isEmpty()) listOf("Сервер не выбран") else list.map { "${it.name} · ${it.transport}" }
                serverSpinner.adapter = ArrayAdapter(this, android.R.layout.simple_spinner_dropdown_item, labels)
                val snap = runCatching { GatewayCore.snapshot() }.getOrNull()
                val selected = list.indexOfFirst { it.index == snap?.selectedIndex }
                if (selected >= 0) serverSpinner.setSelection(selected)
                ignoreSpinner = false
            }
        }
    }

    private fun runCompatibility() {
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            requestLocalNetworkPermission()
            return
        }
        executor.execute {
            val wifi = WifiCollector.select(this)
            val compat = CompatibilityChecker.run(wifi, LocalNetworkPermission.granted(this))
            lastCompat = compat
            runOnUiThread {
                renderWifi(wifi)
                renderCompat(compat)
                refreshStatus()
            }
        }
    }

    private fun pasteUrl() {
        val clipboard = getSystemService(ClipboardManager::class.java)
        val text = clipboard.primaryClip?.getItemAt(0)?.coerceToText(this)?.toString().orEmpty()
        if (text.isBlank()) {
            Toast.makeText(this, "Буфер обмена пуст", Toast.LENGTH_SHORT).show()
            return
        }
        urlInput.setText(text.trim())
    }

    private fun importSubscription() {
        val url = urlInput.text.toString().trim()
        urlInput.setText("")
        executor.execute {
            try {
                GatewayCore.importUrl(url)
                runOnUiThread {
                    Toast.makeText(this, "Подписка импортирована", Toast.LENGTH_SHORT).show()
                    refreshAll()
                }
            } catch (error: Exception) {
                val message = GatewayCore.redact(error.message ?: "ошибка импорта")
                android.util.Log.e("VFFGateway", "import failed: $message")
                runOnUiThread {
                    Toast.makeText(this, message, Toast.LENGTH_LONG).show()
                    refreshStatus()
                }
            }
        }
    }

    private fun refreshSubscription() {
        executor.execute {
            try {
                GatewayCore.refresh()
                runOnUiThread {
                    Toast.makeText(this, "Подписка обновлена", Toast.LENGTH_SHORT).show()
                    refreshAll()
                }
            } catch (error: Exception) {
                runOnUiThread {
                    Toast.makeText(this, GatewayCore.redact(error.message ?: "ошибка обновления"), Toast.LENGTH_LONG).show()
                }
            }
        }
    }

    private fun deleteSubscription() {
        executor.execute {
            try {
                GatewayCore.deleteSubscription()
                runOnUiThread {
                    Toast.makeText(this, "Подписка удалена", Toast.LENGTH_SHORT).show()
                    refreshAll()
                }
            } catch (error: Exception) {
                runOnUiThread {
                    Toast.makeText(this, GatewayCore.redact(error.message ?: "ошибка удаления"), Toast.LENGTH_LONG).show()
                }
            }
        }
    }

    private fun startGateway() {
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            Toast.makeText(this, "Разрешите доступ к локальной сети, затем повторите запуск.", Toast.LENGTH_LONG).show()
            requestLocalNetworkPermission()
            return
        }
        val compat = lastCompat
        if (compat?.tcp443 != CheckStatus.PASS) {
            Toast.makeText(this, "Сначала выполните успешную проверку TCP/443", Toast.LENGTH_LONG).show()
            return
        }
        val dns = dnsInput.text.toString().trim()
        statusView.text = "Состояние: запуск"
        startButton.isEnabled = false
        executor.execute {
            val wifi = WifiCollector.select(this)
            val lanIp = wifi.primaryAddress
            if (lanIp.isNullOrBlank()) {
                runOnUiThread {
                    Toast.makeText(this, "Нет физического Wi-Fi IPv4", Toast.LENGTH_LONG).show()
                    refreshStatus()
                }
                return@execute
            }
            runCatching { GatewayCore.setExternalDns(dns) }
            lastWifiIp = lanIp
            GatewayService.start(this, lanIp, wifi.prefixLength ?: 24)
            Thread.sleep(800)
            runOnUiThread { refreshStatus() }
        }
    }

    private fun stopGateway() {
        stopButton.isEnabled = false
        GatewayService.stop(this)
        executor.execute {
            Thread.sleep(400)
            runOnUiThread { refreshStatus() }
        }
    }

    private fun renderWifi(wifi: SelectedWifi) {
        wifiView.text = if (wifi.primaryAddress.isNullOrBlank()) {
            "Wi-Fi IPv4: нет"
        } else {
            "Wi-Fi IPv4: ${wifi.primaryAddress}"
        }
        lastWifiIp = wifi.primaryAddress
    }

    private fun renderCompat(compat: CompatibilityResult) {
        compatView.text = "Совместимость: ${compat.overall}. ${compat.details}"
        tcpView.text = "TCP/443: ${compat.tcp443} — ${compat.tcp443Summary}"
    }

    private fun buildDiagnostics(snap: GatewaySnapshot): String {
        return buildString {
            appendLine("Диагностика")
            appendLine("Версия ядра: ${snap.version}")
            appendLine("Подписка: ${snap.subscriptionState}")
            appendLine("Сервер: ${snap.selectedName.ifBlank { "не выбран" }}")
            appendLine("LAN: ${snap.lanIp.ifBlank { lastWifiIp ?: "нет" }}")
            appendLine("SNI: ${if (snap.sniListening) "слушает" else "нет"}")
            appendLine("VPN: ${if (snap.vpnReady) "подтверждён" else "не подтверждён"}")
            if (snap.message.isNotBlank()) {
                appendLine("Сообщение: ${GatewayCore.redact(snap.message)}")
            }
            append("URL подписки в диагностике не отображается.")
        }
    }

    private fun requestRuntimePermissions() {
        val needed = mutableListOf<String>()
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            needed += Manifest.permission.POST_NOTIFICATIONS
        }
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            needed += LocalNetworkPermission.permissionName()
        }
        if (needed.isNotEmpty()) {
            requestPermissions(needed.toTypedArray(), REQ_LOCAL_NETWORK)
        }
    }

    private fun requestLocalNetworkPermission() {
        if (LocalNetworkPermission.required() && !LocalNetworkPermission.granted(this)) {
            requestPermissions(arrayOf(LocalNetworkPermission.permissionName()), REQ_LOCAL_NETWORK)
        }
    }

    private val statusPoll = object : Runnable {
        override fun run() {
            refreshStatus()
            statusView.postDelayed(this, 2000)
        }
    }

    private fun appVersion(): String {
        return try {
            packageManager.getPackageInfo(packageName, 0).versionName ?: "0.1.0-alpha.2"
        } catch (_: Exception) {
            "0.1.0-alpha.2"
        }
    }

    companion object {
        private const val REQ_LOCAL_NETWORK = 17
    }
}
