// Service worker: the only place that talks to Muse over the network.
//
// JavDB is never fetched in the background. The content script runs inside the
// JavDB detail page the user is actually viewing and parses what that page has
// already rendered; the worker only relays that payload to the paired loopback
// endpoint. Keeping the worker off JavDB means every JavDB request comes from a
// real page navigation the user made themselves.
import {
  CHECK_ATTEMPTS,
  CHECK_RETRY_DELAY_MS,
  CHECK_TIMEOUT_MS,
  hasOriginPermission,
  loadMuseBaseURL,
  loadPairingToken,
  loadPollingSettings,
} from "./config.js";

const JAVDB_ORIGINS = [
  "https://javdb.com",
  "https://www.javdb.com",
  "https://jav.app",
  "https://www.jav.app",
];
const JAVDB_TAB_PATTERNS = [
  "*://javdb.com/v/*",
  "*://www.javdb.com/v/*",
  "*://jav.app/v/*",
  "*://*.jav.app/v/*",
];
const HEARTBEAT_ALARM = "javdb-heartbeat";
const MUSE_TIMEOUT_MS = 8000;

async function setStatus(update) {
  try {
    const stored = await chrome.storage.local.get("extensionStatus");
    const current = stored?.extensionStatus && typeof stored.extensionStatus === "object"
      ? stored.extensionStatus
      : {};
    await chrome.storage.local.set({ extensionStatus: { ...current, ...update } });
  } catch {
    // Status is best-effort; failure to render it must not stop collection.
  }
}

async function readStatus() {
  const stored = await chrome.storage.local.get("extensionStatus");
  return stored?.extensionStatus && typeof stored.extensionStatus === "object"
    ? stored.extensionStatus
    : { museConnected: false, loggedIn: false };
}

/**
 * Asks Muse whether the given 番号 (exactly as rendered on the page) are
 * collected. The read-only card badge uses this path.
 */
async function checkOnce(base, wanted) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), CHECK_TIMEOUT_MS);
  try {
    const res = await fetch(`${base}/api/extension/check`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ codes: wanted }),
      signal: controller.signal,
      cache: "no-store",
    });
    if (!res.ok) {
      let message = `HTTP ${res.status}`;
      try {
        const body = await res.json();
        if (body && typeof body.error === "string") message = body.error;
      } catch {
        // A non-JSON error body keeps the status-based message.
      }
      return { ok: false, reason: "http", status: res.status, message, base };
    }
    const body = await res.json();
    return { ok: true, codes: Array.isArray(body?.codes) ? body.codes : [] };
  } catch (error) {
    if (error && error.name === "AbortError") {
      return { ok: false, reason: "timeout", message: "Muse 查询超时", base };
    }
    return { ok: false, reason: "offline", message: "无法连接 Muse", base };
  } finally {
    clearTimeout(timer);
  }
}

/**
 * Asks Muse whether the given 番号 (exactly as rendered on the page) are
 * collected. A timeout or network error is retried once before the whole page
 * is painted as "未连接": a busy Muse or a freshly woken service worker usually
 * answers the retry, while a closed port still fails fast on both attempts.
 */
async function checkCodes(codes) {
  const wanted = Array.isArray(codes) ? codes.filter((c) => typeof c === "string" && c) : [];
  if (wanted.length === 0) return { ok: true, codes: [] };

  const base = await loadMuseBaseURL();
  if (!(await hasOriginPermission(base))) {
    return { ok: false, reason: "noPermission", base, message: "扩展没有访问该地址的权限" };
  }
  let result;
  for (let attempt = 1; attempt <= CHECK_ATTEMPTS; attempt++) {
    result = await checkOnce(base, wanted);
    if (result.ok !== false || result.reason === "http") break;
    if (attempt < CHECK_ATTEMPTS) {
      await new Promise((resolve) => setTimeout(resolve, CHECK_RETRY_DELAY_MS));
    }
  }
  return result;
}

async function openVideo(videoId) {
  const id = Number(videoId);
  if (!Number.isInteger(id) || id <= 0) return { ok: false };
  const base = await loadMuseBaseURL();
  const target = `${base}/videos/${id}`;
  await chrome.tabs.create({ url: chrome.runtime.getURL(`open.html#${encodeURIComponent(target)}`) });
  return { ok: true };
}

// ---------- Muse pairing API ----------

async function museRequest(path, options = {}) {
  const base = await loadMuseBaseURL();
  if (!(await hasOriginPermission(base))) {
    return { ok: false, reason: "noPermission", message: "扩展没有访问该地址的权限", base };
  }
  const token = await loadPairingToken();
  if (!token) {
    return { ok: false, reason: "unpaired", message: "请先在扩展选项中填写配对令牌", base };
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), MUSE_TIMEOUT_MS);
  try {
    const res = await fetch(`${base}${path}`, {
      method: options.method ?? "GET",
      headers: {
        Authorization: `Bearer ${token}`,
        ...(options.body ? { "Content-Type": "application/json" } : {}),
      },
      body: options.body ? JSON.stringify(options.body) : undefined,
      signal: controller.signal,
      cache: "no-store",
    });
    let body = null;
    try {
      body = await res.json();
    } catch {
      // Error responses may be empty; callers retain the HTTP status.
    }
    if (!res.ok) {
      return {
        ok: false,
        reason: res.status === 401 || res.status === 403 ? "unauthorized" : "http",
        status: res.status,
        message: body?.error ?? `HTTP ${res.status}`,
        base,
      };
    }
    return { ok: true, body, base };
  } catch (error) {
    if (error && error.name === "AbortError") {
      return { ok: false, reason: "timeout", message: "Muse 请求超时", base };
    }
    return { ok: false, reason: "offline", message: "无法连接 Muse", base };
  } finally {
    clearTimeout(timer);
  }
}

async function sendHeartbeat(loggedIn) {
  const result = await museRequest("/api/extension/javdb/heartbeat", {
    method: "POST",
    body: {
      loggedIn: Boolean(loggedIn),
      version: chrome.runtime.getManifest().version,
    },
  });
  if (result.ok) {
    await setStatus({
      museConnected: true,
      loggedIn: Boolean(result.body?.loggedIn),
      lastSeenAt: result.body?.lastSeenAt ?? Date.now(),
      museBase: result.base,
      lastCheckAt: Date.now(),
    });
  } else {
    await setStatus({
      museConnected: false,
      lastCheckAt: Date.now(),
      lastError: result.message,
      museBase: result.base,
    });
  }
  return result;
}

// ---------- JavDB login detection and page submissions ----------

async function hasJavDBSession() {
  for (const origin of JAVDB_ORIGINS) {
    try {
      const cookies = await chrome.cookies.getAll({ url: `${origin}/` });
      if (cookies.some((cookie) => cookie.name === "_jdb_session" && cookie.value)) {
        return true;
      }
    } catch {
      // Try the next JavDB host; a missing permission behaves like no cookie.
    }
  }
  return false;
}

async function submitVisit(payload) {
  if (!payload || typeof payload !== "object" || typeof payload.code !== "string" || !payload.code.trim()) {
    return { ok: false, reason: "invalid", message: "采集结果缺少番号" };
  }
  const code = payload.code;
  await setStatus({ currentCode: code });
  const result = await museRequest("/api/extension/javdb/visit", { method: "POST", body: payload });
  if (result.ok) {
    await setStatus({
      currentCode: "",
      museConnected: true,
      lastSyncAt: Date.now(),
      lastVisitCode: code,
      lastError: payload.result === "auth_required" ? "尚未登录 JavDB" : "",
    });
    return { ok: true, updated: Number(result.body?.updated) || 0, body: result.body };
  }
  await setStatus({ currentCode: "", lastError: result.message });
  return result;
}

async function collectOpenTabs() {
  let tabs = [];
  try {
    tabs = await chrome.tabs.query({ url: JAVDB_TAB_PATTERNS });
  } catch {
    tabs = [];
  }
  let submitted = 0;
  for (const tab of tabs) {
    if (tab.id == null) continue;
    try {
      const response = await chrome.tabs.sendMessage(tab.id, {
        type: "collectCurrentPage",
        force: true,
      });
      if (response?.submitted) submitted++;
    } catch {
      // The tab closed or its content script is not ready; nothing to collect.
    }
  }
  return { ok: true, submitted, tabs: tabs.length };
}

// ---------- heartbeats ----------

async function heartbeat() {
  const token = await loadPairingToken();
  if (!token) {
    await setStatus({ museConnected: false, paired: false, lastError: "尚未填写配对令牌" });
    return { ok: false, reason: "unpaired" };
  }
  await setStatus({ paired: true });
  const loggedIn = await hasJavDBSession();
  const result = await sendHeartbeat(loggedIn);
  if (result.ok && !loggedIn) {
    await setStatus({ lastError: "尚未登录 JavDB" });
  }
  return result;
}

async function scheduleHeartbeatAlarm() {
  const { interval } = await loadPollingSettings();
  // A jittered one-shot alarm avoids a fixed cadence. It only checks local
  // browser cookies and tells Muse the extension is alive; it never touches
  // JavDB.
  const baseMs = Math.max(30, interval) * 1000;
  const delayMs = Math.round(baseMs * (0.8 + Math.random() * 0.55));
  try {
    await chrome.alarms.clear(HEARTBEAT_ALARM);
    chrome.alarms.create(HEARTBEAT_ALARM, {
      delayInMinutes: Math.max(0.5, delayMs / 60000),
    });
  } catch {
    // alarm installation failure still leaves page-triggered submissions working.
  }
}

async function initialize() {
  await scheduleHeartbeatAlarm();
  await heartbeat();
}

chrome.runtime.onInstalled.addListener(() => {
  void initialize();
});

chrome.runtime.onStartup.addListener(() => {
  void initialize();
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name !== HEARTBEAT_ALARM) return;
  void heartbeat().finally(() => void scheduleHeartbeatAlarm());
});

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (!message || typeof message.type !== "string") return false;
  if (message.type === "check") {
    checkCodes(message.codes).then(sendResponse);
    return true;
  }
  if (message.type === "openVideo") {
    openVideo(message.videoId).then(sendResponse);
    return true;
  }
  if (message.type === "testConnection") {
    checkCodes(["ABP-576"]).then(sendResponse);
    return true;
  }
  if (message.type === "permission") {
    (async () => {
      const base = await loadMuseBaseURL();
      sendResponse({ base, granted: await hasOriginPermission(base) });
    })();
    return true;
  }
  if (message.type === "javdbVisit") {
    submitVisit(message.payload).then(sendResponse);
    return true;
  }
  if (message.type === "collectOpenTabs") {
    collectOpenTabs().then(sendResponse);
    return true;
  }
  if (message.type === "checkJavdbLogin") {
    hasJavDBSession()
      .then(async (loggedIn) => {
        await sendHeartbeat(loggedIn);
        sendResponse({ ok: true, loggedIn });
      })
      .catch(() => sendResponse({ ok: false, loggedIn: false }));
    return true;
  }
  if (message.type === "extensionStatus") {
    readStatus().then(sendResponse);
    return true;
  }
  if (message.type === "settingsChanged") {
    scheduleHeartbeatAlarm()
      .then(() => heartbeat())
      .then(sendResponse)
      .catch(() => sendResponse({ ok: false }));
    return true;
  }
  return false;
});

chrome.action.onClicked.addListener(() => {
  chrome.runtime.openOptionsPage();
});

void initialize().catch(() => undefined);
