package com.vpnforfriends.gateway

import android.Manifest
import android.app.Activity
import android.content.ClipboardManager
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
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

    private var servers: List<ServerItem> = emptyList()
    private var lastCompat: CompatibilityResult? = null
    private var lastWifiIp: String? = null
    private var callback: ConnectivityManager.NetworkCallback? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        bindViews()
        versionView.text = getString(R.string.version_label, appVersion())
        requestNotificationPermission()
        executor.execute {
            runCatching { GatewayCore.init(this) }
            runOnUiThread { refreshAll() }
        }
        findViewById<Button>(R.id.pasteButton).setOnClickListener { pasteUrl() }
        findViewById<Button>(R.id.importButton).setOnClickListener { importSubscription() }
        findViewById<Button>(R.id.refreshButton).setOnClickListener { refreshSubscription() }
        findViewById<Button>(R.id.deleteButton).setOnClickListener { deleteSubscription() }
        findViewById<Button>(R.id.checkButton).setOnClickListener { runCompatibility() }
        startButton.setOnClickListener { startGateway() }
        stopButton.setOnClickListener { stopGateway() }
        serverSpinner.setOnItemSelectedListener(object : android.widget.AdapterView.OnItemSelectedListener {
            override fun onItemSelected(parent: android.widget.AdapterView<*>?, view: android.view.View?, position: Int, id: Long) {
                val item = servers.getOrNull(position) ?: return
                executor.execute {
                    runCatching { GatewayCore.select(item.index) }
                    runOnUiThread { refreshStatus() }
                }
            }
            override fun onNothingSelected(parent: android.widget.AdapterView<*>?) {}
        })
        registerNetworkCallback()
    }

    override fun onResume() {
        super.onResume()
        refreshAll()
        statusView.post(statusPoll)
    }

    override fun onPause() {
        statusView.removeCallbacks(statusPoll)
        super.onPause()
    }

    override fun onDestroy() {
        callback?.let {
            val manager = getSystemService(ConnectivityManager::class.java)
            runCatching { manager.unregisterNetworkCallback(it) }
        }
        executor.shutdownNow()
        super.onDestroy()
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
    }

    private fun refreshAll() {
        executor.execute {
            val wifi = WifiCollector.select(this)
            val compat = lastCompat ?: CompatibilityChecker.run(wifi)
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
                statusView.text = "Состояние: ${GatewayService.stateLabel(if (snap.state == "running" && !running) "error" else snap.state)}"
                subscriptionView.text = when (snap.subscriptionState) {
                    "imported" -> "Подписка: импортирована"
                    else -> "Подписка: не импортирована"
                }
                protocolView.text = "Протокол: ${snap.selectedTransport.ifBlank { "не выбран" }}"
                coreView.text = "VPN-ядро: ${if (snap.coreRunning) "запущено" else "остановлено"}"
                gatewayView.text = "Шлюз: ${GatewayService.stateLabel(snap.state)}"
                if (dnsInput.text.isNullOrBlank() && snap.externalDns.isNotBlank()) {
                    dnsInput.setText(snap.externalDns)
                }
                diagnosticsView.text = buildDiagnostics(snap)
                startButton.isEnabled = snap.state != "running" && snap.state != "starting"
                stopButton.isEnabled = snap.state == "running" || snap.state == "starting" || snap.state == "error"
            }
        }
    }

    private fun refreshServers() {
        executor.execute {
            val list = runCatching { GatewayCore.servers() }.getOrDefault(emptyList())
            servers = list
            runOnUiThread {
                val labels = if (list.isEmpty()) listOf("Сервер не выбран") else list.map { "${it.name} · ${it.transport}" }
                serverSpinner.adapter = ArrayAdapter(this, android.R.layout.simple_spinner_dropdown_item, labels)
                val snap = runCatching { GatewayCore.snapshot() }.getOrNull()
                val selected = list.indexOfFirst { it.index == snap?.selectedIndex }
                if (selected >= 0) serverSpinner.setSelection(selected)
            }
        }
    }

    private fun runCompatibility() {
        executor.execute {
            val wifi = WifiCollector.select(this)
            val compat = CompatibilityChecker.run(wifi)
            lastCompat = compat
            runOnUiThread {
                renderWifi(wifi)
                renderCompat(compat)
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
        val compat = lastCompat
        if (compat?.tcp443 != CheckStatus.PASS) {
            Toast.makeText(this, "Сначала выполните успешную проверку TCP/443", Toast.LENGTH_LONG).show()
            return
        }
        val dns = dnsInput.text.toString().trim()
        statusView.text = "Состояние: запуск"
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
        GatewayService.stop(this)
        executor.execute {
            runCatching { GatewayCore.stop() }
            runOnUiThread { refreshStatus() }
        }
    }

    private fun renderWifi(wifi: SelectedWifi) {
        wifiView.text = if (wifi.primaryAddress.isNullOrBlank()) {
            "Wi-Fi IPv4: нет"
        } else {
            "Wi-Fi IPv4: ${wifi.primaryAddress}"
        }
        val previous = lastWifiIp
        if (!previous.isNullOrBlank() && previous != wifi.primaryAddress) {
            executor.execute {
                runCatching { GatewayCore.stop() }
                GatewayService.stop(this)
                runOnUiThread {
                    Toast.makeText(this, "Wi-Fi адрес изменился. Запустите шлюз снова.", Toast.LENGTH_LONG).show()
                    refreshStatus()
                }
            }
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
            append("URL подписки в диагностике не отображается.")
        }
    }

    private fun registerNetworkCallback() {
        val manager = getSystemService(ConnectivityManager::class.java)
        val request = NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .build()
        val cb = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) = refreshAll()
            override fun onLost(network: Network) = refreshAll()
            override fun onLinkPropertiesChanged(network: Network, linkProperties: android.net.LinkProperties) = refreshAll()
        }
        callback = cb
        manager.registerNetworkCallback(request, cb)
    }

    private fun requestNotificationPermission() {
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 10)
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
            packageManager.getPackageInfo(packageName, 0).versionName ?: "0.1.0-alpha.1"
        } catch (_: Exception) {
            "0.1.0-alpha.1"
        }
    }
}
