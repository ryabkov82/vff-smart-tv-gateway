import { Call } from "/wails/runtime.js";

const $ = (id) => document.getElementById(id);
const stateLabel = {
  stopped: "Остановлен",
  starting: "Запуск",
  running: "Работает",
  stopping: "Остановка",
  error: "Ошибка",
};
const subLabel = {
  missing: "Не импортирована",
  imported: "Импортирована",
  update_error: "Ошибка обновления",
};

let setupMode = false;
let settingsFilled = false;
let busy = false;

function showError(err) {
  const text = err && err.message ? err.message : String(err || "");
  $("error").hidden = !text;
  $("error").textContent = text;
}

function showInfo(text) {
  $("info").hidden = !text;
  $("info").textContent = text || "";
}

function setBusy(v) {
  busy = v;
  $("start").disabled = v;
  $("stop").disabled = v;
  $("save-setup").disabled = v;
  $("cancel-setup").disabled = v;
  $("refresh-sub").disabled = v;
  $("replace-sub").disabled = v;
  $("confirm-replace").disabled = v;
}

function isFirstSetup(snap) {
  return snap.needs_setup && !setupMode;
}

async function refresh() {
  const snap = await Call.ByName("main.GUI.Snapshot");
  $("status-line").textContent = stateLabel[snap.state] || snap.state;
  $("status-line").className = "status " + snap.state;
  const needSetup = setupMode || snap.needs_setup;
  $("setup").hidden = !needSetup;
  $("main").hidden = needSetup;
  if (needSetup) {
    await showSetup(snap);
    return;
  }
  settingsFilled = false;
  $("dns-ip").textContent = snap.dns_address || "—";
  $("tv-list").textContent = (snap.tv_ips || []).join(", ") || "—";
  $("upstream-view").textContent = snap.upstream_dns || "—";
  $("warn").textContent = snap.restore_dns_warning || "";
  $("transport").textContent = snap.selected_name
    ? (snap.selected_name + " · " + (snap.selected_transport || ""))
    : "Сервер не выбран";
  $("start").disabled = busy || snap.state === "running" || snap.state === "starting" || snap.state === "stopping";
  $("stop").disabled = busy || snap.state === "stopped" || snap.state === "stopping";
  $("server").disabled = !snap.can_change_server;
  if (snap.message && snap.state === "error") {
    showError(snap.message);
    showInfo("");
  } else if (snap.state !== "error") {
    showError("");
  }
  if (snap.state === "running" || snap.state === "starting" || snap.state === "stopping") {
    showInfo("");
  } else if (snap.state === "stopped" && snap.message) {
    showInfo(snap.message);
  }
  await fillServers(snap);
}

async function showSetup(snap) {
  const first = isFirstSetup(snap);
  $("setup-title").textContent = first ? "Первоначальная настройка" : "Настройки";
  $("first-sub").hidden = !first;
  $("later-sub").hidden = first;
  $("cancel-setup").hidden = first;
  $("save-setup").textContent = first ? "Сохранить и импортировать" : "Сохранить";
  $("sub-state").textContent = subLabel[snap.subscription_state] || subLabel.missing;
  if (!settingsFilled) {
    await fillSetup(snap);
    settingsFilled = true;
  }
}

async function fillSetup(snap) {
  const det = await Call.ByName("main.GUI.Detect");
  const sel = $("iface");
  const current = snap.lan_ip || det.suggested_lan || "";
  sel.innerHTML = "";
  (det.interfaces || []).forEach((iface) => {
    const opt = document.createElement("option");
    opt.value = iface.ip;
    opt.textContent = iface.name + " — " + iface.ip;
    sel.appendChild(opt);
  });
  $("lan-ip").value = current;
  if (current) {
    sel.value = current;
  }
  $("upstream-dns").value = snap.upstream_dns || det.suggested_dns || "";
  $("tv-ips").value = (snap.tv_ips && snap.tv_ips.length) ? snap.tv_ips.join(", ") : "";
  $("sub-url").value = "";
  $("replace-url").value = "";
  $("replace-box").hidden = true;
}

async function fillServers(snap) {
  let servers = [];
  try {
    servers = await Call.ByName("main.GUI.Servers");
  } catch (err) {
    servers = [];
  }
  const sel = $("server");
  const prev = String(snap.selected_index);
  sel.innerHTML = "";
  if (!snap.selected_name) {
    const placeholder = document.createElement("option");
    placeholder.value = "";
    placeholder.textContent = "Выберите сервер";
    sel.appendChild(placeholder);
  }
  servers.forEach((s) => {
    const opt = document.createElement("option");
    opt.value = String(s.index);
    opt.textContent = s.name + " · " + s.transport;
    sel.appendChild(opt);
  });
  if ([...sel.options].some((o) => o.value === prev)) {
    sel.value = prev;
  } else {
    sel.value = "";
  }
}

function networkInput() {
  return {
    lan_ip: $("lan-ip").value.trim(),
    tv_ips: $("tv-ips").value.split(",").map((s) => s.trim()).filter(Boolean),
    upstream_dns: $("upstream-dns").value.trim(),
  };
}

$("iface").addEventListener("change", async () => {
  $("lan-ip").value = $("iface").value;
  const det = await Call.ByName("main.GUI.Detect");
  if (det.suggested_dns) {
    $("upstream-dns").value = det.suggested_dns;
  }
});

$("save-setup").addEventListener("click", async () => {
  setBusy(true);
  showError("");
  try {
    const snapBefore = await Call.ByName("main.GUI.Snapshot");
    const first = isFirstSetup(snapBefore);
    await Call.ByName("main.GUI.SaveSetup", networkInput());
    if (first) {
      const url = $("sub-url").value.trim();
      if (url) {
        await Call.ByName("main.GUI.Import", url);
      }
      $("sub-url").value = "";
      const snap = await Call.ByName("main.GUI.Snapshot");
      if (!snap.has_subscription) {
        throw new Error("Импортируйте HTTPS-подписку VFF.");
      }
    }
    setupMode = false;
    settingsFilled = false;
    showInfo("Настройки сохранены.");
    await refresh();
  } catch (err) {
    $("sub-url").value = "";
    showError(err);
  } finally {
    setBusy(false);
  }
});

$("cancel-setup").addEventListener("click", async () => {
  setupMode = false;
  settingsFilled = false;
  $("replace-url").value = "";
  $("replace-box").hidden = true;
  showError("");
  showInfo("");
  await refresh();
});

$("refresh-sub").addEventListener("click", async () => {
  setBusy(true);
  showError("");
  try {
    await Call.ByName("main.GUI.Refresh");
    showInfo("Подписка обновлена.");
    const snap = await Call.ByName("main.GUI.Snapshot");
    $("sub-state").textContent = subLabel[snap.subscription_state] || subLabel.imported;
  } catch (err) {
    showError(err);
    const snap = await Call.ByName("main.GUI.Snapshot");
    $("sub-state").textContent = subLabel[snap.subscription_state] || subLabel.update_error;
  } finally {
    setBusy(false);
  }
});

$("replace-sub").addEventListener("click", () => {
  $("replace-box").hidden = false;
  $("replace-url").value = "";
  $("replace-url").focus();
});

$("confirm-replace").addEventListener("click", async () => {
  setBusy(true);
  showError("");
  try {
    const url = $("replace-url").value.trim();
    await Call.ByName("main.GUI.Import", url);
    $("replace-url").value = "";
    $("replace-box").hidden = true;
    showInfo("Подписка заменена.");
    const snap = await Call.ByName("main.GUI.Snapshot");
    $("sub-state").textContent = subLabel[snap.subscription_state] || subLabel.imported;
  } catch (err) {
    $("replace-url").value = "";
    showError(err);
    const snap = await Call.ByName("main.GUI.Snapshot");
    $("sub-state").textContent = subLabel[snap.subscription_state] || subLabel.update_error;
  } finally {
    setBusy(false);
  }
});

$("server").addEventListener("change", async () => {
  if ($("server").value === "") {
    return;
  }
  try {
    await Call.ByName("main.GUI.Select", Number($("server").value));
    await refresh();
  } catch (err) {
    showError(err);
  }
});

$("start").addEventListener("click", async () => {
  setBusy(true);
  showError("");
  showInfo("Запуск...");
  try {
    await Call.ByName("main.GUI.Start");
    await refresh();
  } catch (err) {
    showError(err);
    await refresh();
  } finally {
    setBusy(false);
  }
});

$("stop").addEventListener("click", async () => {
  setBusy(true);
  try {
    await Call.ByName("main.GUI.Stop");
    await refresh();
  } catch (err) {
    showError(err);
  } finally {
    setBusy(false);
  }
});

$("copy-dns").addEventListener("click", async () => {
  try {
    await Call.ByName("main.GUI.CopyDNS");
    showInfo("DNS-адрес скопирован.");
  } catch (err) {
    showError(err);
  }
});

$("open-setup").addEventListener("click", () => {
  setupMode = true;
  settingsFilled = false;
  refresh();
});

refresh().catch(showError);
setInterval(() => {
  if (!busy) {
    refresh().catch(showError);
  }
}, 700);
