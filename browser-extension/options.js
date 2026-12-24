// Options page: pairing, live status, collection preferences and the install
// checklist. All network and cookie access stays in the service worker.
import {
  DEFAULT_HOST,
  DEFAULT_PORT,
  buildBaseURL,
  hasOriginPermission,
  loadMuseBaseURL,
  loadPairingToken,
  loadPollingSettings,
  parseBaseURL,
  parsePort,
  requestOriginPermission,
  saveMuseAddress,
  savePairingToken,
  savePollingSettings,
} from "./config.js";

const hostInput = document.getElementById("host");
const portInput = document.getElementById("port");
const tokenInput = document.getElementById("pairing-token");
const preview = document.getElementById("preview");
const saveButton = document.getElementById("save");
const resetButton = document.getElementById("reset");
const grantButton = document.getElementById("grant");
const openLoginButton = document.getElementById("open-login");
const syncButton = document.getElementById("sync-now");
const intervalSelect = document.getElementById("interval");
const openOnJavdbSelect = document.getElementById("open-on-javdb");
const status = document.getElementById("status");
const access = document.getElementById("access");
const museStatus = document.getElementById("muse-status");
const javdbStatus = document.getElementById("javdb-status");
const syncNote = document.getElementById("sync-note");

function setStatus(kind, text) {
  status.dataset.kind = kind;
  status.textContent = text;
}

function currentBase() {
  const port = parsePort(portInput.value) || DEFAULT_PORT;
  return buildBaseURL(hostInput.value, port);
}

function renderPreview() {
  preview.textContent = currentBase();
  portInput.setAttribute("aria-invalid", parsePort(portInput.value) ? "false" : "true");
}

function formatTime(value) {
  const time = Number(value);
  if (!Number.isFinite(time) || time <= 0) return "";
  return new Date(time).toLocaleString("zh-CN", { hour12: false });
}

function renderConnectionStatus(current) {
  const connected = Boolean(current?.museConnected);
  const loggedIn = Boolean(current?.loggedIn);
  museStatus.className = `status-row ${connected ? "" : "off"}`;
  museStatus.lastElementChild.textContent = connected
    ? `Muse 已连接 · ${current?.museBase ?? currentBase()}`
    : current?.paired === false
      ? "尚未填写配对令牌"
      : current?.lastError
        ? `无法连接 Muse · ${current.lastError}`
        : "无法连接 Muse · 等待 Muse 启动";

  javdbStatus.className = `status-row ${!connected ? "off" : loggedIn ? "" : "warn"}`;
  javdbStatus.lastElementChild.textContent = !connected
    ? "连接 Muse 后检查 JavDB 登录态"
    : loggedIn
      ? "已登录 JavDB · 登录态有效"
      : "尚未登录 JavDB";

  const lastSync = formatTime(current?.lastSyncAt);
  if (current?.currentCode) {
    syncNote.textContent = `正在采集 ${current.currentCode}…`;
  } else if (!connected) {
    syncNote.textContent = "打开 JavDB 详情页时会先等待 Muse 恢复连接。";
  } else if (!loggedIn) {
    syncNote.textContent = "请在浏览器中打开 JavDB 并登录；评论采集需要登录态。";
  } else if (lastSync) {
    syncNote.textContent = `上次采集：${lastSync} · 评分与热门评论。`;
  } else {
    syncNote.textContent = "打开 JavDB 详情页时会自动采集当前作品；扩展不会在后台搜索或请求 JavDB。";
  }
}

async function refreshStatus() {
  try {
    const current = await chrome.runtime.sendMessage({ type: "extensionStatus" });
    renderConnectionStatus(current);
    return current;
  } catch {
    renderConnectionStatus({});
    return {};
  }
}

async function refreshAccess() {
  const base = currentBase();
  const granted = await hasOriginPermission(base);
  access.dataset.kind = granted ? "ok" : "warn";
  access.textContent = granted
    ? `已获准访问 ${base}`
    : `${base} 还需要授权（浏览器要求用户亲自确认非默认端口）。`;
  grantButton.hidden = granted;
  return granted;
}

async function waitForBackground(seconds = 8) {
  const deadline = Date.now() + seconds * 1000;
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 500));
    const current = await refreshStatus();
    if (current?.museConnected) return current;
  }
  return refreshStatus();
}

async function saveAndConnect() {
  const port = parsePort(portInput.value);
  if (!port) {
    setStatus("error", `端口必须在 1-65535 之间（当前填写的是「${portInput.value}」）。`);
    return;
  }
  const saved = await saveMuseAddress(hostInput.value, port);
  await savePairingToken(tokenInput.value);
  const parts = parseBaseURL(saved);
  hostInput.value = parts.host;
  portInput.value = String(parts.port);
  renderPreview();
  let granted = await refreshAccess();
  if (!granted) {
    // Saving is a user gesture, so the permission prompt is allowed here.
    granted = await requestOriginPermission(saved);
    granted = granted || (await refreshAccess());
  }
  if (!granted) {
    setStatus("warn", `已保存 ${saved}，但浏览器尚未允许访问该地址。`);
    return;
  }
  setStatus("pending", "正在连接 Muse…");
  try {
    await chrome.runtime.sendMessage({ type: "settingsChanged" });
    const current = await waitForBackground();
    if (current?.museConnected) {
      setStatus("ok", `已连接 ${saved}`);
    } else {
      setStatus("error", current?.lastError || "无法连接 Muse：请确认 Muse 正在运行且配对令牌正确。");
    }
  } catch (error) {
    setStatus("error", `连接失败：${String(error)}`);
  }
}

async function init() {
  const { host, port } = parseBaseURL(await loadMuseBaseURL());
  hostInput.value = host;
  portInput.value = String(port);
  tokenInput.value = await loadPairingToken();
  const polling = await loadPollingSettings();
  intervalSelect.value = String(polling.interval);
  openOnJavdbSelect.value = polling.openOnJavDB ? "true" : "false";
  renderPreview();
  await refreshAccess();
  await refreshStatus();
  if (tokenInput.value) {
    try {
      await chrome.runtime.sendMessage({ type: "checkJavdbLogin" });
    } catch {
      // The status refresh below already reports a missing connection.
    }
    await refreshStatus();
  }
}

saveButton.addEventListener("click", () => void saveAndConnect());

grantButton.addEventListener("click", async () => {
  const base = currentBase();
  grantButton.disabled = true;
  try {
    const granted = await requestOriginPermission(base);
    if (!granted) {
      setStatus("error", "授权被取消，扩展仍无法访问该地址。");
      return;
    }
    setStatus("ok", `已获准访问 ${base}`);
    await saveAndConnect();
  } finally {
    grantButton.disabled = false;
    await refreshAccess();
  }
});

resetButton.addEventListener("click", async () => {
  hostInput.value = DEFAULT_HOST;
  portInput.value = String(DEFAULT_PORT);
  renderPreview();
  await saveMuseAddress(DEFAULT_HOST, DEFAULT_PORT);
  setStatus("ok", `已恢复默认 ${buildBaseURL(DEFAULT_HOST, DEFAULT_PORT)}`);
  await refreshAccess();
  await chrome.runtime.sendMessage({ type: "settingsChanged" });
  await waitForBackground();
});

openLoginButton.addEventListener("click", () => {
  void chrome.tabs.create({ url: "https://javdb.com/" });
});

syncButton.addEventListener("click", async () => {
  syncButton.disabled = true;
  setStatus("pending", "正在读取已打开的 JavDB 详情页…");
  try {
    const result = await chrome.runtime.sendMessage({ type: "collectOpenTabs" });
    if (result?.ok && result.submitted > 0) {
      setStatus("ok", `已采集 ${result.submitted} 个 JavDB 详情页`);
    } else if (result?.ok) {
      setStatus("warn", "没有找到已打开的 JavDB 详情页，请先在浏览器中打开要采集的作品页。");
    } else {
      setStatus("error", result?.message || "采集失败，请确认 Muse 正在运行。");
    }
  } catch (error) {
    setStatus("error", `采集失败：${String(error)}`);
  } finally {
    syncButton.disabled = false;
    await refreshStatus();
  }
});

for (const input of [hostInput, portInput]) {
  input.addEventListener("input", renderPreview);
  input.addEventListener("change", () => void refreshAccess());
}

async function savePolling() {
  await savePollingSettings({
    interval: Number(intervalSelect.value),
    openOnJavDB: openOnJavdbSelect.value === "true",
  });
  setStatus("ok", "采集设置已保存");
  await chrome.runtime.sendMessage({ type: "settingsChanged" });
}

intervalSelect.addEventListener("change", () => void savePolling());
openOnJavdbSelect.addEventListener("change", () => void savePolling());

setInterval(() => void refreshStatus(), 5000);
void init();
