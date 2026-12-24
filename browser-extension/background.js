// Service worker: the only place that talks to Muse over the network.
//
// The content script runs inside javdb.com, so a fetch() from there would be a
// cross-origin request subject to the page's CSP. The worker runs in the
// extension's own context and uses host permissions instead. JavDB cookies are
// read only to detect the browser's existing login; they are never sent to
// Muse. Collected HTML is parsed in a hidden offscreen document, so the normal
// path never opens a tab; a background tab is only a fallback after failure.
import {
  CHECK_TIMEOUT_MS,
  hasOriginPermission,
  loadMuseBaseURL,
  loadPairingToken,
  loadPollingSettings,
} from "./config.js";
import {
  applyBackoff,
  BLOCKED_STREAK_LIMIT,
  jitterDelay,
  noteJavDBSuccess,
  parseRetryAfterMs,
  reserveJavDBRequest,
  reserveMovieSlot,
} from "./rate-limit.js";

const JAVDB_ORIGINS = [
  "https://javdb.com",
  "https://www.javdb.com",
  "https://jav.app",
  "https://www.jav.app",
];
const POLL_ALARM = "javdb-poll";
// One movie per poll keeps the collector smooth. The real ceiling is the
// persisted 2-movies-per-60s window in rate-limit.js; alarms only decide how
// quickly queued work can consume that budget.
const MAX_JOBS_PER_POLL = 1;
const MAX_REVIEW_CANDIDATES = 30;
const RATE_STATE_KEY = "javdbRateLimit";
const TAB_TIMEOUT_MS = 20000;
const MUSE_TIMEOUT_MS = 8000;

let polling = false;
let workerTabId = null;
let visitorTab = null;
let offscreenPromise = null;
let lastBlockedRetryAfterMs = 0;

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// ---------- global rate limit and backoff ----------

async function loadRateState() {
  try {
    const stored = await chrome.storage.local.get(RATE_STATE_KEY);
    const value = stored?.[RATE_STATE_KEY];
    return {
      starts: Array.isArray(value?.starts) ? value.starts : [],
      requestStarts: Array.isArray(value?.requestStarts) ? value.requestStarts : [],
      lastRequestAt: Number(value?.lastRequestAt) || 0,
      cooldownUntil: Number(value?.cooldownUntil) || 0,
      backoffLevel: Number.isInteger(value?.backoffLevel) ? value.backoffLevel : 0,
      blockedStreak: Number.isInteger(value?.blockedStreak) ? value.blockedStreak : 0,
      lastBlockAt: Number(value?.lastBlockAt) || 0,
    };
  } catch {
    return {
      starts: [],
      requestStarts: [],
      lastRequestAt: 0,
      cooldownUntil: 0,
      backoffLevel: 0,
      blockedStreak: 0,
      lastBlockAt: 0,
    };
  }
}

async function saveRateState(state) {
  try {
    await chrome.storage.local.set({ [RATE_STATE_KEY]: state });
  } catch {
    // Persisting the limiter is best-effort; the in-memory poll state still
    // prevents bursts during this worker lifetime.
  }
}

async function awaitJavDBRequestSlot() {
  let state = await loadRateState();
  let reserved = reserveJavDBRequest(state, Date.now());
  while (!reserved.allowed && reserved.reason === "spacing") {
    await sleep(reserved.waitMs);
    state = await loadRateState();
    reserved = reserveJavDBRequest(state, Date.now());
  }
  await saveRateState(reserved.state);
  return reserved;
}

async function tryReserveMovieSlot() {
  const now = Date.now();
  const state = await loadRateState();
  const reserved = reserveMovieSlot(state, now);
  if (reserved.allowed) {
    await saveRateState({ ...state, starts: reserved.starts });
    await setStatus({ nextAllowedAt: 0, rateLimitReason: "" });
  } else {
    await setStatus({
      nextAllowedAt: reserved.retryAt,
      rateLimitReason: reserved.reason,
      currentCode: "",
      lastError: reserved.reason === "cooldown" ? "JavDB 验证退避中" : "",
    });
  }
  return reserved;
}

async function recordJavDBBackoff(message) {
  const now = Date.now();
  const state = await loadRateState();
  const retryAfterMs = lastBlockedRetryAfterMs;
  lastBlockedRetryAfterMs = 0;
  const next = applyBackoff(state, now, Math.random, retryAfterMs);
  await saveRateState({ ...next, lastBlockMessage: message || "" });
  await setStatus({
    nextAllowedAt: next.cooldownUntil,
    rateLimitReason: "cooldown",
    lastError:
      next.blockedStreak >= BLOCKED_STREAK_LIMIT
        ? "连续被 JavDB 拦截，已暂停抓取 30 分钟"
        : message || "JavDB 限流退避中",
  });
  return next.cooldownUntil;
}

async function markJavDBSuccess() {
  const state = await loadRateState();
  await saveRateState(noteJavDBSuccess(state, Date.now()));
  await setStatus({ nextAllowedAt: 0, rateLimitReason: "" });
}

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
 * collected. The existing read-only card badge continues to use this path.
 */
async function checkCodes(codes) {
  const wanted = Array.isArray(codes) ? codes.filter((c) => typeof c === "string" && c) : [];
  if (wanted.length === 0) return { ok: true, codes: [] };

  const base = await loadMuseBaseURL();
  if (!(await hasOriginPermission(base))) {
    return { ok: false, reason: "noPermission", base, message: "扩展没有访问该地址的权限" };
  }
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

async function fetchJobs(limit) {
  return museRequest(`/api/extension/javdb/jobs?limit=${limit}`);
}

async function submitResult(submission) {
  return museRequest("/api/extension/javdb/result", { method: "POST", body: submission });
}

// ---------- JavDB login and page collection ----------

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

function decodeEntities(value) {
  return String(value ?? "")
    .replace(/&amp;/g, "&")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;|&#x27;/g, "'")
    .replace(/&nbsp;/g, " ");
}

function stripTags(value) {
  return decodeEntities(String(value ?? "").replace(/<[^>]*>/g, " "));
}

function normalizeCode(value) {
  return stripTags(value)
    .replace(/[\u200b\ufeff]/g, "")
    .replace(/[\s\u00a0\u3000]+/g, " ")
    .trim()
    .toUpperCase()
    .replace(/^FC2-PPV-/, "FC2-");
}

function looksBlocked(html) {
  const text = String(html ?? "");
  return /Just a moment|cf-chl|cf-browser-verification|verify you are human|人机验证|人機驗證|安全验证|安全驗證|Too Many Requests|請求過於頻繁|请求过于频繁/i.test(text) ||
    /<title>[^<]*(?:Attention Required|Cloudflare)/i.test(text);
}

function findMovieHref(html, code) {
  const wanted = normalizeCode(code);
  const anchor = /<a\b[^>]*href=["']([^"']*\/v\/[^"']+)["'][^>]*>([\s\S]*?)<\/a>/gi;
  let match;
  while ((match = anchor.exec(html)) !== null) {
    const strong = /<strong\b[^>]*>([\s\S]*?)<\/strong>/gi;
    let codeMatch;
    while ((codeMatch = strong.exec(match[2])) !== null) {
      if (normalizeCode(stripTags(codeMatch[1])) === wanted) {
        return match[1];
      }
    }
  }
  return "";
}

function looksLikeLoginDocument(html) {
  const text = String(html ?? "");
  if (/^\s*window\.(?:openAuthModal|location\.href)\b/i.test(text)) return true;
  if (/<title>\s*(?:登入|登录|Sign in|Log in)\s*\|/i.test(text)) return true;
  if (/<form[^>]+action=["']\/login["']/i.test(text)) {
    // A full movie page can embed a login form in its header/modal; only treat
    // the form as a login wall when the document has no detail-page markers.
    return !/class=["'][^"']*(?:video-title|movie-panel-info|review-tab)/i.test(text);
  }
  return false;
}

function hasCommentLoginWall(html) {
  return /短評請[\s\S]{0,24}登入後查看|短评请[\s\S]{0,24}登录后查看/i.test(String(html ?? ""));
}

async function fetchJavDBHTML(url, headers = {}) {
  const slot = await awaitJavDBRequestSlot();
  if (!slot.allowed) {
    return {
      kind: "throttled",
      status: 0,
      url,
      html: "",
      retryAt: slot.retryAt,
      message: slot.reason === "cooldown" ? "JavDB 退避保护中" : "本地限流保护中",
    };
  }
  let res;
  try {
    res = await fetch(url, {
      credentials: "include",
      headers: { Accept: "text/html", ...headers },
      cache: "no-store",
    });
  } catch (error) {
    return { kind: "error", status: 0, url, html: "", message: String(error?.message ?? error) };
  }
  let html = "";
  try {
    html = await res.text();
  } catch (error) {
    return { kind: "error", status: res.status, url: res.url || url, html: "", message: String(error?.message ?? error) };
  }
  const finalURL = res.url || url;
  let pathname = "";
  try {
    pathname = new URL(finalURL).pathname;
  } catch {
    pathname = "";
  }
  if (/^\/login(?:\/|\?|$)/i.test(pathname) || looksLikeLoginDocument(html)) {
    return { kind: "auth_required", status: res.status, url: finalURL, html };
  }
  if (res.status === 403 || res.status === 429 || looksBlocked(html)) {
    lastBlockedRetryAfterMs = parseRetryAfterMs(res.headers?.get?.("Retry-After"));
    return { kind: "blocked", status: res.status, url: finalURL, html };
  }
  if (res.status === 404) {
    return { kind: "not_found", status: res.status, url: finalURL, html };
  }
  if (!res.ok) {
    return { kind: "error", status: res.status, url: finalURL, html, message: `HTTP ${res.status}` };
  }
  return { kind: "ok", status: res.status, url: finalURL, html };
}

async function ensureOffscreenDocument() {
  if (!chrome.offscreen?.createDocument) {
    throw new Error("offscreen API unavailable");
  }
  let hasDocumentApi = false;
  try {
    if (chrome.offscreen.hasDocument) {
      hasDocumentApi = true;
      if (await chrome.offscreen.hasDocument()) return;
    }
  } catch {
    // Older Chromium lacks hasDocument; createDocument below still deduplicates.
  }
  // hasDocument returning false means an earlier offscreen document is gone;
  // clear the cached promise so the next createDocument attempts a rebuild.
  if (hasDocumentApi) offscreenPromise = null;
  if (!offscreenPromise) {
    offscreenPromise = chrome.offscreen
      .createDocument({
        url: "offscreen.html",
        reasons: ["DOM_PARSER"],
        justification: "Parse fetched JavDB HTML in the background without opening a tab",
      })
      .catch((error) => {
        const message = String(error?.message ?? error);
        if (!/single offscreen|already exists|Only a single/i.test(message)) {
          offscreenPromise = null;
          throw error;
        }
        // Another createDocument call won the race; the existing document is usable.
      });
  }
  await offscreenPromise;
}

async function parseWithOffscreen(type, payload) {
  await ensureOffscreenDocument();
  let lastError;
  // createDocument can resolve just before the offscreen module registers its
  // message listener, especially on the first job after a browser restart.
  for (let attempt = 0; attempt < 8; attempt++) {
    try {
      const response = await chrome.runtime.sendMessage({ type, ...payload });
      if (!response?.ok) throw new Error(response?.error ?? "JavDB HTML 解析失败");
      return response.data;
    } catch (error) {
      lastError = error;
      const message = String(error?.message ?? error);
      if (!/Receiving end does not exist|Could not establish connection/i.test(message)) throw error;
      await sleep(100);
    }
  }
  throw lastError ?? new Error("JavDB HTML 解析失败");
}

function baseSubmission(job, extra = {}) {
  return {
    videoId: job.videoId,
    code: job.code,
    result: "ok",
    errorCode: "",
    message: "",
    rating: 0,
    ratingCount: 0,
    candidates: [],
    candidateCount: 0,
    ...extra,
  };
}

function authSubmission(job, rating = 0, ratingCount = 0, message = "请在浏览器中登录 JavDB") {
  return baseSubmission(job, {
    result: "auth_required",
    errorCode: "login_required",
    message,
    rating,
    ratingCount,
  });
}

function blockedSubmission(job, message, rating = 0, ratingCount = 0) {
  return baseSubmission(job, {
    result: "blocked",
    errorCode: "blocked",
    message,
    rating,
    ratingCount,
  });
}

function throttledSubmission(job, retryAt = 0) {
  const retrySeconds = Math.max(1, Math.ceil(Math.max(0, retryAt - Date.now()) / 1000));
  return baseSubmission(job, {
    result: "blocked",
    errorCode: "local_throttled",
    message: `本地限流保护中，约 ${retrySeconds} 秒后自动继续`,
    retryAt,
  });
}

function notFoundSubmission(job) {
  return baseSubmission(job, {
    result: "not_found",
    errorCode: "not_found",
    message: "JavDB 没有找到这个番号",
  });
}

function finalizeCandidates(candidates) {
  const unique = [];
  const seen = new Set();
  for (const candidate of candidates) {
    const key = String(candidate?.content ?? "").toLowerCase().replace(/\s+/g, " ").trim();
    if (!key || seen.has(key)) continue;
    seen.add(key);
    unique.push({
      author: String(candidate.author ?? "").trim(),
      content: String(candidate.content ?? "").trim(),
      usefulCount: Math.max(0, Number.parseInt(candidate.usefulCount, 10) || 0),
      postedAt: String(candidate.postedAt ?? "").trim(),
    });
  }
  const indexed = unique.map((candidate, index) => ({ candidate, index }));
  if (indexed.some((entry) => entry.candidate.usefulCount > 0)) {
    indexed.sort((left, right) => {
      const delta = right.candidate.usefulCount - left.candidate.usefulCount;
      return delta || left.index - right.index;
    });
  }
  return {
    candidates: indexed.slice(0, MAX_REVIEW_CANDIDATES).map((entry) => entry.candidate),
    candidateCount: indexed.length,
  };
}

async function findMovieURL(code) {
  let sawSearchPage = false;
  let lastError = "";
  for (const origin of JAVDB_ORIGINS) {
    const url = `${origin}/search?q=${encodeURIComponent(code)}&f=all`;
    const page = await fetchJavDBHTML(url);
    if (page.kind === "throttled") return { throttled: true, retryAt: page.retryAt };
    // A challenge is global: probing every mirror would only multiply requests.
    if (page.kind === "blocked") return { blocked: true };
    if (page.kind === "auth_required") return { authRequired: true };
    if (page.kind === "not_found") {
      lastError = "JavDB 搜索页不存在";
      continue;
    }
    if (page.kind !== "ok") {
      lastError = page.message || "JavDB 搜索请求失败";
      continue;
    }
    sawSearchPage = true;
    const href = findMovieHref(page.html, code);
    if (href) return { url: new URL(href, page.url || origin).href };
  }
  if (!sawSearchPage && lastError) return { error: true, message: lastError };
  return { notFound: true };
}

async function collectViaFetch(job, commentsEnabled, detailURL) {
  const detailPage = await fetchJavDBHTML(detailURL);
  if (detailPage.kind === "throttled") {
    return { throttled: true, retryAt: detailPage.retryAt };
  }
  if (detailPage.kind === "auth_required") {
    return { submission: authSubmission(job) };
  }
  if (detailPage.kind === "not_found") {
    return { submission: notFoundSubmission(job) };
  }
  if (detailPage.kind !== "ok") {
    return { fallback: true, reason: detailPage.kind, message: detailPage.message || "JavDB 页面抓取失败" };
  }

  let detail;
  try {
    detail = await parseWithOffscreen("parseJavDBDetail", { html: detailPage.html, url: detailPage.url });
  } catch {
    return { fallback: true, reason: "parse" };
  }
  if (!detail.code) return { fallback: true, reason: "parse" };
  if (normalizeCode(detail.code) !== normalizeCode(job.code)) {
    return {
      submission: baseSubmission(job, {
        result: "error",
        errorCode: "parse",
        message: `页面番号 ${detail.code} 与任务不一致`,
      }),
    };
  }

  const rating = Number.isFinite(detail.rating) ? detail.rating : 0;
  const ratingCount = Number.isFinite(detail.ratingCount) ? detail.ratingCount : 0;
  if (!commentsEnabled) {
    return { submission: baseSubmission(job, { result: "ok", rating, ratingCount }) };
  }

  const fetchedCandidates = [];
  let authRequired = false;
  let loginWall = Boolean(detail.loginWall);
  let detailOrigin = "";
  try {
    detailOrigin = new URL(detailPage.url).origin;
  } catch {
    return { fallback: true, reason: "parse" };
  }
  const movieId = detail.movieId || "";
  const skipReviewFetch = Boolean(detail.hasReviewTab) && detail.declaredReviewCount === 0;
  const reviewEndpoint = detail.reviewTabUrl || (movieId ? `/v/${movieId}/reviews/lastest` : "");
  let nextURL = "";
  if (!skipReviewFetch && reviewEndpoint) {
    try {
      const resolved = new URL(reviewEndpoint, detailPage.url);
      if (resolved.origin === detailOrigin && /^https?:$/.test(resolved.protocol)) nextURL = resolved.href;
    } catch {
      nextURL = "";
    }
  }

  const visited = new Set();
  for (
    let pageIndex = 0;
    pageIndex < 2 &&
    nextURL &&
    fetchedCandidates.length + detail.candidates.length < MAX_REVIEW_CANDIDATES;
    pageIndex++
  ) {
    if (visited.has(nextURL)) break;
    const currentURL = nextURL;
    visited.add(nextURL);
    const headers = { "X-Requested-With": "XMLHttpRequest" };
    if (detail.csrf) headers["X-CSRF-Token"] = detail.csrf;
    const page = await fetchJavDBHTML(currentURL, headers);
    if (page.kind === "throttled") {
      return { throttled: true, retryAt: page.retryAt };
    }
    if (page.kind === "auth_required") {
      authRequired = true;
      break;
    }
    if (page.kind === "not_found") break;
    if (page.kind !== "ok") return { fallback: true, reason: page.kind };
    let html = page.html;
    if (html.trim().startsWith("{")) {
      try {
        const parsedJSON = JSON.parse(html);
        html = String(parsedJSON.html ?? parsedJSON.content ?? parsedJSON.reviews ?? "");
      } catch {
        html = "";
      }
    }
    if (!html) break;
    let parsed;
    try {
      parsed = await parseWithOffscreen("parseJavDBReviews", { html, url: page.url || currentURL });
    } catch {
      return { fallback: true, reason: "parse" };
    }
    if (parsed.loginWall) loginWall = true;
    if (parsed.candidates.length === 0) {
      if (parsed.loginWall) authRequired = true;
      break;
    }
    fetchedCandidates.push(...parsed.candidates);
    if (fetchedCandidates.length >= MAX_REVIEW_CANDIDATES) break;
    nextURL = "";
    if (parsed.nextUrl) {
      try {
        const resolved = new URL(parsed.nextUrl, page.url || currentURL);
        if (resolved.origin === detailOrigin && /^https?:$/.test(resolved.protocol)) nextURL = resolved.href;
      } catch {
        nextURL = "";
      }
    }
  }

  if (loginWall && fetchedCandidates.length === 0 && hasCommentLoginWall(detailPage.html)) {
    authRequired = true;
  }
  const finalized = finalizeCandidates([...fetchedCandidates, ...detail.candidates]);
  if (finalized.candidates.length === 0 && !authRequired && detail.declaredReviewCount > 0) {
    // The list claims reviews but neither the page HTML nor the AJAX response
    // yielded any: let the real tab render the JS-only view.
    return { fallback: true, reason: "parse" };
  }
  if (finalized.candidates.length === 0 && authRequired) {
    return { submission: authSubmission(job, rating, ratingCount) };
  }
  return {
    submission: baseSubmission(job, {
      result: "ok",
      rating,
      ratingCount,
      candidates: finalized.candidates,
      candidateCount: finalized.candidateCount,
    }),
  };
}

async function waitForTabMessage(tabId, message, timeoutMs = TAB_TIMEOUT_MS) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const response = await chrome.tabs.sendMessage(tabId, message);
      if (response) return response;
    } catch {
      // The content script is not injected yet; retry until document_idle.
    }
    await sleep(500);
  }
  return null;
}

async function waitForTabReady(tabId, expectedPath, timeoutMs = TAB_TIMEOUT_MS) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const tab = await chrome.tabs.get(tabId);
      let urlMatches = !tab.url || !expectedPath || tab.url.includes(expectedPath);
      if (!urlMatches) {
        try {
          urlMatches = /^\/login(?:\/|$)/i.test(new URL(tab.url).pathname);
        } catch {
          urlMatches = false;
        }
      }
      if (tab.status === "complete" && urlMatches) return true;
    } catch {
      return false;
    }
    await sleep(250);
  }
  return false;
}

async function closeWorkerTab() {
  if (workerTabId == null) return;
  const id = workerTabId;
  workerTabId = null;
  try {
    await chrome.tabs.remove(id);
  } catch {
    // The user may already have closed the background tab.
  }
}

async function collectInTab(tabId, job, commentsEnabled) {
  const response = await waitForTabMessage(tabId, {
    type: "collectJavDB",
    job,
    commentsEnabled,
  });
  if (response) return response;
  return {
    videoId: job.videoId,
    code: job.code,
    result: "error",
    errorCode: "network",
    message: "JavDB 页面加载超时",
    rating: 0,
    ratingCount: 0,
    candidates: [],
    candidateCount: 0,
  };
}

function matchingVisitorTab(job) {
  if (
    visitorTab &&
    visitorTab.tabId != null &&
    normalizeCode(visitorTab.code) === normalizeCode(job.code) &&
    Date.now() - visitorTab.at < 60000
  ) {
    return visitorTab;
  }
  return null;
}

async function collectInWorkerTab(url, job, commentsEnabled) {
  const slot = await awaitJavDBRequestSlot();
  if (!slot.allowed) {
    return throttledSubmission(job, slot.retryAt);
  }
  try {
    if (workerTabId == null) {
      const tab = await chrome.tabs.create({ url, active: false });
      workerTabId = tab.id ?? null;
    } else {
      await chrome.tabs.update(workerTabId, { url, active: false });
    }
    if (workerTabId == null) throw new Error("cannot create tab");
    const moviePath = new URL(url).pathname;
    if (!(await waitForTabReady(workerTabId, moviePath))) throw new Error("tab timeout");
    return collectInTab(workerTabId, job, commentsEnabled);
  } catch {
    return {
      videoId: job.videoId,
      code: job.code,
      result: "error",
      errorCode: "network",
      message: "无法打开 JavDB 页面",
      rating: 0,
      ratingCount: 0,
      candidates: [],
      candidateCount: 0,
    };
  }
}

async function collectWithVisitorTab(visitor, job, commentsEnabled) {
  const tabId = visitor.tabId;
  if (visitorTab === visitor) visitorTab = null;
  try {
    const tab = await chrome.tabs.get(tabId);
    if (!tab?.url || !new URL(tab.url).pathname.startsWith("/v/")) return null;
    const prepared = await chrome.tabs.sendMessage(tabId, { type: "prepareJavDBCollection" });
    if (prepared?.ok === false) return null;
    return collectInTab(tabId, job, commentsEnabled);
  } catch {
    // The visitor tab closed or is no longer on a detail page; caller falls back.
    return null;
  }
}

async function collectJob(job, commentsEnabled) {
  const visitor = matchingVisitorTab(job);
  const located = await findMovieURL(job.code);
  if (located.throttled) {
    return throttledSubmission(job, located.retryAt);
  }
  if (located.blocked) {
    if (visitor) {
      const viaVisitor = await collectWithVisitorTab(visitor, job, commentsEnabled);
      if (viaVisitor) return viaVisitor;
    }
    return blockedSubmission(job, "JavDB 触发了验证，请在浏览器中完成验证后重试");
  }
  if (located.authRequired) {
    if (visitor) {
      const viaVisitor = await collectWithVisitorTab(visitor, job, commentsEnabled);
      if (viaVisitor) return viaVisitor;
    }
    return authSubmission(job);
  }
  if (located.error) {
    if (visitor) {
      const viaVisitor = await collectWithVisitorTab(visitor, job, commentsEnabled);
      if (viaVisitor) return viaVisitor;
    }
    return baseSubmission(job, {
      result: "error",
      errorCode: "network",
      message: located.message || "无法访问 JavDB",
    });
  }
  if (located.notFound || !located.url) {
    return notFoundSubmission(job);
  }

  let fetched;
  try {
    fetched = await collectViaFetch(job, commentsEnabled, located.url);
  } catch {
    fetched = { fallback: true, reason: "fetch" };
  }
  if (fetched?.submission) {
    if (visitor && visitorTab === visitor) visitorTab = null;
    return fetched.submission;
  }
  if (fetched?.throttled) {
    return throttledSubmission(job, fetched.retryAt);
  }

  // Fetch failed (including a verification challenge): retry once through a
  // real page. Prefer the detail tab the user already has open for this code.
  if (visitor) {
    const viaVisitor = await collectWithVisitorTab(visitor, job, commentsEnabled);
    if (viaVisitor) return viaVisitor;
  }
  return collectInWorkerTab(located.url, job, commentsEnabled);
}

// ---------- active polling ----------

async function pollJavDB({ force = false, tabId = null, code = "" } = {}) {
  if (polling) return { ok: false, reason: "busy" };
  polling = true;
  if (tabId != null && code) visitorTab = { tabId, code, at: Date.now() };
  let processed = 0;
  try {
    const token = await loadPairingToken();
    if (!token) {
      await setStatus({ museConnected: false, paired: false, lastError: "尚未填写配对令牌" });
      return { ok: false, reason: "unpaired" };
    }
    await setStatus({ paired: true });

    const loggedIn = await hasJavDBSession();
    const firstJobs = await fetchJobs(MAX_JOBS_PER_POLL);
    if (!firstJobs.ok) {
      await sendHeartbeat(loggedIn);
      return firstJobs;
    }
    if (!force && firstJobs.body?.backgroundSync === false) {
      await sendHeartbeat(loggedIn);
      return { ok: true, skipped: true, reason: "background_disabled" };
    }
    if (!loggedIn) {
      const job = firstJobs.body?.jobs?.[0];
      if (job && job.status !== "login_required") {
        await submitResult({
          videoId: job.videoId,
          code: job.code,
          result: "auth_required",
          errorCode: "login_required",
          message: "请在浏览器中登录 JavDB",
          rating: 0,
          ratingCount: 0,
          candidates: [],
          candidateCount: 0,
        });
      }
      await sendHeartbeat(false);
      await setStatus({ lastError: "尚未登录 JavDB", currentCode: "" });
      return { ok: false, reason: "logged_out" };
    }

    const job = firstJobs.body?.jobs?.[0];
    if (!job) {
      await sendHeartbeat(true);
      await setStatus({ currentCode: "", processed: 0 });
      return { ok: true, processed: 0 };
    }

    // The rolling window and cooldown are global: background polls, page
    // triggers and manual runs all consume from the same persisted budget.
    const slot = await tryReserveMovieSlot();
    if (!slot.allowed) {
      const retryInMs = Math.max(0, slot.retryAt - Date.now());
      await sendHeartbeat(loggedIn);
      await setStatus({ currentCode: "" });
      return {
        ok: true,
        processed: 0,
        skipped: true,
        reason: slot.reason,
        retryAt: slot.retryAt,
        retryInMs,
      };
    }

    await setStatus({ currentCode: job.code, lastError: "", processed: 0 });
    let submission;
    try {
      submission = await collectJob(job, firstJobs.body?.commentsEnabled !== false);
    } catch (error) {
      submission = baseSubmission(job, {
        result: "error",
        errorCode: "network",
        message: String(error?.message ?? error),
      });
    }
    if (!submission) {
      submission = baseSubmission(job, {
        result: "error",
        errorCode: "network",
        message: "JavDB 抓取没有返回结果",
      });
    }
    if (submission.result === "blocked" && submission.errorCode === "local_throttled") {
      // Local pacing, not a JavDB block: keep the job waiting instead of
      // burning a backend failure/retry on it.
      await setStatus({
        currentCode: "",
        processed: 0,
        nextAllowedAt: submission.retryAt,
        rateLimitReason: "rate_limit",
      });
      await sendHeartbeat(loggedIn);
      return {
        ok: true,
        processed: 0,
        skipped: true,
        reason: "local_throttle",
        retryAt: submission.retryAt,
      };
    }
    if (submission.result === "blocked" || submission.result === "error") {
      await recordJavDBBackoff(submission.message);
    } else if (submission.result === "ok" || submission.result === "not_found") {
      await markJavDBSuccess();
    }

    const submitted = await submitResult(submission);
    if (!submitted.ok) {
      await setStatus({ currentCode: "", lastError: submitted.message });
      await sendHeartbeat(loggedIn);
      return submitted;
    }
    processed = 1;
    if (submission.result === "auth_required") {
      await setStatus({ currentCode: "", lastError: "请在浏览器中登录 JavDB", processed });
      await sendHeartbeat(false);
      return { ok: true, processed, result: submission.result, message: submission.message };
    }
    if (submission.result === "blocked" || submission.result === "error") {
      await setStatus({ currentCode: "", processed });
      await sendHeartbeat(true);
      return { ok: true, processed, result: submission.result, message: submission.message };
    }

    await setStatus({ currentCode: "", lastSyncAt: Date.now(), lastError: "", processed });
    await sendHeartbeat(true);
    return { ok: true, processed, result: submission.result };
  } finally {
    polling = false;
    await closeWorkerTab();
  }
}

async function schedulePollAlarm() {
  const { interval } = await loadPollingSettings();
  // A jittered one-shot alarm avoids the fixed polling cadence that automated
  // clients show; each poll schedules the next randomized wait itself.
  const baseMs = Math.max(30, interval) * 1000;
  const delayMs = jitterDelay(Math.round(baseMs * 0.8), Math.round(baseMs * 1.35));
  try {
    await chrome.alarms.clear(POLL_ALARM);
    chrome.alarms.create(POLL_ALARM, {
      delayInMinutes: Math.max(0.5, delayMs / 60000),
    });
  } catch {
    // alarm installation failure still leaves page-triggered polling working.
  }
}

async function initialize() {
  await schedulePollAlarm();
  await pollJavDB({ force: false });
}

chrome.runtime.onInstalled.addListener(() => {
  void initialize();
});

chrome.runtime.onStartup.addListener(() => {
  void initialize();
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name !== POLL_ALARM) return;
  void pollJavDB({ force: false }).finally(() => void schedulePollAlarm());
});

chrome.tabs.onRemoved.addListener((tabId) => {
  if (tabId === workerTabId) workerTabId = null;
  if (visitorTab?.tabId === tabId) visitorTab = null;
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
  if (message.type === "javdbPageReady") {
    const code = String(message.code ?? "").trim();
    if (code && sender.tab?.id != null) {
      loadPollingSettings()
        .then((settings) => {
          if (settings.openOnJavDB) {
            return pollJavDB({ force: true, tabId: sender.tab.id, code });
          }
          return null;
        })
        .then(sendResponse)
        .catch(() => sendResponse({ ok: false }));
      return true;
    }
    return false;
  }
  if (message.type === "pollJavDB") {
    pollJavDB({ force: true }).then(sendResponse);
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
    schedulePollAlarm()
      .then(() => pollJavDB({ force: false }))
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
