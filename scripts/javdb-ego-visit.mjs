// Randomly opens JavDB detail pages for favorites whose comments have not been
// collected yet, using the ego browser profile that has the Muse extension and
// a logged-in JavDB session. Run through scripts/javdb-ego-visit.sh, which
// injects globalThis.__MUSE_VISIT_CONFIG__ before piping this file to
// `ego-browser nodejs`.
//
// The helper only reads app.db; Muse remains the writer and the source of truth
// for snapshots and comment filtering. The extension on the opened JavDB page
// performs the real collection and submits it to Muse as usual.

const { DatabaseSync } = await import("node:sqlite");
const { existsSync, appendFileSync, mkdirSync } = await import("node:fs");
const { dirname } = await import("node:path");

const CONFIG = {
  dbPath: "",
  profileId: "Profile 1",
  count: 1,
  delayMinSeconds: 40,
  delayMaxSeconds: 180,
  sessionMinSize: 1,
  sessionMaxSize: 5,
  restMinSeconds: 1800,
  restMaxSeconds: 9000,
  longRestProbability: 0.08,
  longRestMinSeconds: 7200,
  longRestMaxSeconds: 14400,
  intraPauseProbability: 0.18,
  intraPauseMinSeconds: 300,
  intraPauseMaxSeconds: 600,
  activeStartHour: 9,
  activeEndHour: 23.5,
  nightSessionProbability: 0.05,
  stopFile: "",
  logFile: "",
  maxWaitSeconds: 60,
  searchDwellMinMs: 1200,
  searchDwellMaxMs: 4500,
  detailDwellMinMs: 2500,
  detailDwellMaxMs: 8000,
  dryRun: false,
  ...(globalThis.__MUSE_VISIT_CONFIG__ ?? {}),
};

if (!CONFIG.dbPath) {
  throw new Error("缺少数据库路径；请通过 scripts/javdb-ego-visit.sh 运行");
}
if (CONFIG.delayMinSeconds < 0 || CONFIG.delayMaxSeconds < CONFIG.delayMinSeconds) {
  throw new Error("随机等待区间无效：--delay-max 不能小于 --delay-min");
}
if (CONFIG.restMinSeconds < 0 || CONFIG.restMaxSeconds < CONFIG.restMinSeconds) {
  throw new Error("会话休息区间无效：--rest-max 不能小于 --rest-min");
}
if (
  !Number.isInteger(CONFIG.sessionMinSize) ||
  !Number.isInteger(CONFIG.sessionMaxSize) ||
  CONFIG.sessionMinSize < 1 ||
  CONFIG.sessionMaxSize < CONFIG.sessionMinSize
) {
  throw new Error("会话长度无效：--session-min 至少为 1 且不能大于 --session-max");
}
if (
  !Number.isFinite(CONFIG.activeStartHour) ||
  !Number.isFinite(CONFIG.activeEndHour) ||
  CONFIG.activeStartHour < 0 ||
  CONFIG.activeEndHour > 24 ||
  CONFIG.activeStartHour >= CONFIG.activeEndHour
) {
  throw new Error("活跃时段无效：需要 0 <= --active-start < --active-end <= 24");
}
if (
  !Number.isFinite(CONFIG.longRestProbability) ||
  CONFIG.longRestProbability < 0 ||
  CONFIG.longRestProbability > 1 ||
  !Number.isFinite(CONFIG.intraPauseProbability) ||
  CONFIG.intraPauseProbability < 0 ||
  CONFIG.intraPauseProbability > 1 ||
  !Number.isFinite(CONFIG.nightSessionProbability) ||
  CONFIG.nightSessionProbability < 0 ||
  CONFIG.nightSessionProbability > 1
) {
  throw new Error("概率配置无效：需要 0 到 1 之间");
}
if (CONFIG.maxWaitSeconds <= 0) {
  throw new Error("--max-wait 必须大于 0");
}
for (const [minKey, maxKey] of [
  ["searchDwellMinMs", "searchDwellMaxMs"],
  ["detailDwellMinMs", "detailDwellMaxMs"],
  ["longRestMinSeconds", "longRestMaxSeconds"],
  ["intraPauseMinSeconds", "intraPauseMaxSeconds"],
]) {
  if (
    !Number.isFinite(CONFIG[minKey]) ||
    !Number.isFinite(CONFIG[maxKey]) ||
    CONFIG[minKey] < 0 ||
    CONFIG[maxKey] < CONFIG[minKey]
  ) {
    throw new Error(`时间区间无效：${minKey} / ${maxKey}`);
  }
}
if (CONFIG.logFile) {
  try {
    mkdirSync(dirname(CONFIG.logFile), { recursive: true });
  } catch {}
}

const CANDIDATE_SQL = `
  SELECT
    v.id AS videoId,
    COALESCE(NULLIF(TRIM(j.code), ''), NULLIF(TRIM(vj.code), ''), '') AS code,
    COALESCE(s.comments_status, '') AS commentsStatus,
    COALESCE(j.status, '') AS jobStatus,
    v.file_name AS fileName
  FROM videos v
  LEFT JOIN javdb_sync_jobs j ON j.video_id = v.id
  LEFT JOIN javdb_snapshots s ON s.video_id = v.id
  LEFT JOIN video_jav vj ON vj.video_id = v.id
  WHERE v.deleted_at IS NULL
    AND COALESCE(NULLIF(TRIM(j.code), ''), NULLIF(TRIM(vj.code), ''), '') <> ''
    AND (
      s.video_id IS NULL
      OR s.comments_status NOT IN ('ready', 'empty', 'filtered_empty')
    )
    AND NOT (
      j.video_id IS NOT NULL
      AND j.active = 0
      AND j.status IN ('waiting', 'login_required')
    )
  ORDER BY RANDOM()
  LIMIT 100
`;

// Muse keys a favorite with a part marker separately from the bare work
// ("ABC-123-1" vs "ABC-123"), while a JavDB detail page only knows the base
// code. Opening such a page reports a success to the extension but matches no
// favorite in Muse, so the visit waits forever. These helpers mirror
// backend/jav/check.go and backend/jav/extractor.go closely enough to skip
// those candidates here.
const FC2_CODE_PATTERN =
  /(?:^|[^a-z0-9])FC2(?:[-_ ]?PPV)?(?:[-_ ]*|\)\()([0-9]{6,10})(?:[-_. ]+([0-9]{1,3})([^0-9a-z]|$)|[-_. ]*([a-z])([^0-9a-z]|$))?/di;
const NAME_CODE_PATTERN =
  /([a-z]{2,6})[-_ ]?([0-9]{2,5})(?:[-_. ]+([0-9]{1,3})([^0-9a-z]|$)|[-_. ]*([a-z])([^0-9a-z]|$))?/dgi;
const FC2_MARKER_PATTERN = /(?:^|[^a-z0-9])FC2(?:[-_ ]?PPV)?(?:\b|[-_ ])/i;
const IGNORED_CODE_PREFIXES = new Set([
  "VIDEO",
  "MOVIE",
  "SAMPLE",
  "HOLIDAY",
  "SEASON",
  "EPISODE",
  "RESOLUTION",
  "PART",
  "DISC",
  "VOL",
]);

function normalizeCode(value) {
  return String(value ?? "")
    .replace(/[\u200b\ufeff]/g, "")
    .replace(/[\s\u00a0\u3000]+/g, " ")
    .trim()
    .toUpperCase()
    .replace(/^FC2-PPV-/, "FC2-");
}

function partFromMatch(base, indices, numericPart, numericBoundary, letterPart, letterBoundary) {
  const pick = (partIndex, boundaryIndex, letter) => {
    const partRange = indices[partIndex];
    const boundaryRange = indices[boundaryIndex];
    if (!partRange || !boundaryRange) return "";
    const [start, end] = partRange;
    const [boundaryStart, boundaryEnd] = boundaryRange;
    if (
      boundaryEnd - boundaryStart === 1 &&
      base[boundaryStart] === "." &&
      boundaryEnd < base.length &&
      /[0-9]/.test(base[boundaryEnd])
    ) {
      return "";
    }
    const part = base.slice(start, end);
    if (letter) return part.toUpperCase();
    return part.replace(/^0+/, "") || "0";
  };
  return (
    pick(numericPart, numericBoundary, false) ||
    pick(letterPart, letterBoundary, true)
  );
}

function extractNameCodes(fileName) {
  const base = String(fileName ?? "")
    .replace(/^.*[\\/]/, "")
    .replace(/\.[^.]+$/, "");
  const fc2 = FC2_CODE_PATTERN.exec(base);
  if (fc2) {
    const number = fc2[1].replace(/^0+/, "") || "0";
    if (number.length >= 6 && number.length <= 7) {
      return [
        {
          code: `FC2-${number}`,
          part: partFromMatch(base, fc2.indices, 2, 3, 4, 5),
        },
      ];
    }
  }
  if (FC2_MARKER_PATTERN.test(base)) return [];
  const out = [];
  const seen = new Set();
  NAME_CODE_PATTERN.lastIndex = 0;
  let match;
  while ((match = NAME_CODE_PATTERN.exec(base)) !== null) {
    const prefix = match[1].toUpperCase();
    if (IGNORED_CODE_PREFIXES.has(prefix)) continue;
    let number = match[2];
    if (number.length >= 4) number = number.replace(/^0+/, "") || "0";
    const code = `${prefix}-${number}`;
    const part = partFromMatch(base, match.indices, 3, 4, 5, 6);
    const key = `${code}\0${part}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ code, part });
  }
  return out;
}

function hasPartMarker(fileName, code) {
  const target = normalizeCode(code);
  if (!target) return false;
  return extractNameCodes(fileName).some(
    (candidate) => candidate.code === target && candidate.part !== "",
  );
}

function formatLocalDateTime(date) {
  const pad = (value) => String(value).padStart(2, "0");
  const offsetMinutes = -date.getTimezoneOffset();
  const sign = offsetMinutes >= 0 ? "+" : "-";
  const offsetHours = Math.floor(Math.abs(offsetMinutes) / 60);
  const offsetMins = Math.abs(offsetMinutes) % 60;
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())} UTC${sign}${pad(offsetHours)}:${pad(offsetMins)}`;
}

function formatLogPart(part) {
  if (typeof part === "string") return part;
  try {
    return JSON.stringify(part);
  } catch {
    return String(part);
  }
}

function log(...parts) {
  const line = `${formatLocalDateTime(new Date())} ${parts.map(formatLogPart).join(" ")}`;
  console.log(line);
  if (!CONFIG.logFile) return;
  try {
    appendFileSync(CONFIG.logFile, `${line}\n`, "utf8");
  } catch (error) {
    console.log(`日志写入失败：${error?.message ?? error}`);
  }
}

function randomBetween(minSeconds, maxSeconds) {
  const minMs = Math.round(minSeconds * 1000);
  const maxMs = Math.round(maxSeconds * 1000);
  return Math.round(minMs + (maxMs - minMs) * Math.random()) / 1000;
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function stopRequested() {
  return Boolean(CONFIG.stopFile) && existsSync(CONFIG.stopFile);
}

// Long waits sleep in short chunks so a stop file is noticed promptly even
// while the script is between sessions or waiting for the active window.
async function waitWithStop(ms) {
  let remainingMs = Math.max(0, Math.round(ms));
  while (remainingMs > 0) {
    if (stopRequested()) return true;
    const chunk = Math.min(remainingMs, 3000);
    await sleep(chunk);
    remainingMs -= chunk;
  }
  return stopRequested();
}

function formatDuration(ms) {
  const totalSeconds = Math.max(0, Math.round(ms / 1000));
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  if (hours > 0) return `${hours} 小时 ${minutes} 分`;
  if (minutes > 0) return `${minutes} 分 ${seconds} 秒`;
  return `${seconds} 秒`;
}

function pickSessionSize() {
  const min = CONFIG.sessionMinSize;
  const max = CONFIG.sessionMaxSize;
  if (max <= min) return min;
  // Triangular distribution peaking near the middle (2–3 works for 1..5).
  const u = Math.random();
  const triangular = u < 0.5 ? Math.sqrt(u / 2) : 1 - Math.sqrt((1 - u) / 2);
  return Math.min(max, Math.max(min, Math.round(min + triangular * (max - min))));
}

function isActiveTime(date) {
  const hours = date.getHours() + date.getMinutes() / 60 + date.getSeconds() / 3600;
  return hours >= CONFIG.activeStartHour && hours < CONFIG.activeEndHour;
}

function nextActiveStartMs(date) {
  const startHour = Math.floor(CONFIG.activeStartHour);
  const startMinute = Math.round((CONFIG.activeStartHour - startHour) * 60);
  const next = new Date(date);
  next.setHours(startHour, startMinute, 0, 0);
  if (next.getTime() <= date.getTime()) next.setDate(next.getDate() + 1);
  return next.getTime();
}

function nextActiveStartDelayMs(date) {
  return nextActiveStartMs(date) - date.getTime() + randomInt(0, 20 * 60 * 1000);
}

function openDatabase() {
  return new DatabaseSync(CONFIG.dbPath, { readOnly: true });
}

function pickCandidate(db, excludedVideoIds = new Set()) {
  const rows = db.prepare(CANDIDATE_SQL).all();
  for (const row of rows) {
    const videoId = Number(row.videoId);
    if (excludedVideoIds.has(videoId)) continue;
    const code = String(row.code ?? "");
    const fileName = String(row.fileName ?? "");
    if (hasPartMarker(fileName, code)) continue;
    return {
      videoId,
      code,
      fileName,
      commentsStatus: String(row.commentsStatus ?? ""),
      jobStatus: String(row.jobStatus ?? ""),
    };
  }
  return null;
}

function readState(db, videoId) {
  const snapshot = db
    .prepare(
      `SELECT updated_at, rating, rating_count, comments_status
       FROM javdb_snapshots WHERE video_id = ?`,
    )
    .get(videoId);
  const job = db
    .prepare(
      `SELECT updated_at, status, error_code, last_error
       FROM javdb_sync_jobs WHERE video_id = ?`,
    )
    .get(videoId);
  return {
    snapshot: snapshot
      ? {
          updatedAt: Number(snapshot.updated_at) || 0,
          rating: Number(snapshot.rating) || 0,
          ratingCount: Number(snapshot.rating_count) || 0,
          commentsStatus: String(snapshot.comments_status ?? ""),
        }
      : null,
    job: job
      ? {
          updatedAt: Number(job.updated_at) || 0,
          status: String(job.status ?? ""),
          errorCode: String(job.error_code ?? ""),
          lastError: String(job.last_error ?? ""),
        }
      : null,
  };
}

function snapshotUpdated(before, after) {
  if (!after.snapshot) return false;
  if (!before.snapshot) return true;
  return after.snapshot.updatedAt > before.snapshot.updatedAt;
}

// The content script mirrors the extension's visit response onto the detail
// page, so the script can distinguish an explicit "matched and queued" reply
// from a silent no-op instead of waiting for the snapshot until timeout.
const VISIT_ACK_ATTR = "data-muse-javdb-visit";

async function readVisitAck(page, candidateCode) {
  try {
    const raw = await page.evaluate(
      (attr) => document.documentElement?.getAttribute(attr) ?? "",
      VISIT_ACK_ATTR,
    );
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return null;
    if (normalizeCode(parsed.code) !== normalizeCode(candidateCode)) return null;
    return {
      ok: parsed.ok === true,
      submitted: parsed.submitted === true,
      code: String(parsed.code ?? ""),
      result: String(parsed.result ?? ""),
      updated: Number(parsed.updated) || 0,
      reason: String(parsed.reason ?? ""),
      message: String(parsed.message ?? ""),
      at: Number(parsed.at) || 0,
    };
  } catch {
    return null;
  }
}

function randomInt(min, max) {
  const low = Math.ceil(min);
  const high = Math.floor(max);
  if (high <= low) return low;
  return low + Math.floor(Math.random() * (high - low + 1));
}

async function pagePathname(page) {
  try {
    return new URL(await page.url()).pathname;
  } catch {
    return "";
  }
}

async function viewportOf(page) {
  return page
    .evaluate(() => ({ width: window.innerWidth, height: window.innerHeight }))
    .catch(() => ({ width: 1280, height: 800 }));
}

async function wanderPointer(page, viewport) {
  const x = randomInt(Math.round(viewport.width * 0.08), Math.round(viewport.width * 0.92));
  const y = randomInt(Math.round(viewport.height * 0.12), Math.round(viewport.height * 0.88));
  await page.mouse
    .move(x, y, { steps: randomInt(4, 16), label: "随意移动鼠标" })
    .catch(() => undefined);
}

// A short, irregular read-like pause: move the pointer, scroll a little, and
// never click. It gives the page some human-shaped input and braces the timing
// between a search result and its detail page.
async function simulateReading(page, minMs, maxMs) {
  const viewport = await viewportOf(page);
  const deadline = Date.now() + randomInt(minMs, maxMs);
  let lastScrollAt = 0;
  while (Date.now() < deadline) {
    await wanderPointer(page, viewport);
    await sleep(randomInt(180, 550));
    if (Date.now() - lastScrollAt > 900 && Math.random() < 0.55) {
      const down = Math.random() < 0.65;
      const delta = randomInt(90, 380) * (down ? 1 : -1);
      await page.mouse
        .wheel(0, delta, { label: down ? "向下浏览页面" : "向上浏览页面" })
        .catch(() => undefined);
      lastScrollAt = Date.now();
      await sleep(randomInt(220, 600));
    }
  }
}

async function locateCard(page, selector) {
  const readRect = () =>
    page
      .evaluate((sel) => {
        const node = document.querySelector(sel);
        if (!node) return null;
        const rect = node.getBoundingClientRect();
        return {
          x: rect.x,
          y: rect.y,
          width: rect.width,
          height: rect.height,
          viewportWidth: window.innerWidth,
          viewportHeight: window.innerHeight,
        };
      }, selector)
      .catch(() => null);

  for (let attempt = 0; attempt < 8; attempt++) {
    const rect = await readRect();
    if (!rect) return null;
    const margin = 48;
    if (rect.y >= margin && rect.y + rect.height <= rect.viewportHeight - margin) {
      return rect;
    }
    await page.mouse
      .move(
        randomInt(Math.round(rect.viewportWidth * 0.25), Math.round(rect.viewportWidth * 0.75)),
        randomInt(Math.round(rect.viewportHeight * 0.3), Math.round(rect.viewportHeight * 0.7)),
        { steps: randomInt(4, 10), label: "移向页面中部" },
      )
      .catch(() => undefined);
    const centerY = rect.y + rect.height / 2;
    const delta = Math.max(-500, Math.min(500, Math.round(centerY - rect.viewportHeight / 2)));
    await page.mouse
      .wheel(0, delta, { label: "滚动到目标卡片" })
      .catch(() => undefined);
    await sleep(randomInt(250, 550));
  }
  const finalRect = await readRect();
  if (
    finalRect &&
    finalRect.y + finalRect.height > 48 &&
    finalRect.y < finalRect.viewportHeight - 48
  ) {
    return finalRect;
  }
  return null;
}

async function clickCardLikeHuman(page, selector) {
  const rect = await locateCard(page, selector);
  if (!rect) throw new Error(`找不到目标卡片：${selector}`);
  const clickX = Math.round(
    Math.max(
      rect.x + 6,
      Math.min(
        rect.x + rect.width - 6,
        rect.x + rect.width * (0.3 + Math.random() * 0.4),
      ),
    ),
  );
  const clickY = Math.round(
    Math.max(
      rect.y + 6,
      Math.min(
        Math.min(rect.y + rect.height - 6, rect.viewportHeight - 6),
        rect.y + rect.height * (0.25 + Math.random() * 0.5),
      ),
    ),
  );
  await page.mouse
    .move(clickX + randomInt(-24, 24), clickY + randomInt(-16, 16), {
      steps: randomInt(8, 20),
      label: "移向作品卡片",
    })
    .catch(() => undefined);
  await sleep(randomInt(120, 340));
  await page.mouse
    .move(clickX, clickY, { steps: randomInt(3, 7), label: "对准作品卡片" })
    .catch(() => undefined);
  await sleep(randomInt(60, 180));
  await page.mouse.click(clickX, clickY, {
    delay: randomInt(45, 110),
    label: "打开详情页",
  });
}

async function findDetailPage(task, fallbackPage) {
  for (let attempt = 0; attempt < 16; attempt++) {
    if (/^\/v\//.test(await pagePathname(fallbackPage))) return fallbackPage;
    const pages = await task.pages().catch(() => []);
    for (const page of pages) {
      if (page.label === fallbackPage.label) continue;
      if (/^\/v\//.test(await pagePathname(page))) return page;
    }
    await sleep(500);
  }
  return null;
}

async function visitCandidate(candidate, db) {
  const taskName = `javdb-visit-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
  const task = await createTaskSpace(taskName, { profileId: CONFIG.profileId });
  try {
    const page = await task.newPage();
    const searchURL = `https://javdb.com/search?q=${encodeURIComponent(candidate.code)}&f=all`;
    await page.goto(searchURL);
    await page.waitForFunction(() => {
      if (/^\/login(?:\/|\?|$)/i.test(location.pathname)) return true;
      if (document.querySelector("a.box[href^='/v/']")) return true;
      if (document.querySelector("#challenge-form, #cf-challenge-running, #challenge-running")) return true;
      return false;
    }, undefined, { timeout: 10000 }).catch(() => undefined);

    const match = await page.evaluate(
      (targetCode) => {
        const normalize = (value) =>
          String(value ?? "")
            .replace(/[\u200b\ufeff]/g, "")
            .replace(/[\s\u00a0\u3000]+/g, " ")
            .trim()
            .toUpperCase()
            .replace(/^FC2-PPV-/, "FC2-");
        const cards = [...document.querySelectorAll("a.box[href^='/v/']")];
        const matching = cards.find(
          (card) => normalize(card.querySelector(".video-title strong")?.textContent) === normalize(targetCode),
        );
        return {
          href: matching?.getAttribute("href") ?? "",
          cards: cards.length,
          login: /^\/login(?:\/|\?|$)/i.test(location.pathname),
          blocked:
            Boolean(document.querySelector("#challenge-form, #cf-challenge-running, #challenge-running")) ||
            /Just a moment|Attention Required|Cloudflare|人机验证|人機驗證|安全验证|安全驗證/i.test(
              String(document.title ?? ""),
            ),
          url: location.href,
          title: String(document.title ?? ""),
        };
      },
      candidate.code,
    );

    if (match.login) {
      return { status: "login_required", detail: "JavDB 登录已失效，请先在 ego 浏览器重新登录" };
    }
    if (match.blocked) {
      return { status: "blocked", detail: "JavDB 搜索页触发了验证" };
    }
    if (!match.href) {
      return {
        status: "not_found",
        detail: `搜索结果中没有匹配 ${candidate.code} 的卡片（共 ${match.cards} 张）`,
      };
    }

    const before = readState(db, candidate.videoId);
    await simulateReading(page, CONFIG.searchDwellMinMs, CONFIG.searchDwellMaxMs);
    const cardSelector = `a.box[href="${match.href}"]`;
    const startedAt = Date.now();
    let detailPage = null;
    try {
      await clickCardLikeHuman(page, cardSelector);
      detailPage = await findDetailPage(task, page);
    } catch {
      detailPage = null;
    }
    if (!detailPage) {
      const receipt = await page.click(`css:${cardSelector}`);
      detailPage = page;
      if (receipt?.popups?.length) {
        detailPage = task.page(receipt.popups[0].label);
        await detailPage.waitForLoadState().catch(() => undefined);
      }
    }
    await detailPage
      .waitForFunction(() => /^\/v\//.test(location.pathname), undefined, { timeout: 20000 })
      .catch(() => undefined);
    const detailState = await detailPage
      .evaluate(() => ({
        login: /^\/login(?:\/|\?|$)/i.test(location.pathname),
        blocked:
          Boolean(document.querySelector("#challenge-form, #cf-challenge-running, #challenge-running")) ||
          /Just a moment|Attention Required|Cloudflare|人机验证|人機驗證|安全验证|安全驗證/i.test(
            String(document.title ?? ""),
          ),
      }))
      .catch(() => null);
    if (detailState?.login) {
      return { status: "login_required", detail: "JavDB 登录已失效，请先在 ego 浏览器重新登录" };
    }
    if (detailState?.blocked) {
      return { status: "blocked", detail: "JavDB 详情页触发了验证" };
    }

    const deadline = Date.now() + CONFIG.maxWaitSeconds * 1000;
    let latest = before;
    let ack = null;
    while (Date.now() < deadline) {
      await sleep(1000);
      ack = (await readVisitAck(detailPage, candidate.code)) ?? ack;
      if (ack) {
        if (!ack.ok) {
          return {
            status: "error",
            detail: {
              stage: "extension",
              message: ack.message || ack.reason || "扩展提交失败",
              ack,
            },
          };
        }
        if (ack.result === "auth_required") {
          return { status: "login_required", detail: ack.message || "需要登录 JavDB" };
        }
        if (ack.result === "blocked") {
          return { status: "blocked", detail: ack.message || "JavDB 验证拦截" };
        }
        if (!ack.submitted) {
          return {
            status: "error",
            detail: {
              stage: "extension",
              message: `扩展未提交该页面：${ack.reason || ack.result || "未知原因"}`,
              ack,
            },
          };
        }
        if (ack.result && ack.result !== "ok") {
          return {
            status: "error",
            detail: {
              stage: "backend",
              message: `后端返回 ${ack.result}${ack.message ? `：${ack.message}` : ""}`,
              ack,
            },
          };
        }
        if (ack.result === "ok" && ack.updated <= 0) {
          return {
            status: "unmatched",
            detail: { code: candidate.code, message: "Muse 未匹配到该番号", ack },
          };
        }
      }
      latest = readState(db, candidate.videoId);
      if (snapshotUpdated(before, latest)) {
        if (ack?.ok && ack.result === "ok" && ack.updated > 0) {
          const collectedAt = Date.now();
          await simulateReading(detailPage, CONFIG.detailDwellMinMs, CONFIG.detailDwellMaxMs);
          return {
            status: "collected",
            detail: {
              rating: latest.snapshot?.rating ?? 0,
              ratingCount: latest.snapshot?.ratingCount ?? 0,
              commentsStatus: latest.snapshot?.commentsStatus ?? "",
              elapsedMs: collectedAt - startedAt,
              dwellMs: Date.now() - collectedAt,
              ack: { result: ack.result, updated: ack.updated },
            },
          };
        }
        // A snapshot change without a positive extension ack is not trusted
        // as this visit's result; keep waiting for the ack until the deadline.
      }
      const jobChanged =
        latest.job && latest.job.updatedAt > (before.job?.updatedAt ?? 0);
      if (jobChanged && latest.job.status === "login_required") {
        return { status: "login_required", detail: latest.job.lastError || "需要登录 JavDB" };
      }
      if (
        jobChanged &&
        latest.job.status === "failed" &&
        (latest.job.errorCode === "blocked" || latest.job.errorCode === "login_required")
      ) {
        return {
          status: "blocked",
          detail: latest.job.lastError || "JavDB 验证拦截或登录失效",
        };
      }
    }
    return {
      status: "timeout",
      detail: {
        elapsedMs: Date.now() - startedAt,
        ack,
        job: latest.job,
        snapshot: latest.snapshot,
      },
    };
  } finally {
    await task.finish({ keep: [] }).catch(() => undefined);
  }
}

const db = openDatabase();
try {
  if (CONFIG.dryRun) {
    const candidate = pickCandidate(db);
    console.log(JSON.stringify({ dryRun: true, candidate }, null, 2));
  } else {
    let visits = 0;
    let stopReason = "";
    let stoppedByFile = false;
    let nightSessionUsed = false;
    const skippedVideoIds = new Set();
    const remainingLimit = () => CONFIG.count === 0 || visits < CONFIG.count;

    mainLoop: while (remainingLimit()) {
      if (stopRequested()) {
        stoppedByFile = true;
        break;
      }
      let sessionSize = pickSessionSize();
      if (CONFIG.count !== 0) {
        sessionSize = Math.min(sessionSize, CONFIG.count - visits);
      }
      if (sessionSize <= 0) break;

      if (!isActiveTime(new Date())) {
        if (!nightSessionUsed && Math.random() < CONFIG.nightSessionProbability) {
          nightSessionUsed = true;
          sessionSize = Math.min(sessionSize, randomInt(1, 2));
          log(`夜间短会话，计划浏览 ${sessionSize} 部`);
        } else {
          const waitMs = nextActiveStartDelayMs(new Date());
          const wakeAt = new Date(Date.now() + waitMs);
          log(
            `当前为非活跃时段，等待 ${formatDuration(waitMs)}，预计下次激活时间 ${formatLocalDateTime(wakeAt)}`,
          );
          if (await waitWithStop(waitMs)) {
            stoppedByFile = true;
            break;
          }
          continue;
        }
      } else {
        nightSessionUsed = false;
        log(`开始浏览会话，计划浏览 ${sessionSize} 部（本轮已完成 ${visits} 部）`);
      }

      for (let slot = 0; slot < sessionSize && remainingLimit(); slot++) {
        if (stopRequested()) {
          stoppedByFile = true;
          break mainLoop;
        }
        const candidate = pickCandidate(db, skippedVideoIds);
        if (!candidate) {
          log("没有等待采集评论的候选");
          break mainLoop;
        }
        log(
          `[${visits + 1}] 随机访问 ${candidate.code}（video ${candidate.videoId}，会话 ${slot + 1}/${sessionSize}）`,
        );
        const result = await visitCandidate(candidate, db);
        visits++;
        log(`结果 ${candidate.code}: ${result.status}`, result.detail ?? "");

        if (result.status === "unmatched") {
          skippedVideoIds.add(candidate.videoId);
        }
        if (
          result.status === "login_required" ||
          result.status === "blocked" ||
          result.status === "auth_required"
        ) {
          stopReason = result.status;
          break mainLoop;
        }
        if (result.status === "timeout" || result.status === "error") {
          stopReason = result.status;
          break mainLoop;
        }
        if (!remainingLimit()) break mainLoop;
        if (
          result.status === "collected" ||
          result.status === "not_found" ||
          result.status === "unmatched"
        ) {
          if (slot + 1 < sessionSize) {
            const usePause = Math.random() < CONFIG.intraPauseProbability;
            const waitSeconds = usePause
              ? randomBetween(CONFIG.intraPauseMinSeconds, CONFIG.intraPauseMaxSeconds)
              : randomBetween(CONFIG.delayMinSeconds, CONFIG.delayMaxSeconds);
            log(`${usePause ? "会话中临时停顿" : "会话内等待"} ${Math.round(waitSeconds)} 秒后继续`);
            if (await waitWithStop(waitSeconds * 1000)) {
              stoppedByFile = true;
              break mainLoop;
            }
          }
        }
      }

      if (!remainingLimit()) break;
      const useLongRest = Math.random() < CONFIG.longRestProbability;
      const restSeconds = useLongRest
        ? randomBetween(CONFIG.longRestMinSeconds, CONFIG.longRestMaxSeconds)
        : randomBetween(CONFIG.restMinSeconds, CONFIG.restMaxSeconds);
      const restMs = restSeconds * 1000;
      const restEndsAt = new Date(Date.now() + restMs);
      const restEndsInActiveTime = isActiveTime(restEndsAt);
      const expectedWakeAt = restEndsInActiveTime
        ? restEndsAt
        : new Date(nextActiveStartMs(restEndsAt));
      const activeWindowHint = restEndsInActiveTime
        ? ""
        : "（休息结束时为非活跃时段，预计顺延到活跃时段开始，另加 0–20 分钟随机抖动）";
      log(
        `${useLongRest ? "会话结束，长休息" : "会话结束，休息"} ${formatDuration(restMs)}，预计下次激活时间 ${formatLocalDateTime(expectedWakeAt)}${activeWindowHint}`,
      );
      if (await waitWithStop(restMs)) {
        stoppedByFile = true;
        break;
      }
    }

    if (stoppedByFile) {
      log(`检测到停止文件，结束本轮（本次访问 ${visits} 部）`);
    } else if (stopReason) {
      log(`已停止：${stopReason}`);
      process.exitCode = 2;
    } else {
      log(`完成，本次访问 ${visits} 部`);
    }
  }
} finally {
  db.close();
}
