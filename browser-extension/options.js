// Options page: pairing, live status, polling preferences and the install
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

function secondsUntil(value) {
  const time = Number(value);
  if (!Number.isFinite(time) || time <= Date.now()) return 0;
  return Math.ceil((time - Date.now()) / 1000);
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
  const backoffSeconds = secondsUntil(current?.nextAllowedAt);
  if (current?.currentCode) {
    syncNote.textContent = `正在同步 ${current.currentCode}…`;
  } else if (!connected) {
    syncNote.textContent = "扩展会先等待 Muse 恢复连接，再继续抓取任务。";
  } else if (!loggedIn) {
    syncNote.textContent = "请在浏览器中打开 JavDB 并登录；扩展会定期检查登录态。";
  } else if (backoffSeconds > 0) {
    const reason =
      current?.rateLimitReason === "cooldown"
        ? "JavDB 验证退避中"
        : "全局限流中（每小时最多 200 次 JavDB 请求）";
    syncNote.textContent = `${reason}，约 ${backoffSeconds} 秒后继续。`;
  } else if (lastSync) {
    syncNote.textContent = `上次同步：${lastSync} · 评分与热门评论。`;
  } else {
    syncNote.textContent = "扩展已就绪，会随机间隔检查待办；每次 JavDB 请求随机间隔 10–30 秒。";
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
  setStatus("pending", "正在检查待办并同步…");
  try {
    const result = await chrome.runtime.sendMessage({ type: "pollJavDB" });
    const retrySeconds =
      secondsUntil(result?.retryAt) || Math.ceil((Number(result?.retryInMs) || 0) / 1000);
    if (
      result?.ok &&
      result.skipped &&
      (result.reason === "rate_limit" ||
        result.reason === "cooldown" ||
        result.reason === "local_throttle")
    ) {
      const reason =
        result.reason === "cooldown"
          ? "JavDB 验证退避中"
          : "全局限流中（每小时最多 200 次 JavDB 请求）";
      setStatus("warn", `${reason}，约 ${Math.max(1, retrySeconds)} 秒后可继续抓取。`);
    } else if (result?.ok && result.result === "auth_required") {
      setStatus("warn", "浏览器尚未登录 JavDB，请登录后再试。");
    } else if (result?.ok && (result.result === "blocked" || result.result === "error")) {
      setStatus("error", result.message || "抓取失败，已自动进入退避重试。");
    } else if (result?.ok && result.result === "not_found") {
      setStatus("warn", "已检查，但 JavDB 没有找到该番号。");
    } else if (result?.ok) {
      setStatus("ok", result.processed ? `已同步 ${result.processed} 部影片` : "已检查，当前没有待办");
    } else if (result?.reason === "busy") {
      setStatus("warn", "已有一次同步正在进行，请稍候。");
    } else if (result?.reason === "logged_out") {
      setStatus("warn", "浏览器尚未登录 JavDB，请登录后再试。");
    } else if (result?.reason === "unpaired") {
      setStatus("warn", "请先填写 Muse 设置页中的配对令牌。");
    } else {
      setStatus("error", result?.message || "同步失败，请确认 Muse 正在运行。");
    }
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
  setStatus("ok", "抓取设置已保存");
  await chrome.runtime.sendMessage({ type: "settingsChanged" });
}

intervalSelect.addEventListener("change", () => void savePolling());
openOnJavdbSelect.addEventListener("change", () => void savePolling());

setInterval(() => void refreshStatus(), 5000);
void init();
