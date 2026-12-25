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

const CONFIG = {
  dbPath: "",
  profileId: "Profile 1",
  count: 1,
  delayMinSeconds: 600,
  delayMaxSeconds: 1800,
  maxWaitSeconds: 60,
  dryRun: false,
  ...(globalThis.__MUSE_VISIT_CONFIG__ ?? {}),
};

if (!CONFIG.dbPath) {
  throw new Error("缺少数据库路径；请通过 scripts/javdb-ego-visit.sh 运行");
}
if (CONFIG.delayMinSeconds < 0 || CONFIG.delayMaxSeconds < CONFIG.delayMinSeconds) {
  throw new Error("随机等待区间无效：--delay-max 不能小于 --delay-min");
}
if (CONFIG.maxWaitSeconds <= 0) {
  throw new Error("--max-wait 必须大于 0");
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
  LIMIT 1
`;

function log(...parts) {
  console.log(new Date().toISOString(), ...parts);
}

function randomBetween(minSeconds, maxSeconds) {
  const minMs = Math.round(minSeconds * 1000);
  const maxMs = Math.round(maxSeconds * 1000);
  return Math.round(minMs + (maxMs - minMs) * Math.random()) / 1000;
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function openDatabase() {
  return new DatabaseSync(CONFIG.dbPath, { readOnly: true });
}

function pickCandidate(db) {
  const row = db.prepare(CANDIDATE_SQL).get();
  if (!row) return null;
  return {
    videoId: Number(row.videoId),
    code: String(row.code),
    fileName: String(row.fileName ?? ""),
    commentsStatus: String(row.commentsStatus ?? ""),
    jobStatus: String(row.jobStatus ?? ""),
  };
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
    const startedAt = Date.now();
    const receipt = await page.click(`css:a.box[href="${match.href}"]`);
    let detailPage = page;
    if (receipt?.popups?.length) {
      detailPage = task.page(receipt.popups[0].label);
      await detailPage.waitForLoadState().catch(() => undefined);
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
    while (Date.now() < deadline) {
      await sleep(1000);
      latest = readState(db, candidate.videoId);
      if (snapshotUpdated(before, latest)) {
        return {
          status: "collected",
          detail: {
            rating: latest.snapshot?.rating ?? 0,
            ratingCount: latest.snapshot?.ratingCount ?? 0,
            commentsStatus: latest.snapshot?.commentsStatus ?? "",
            elapsedMs: Date.now() - startedAt,
          },
        };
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
    while (CONFIG.count === 0 || visits < CONFIG.count) {
      const candidate = pickCandidate(db);
      if (!candidate) {
        log("没有等待采集评论的候选");
        break;
      }
      log(`[${visits + 1}] 随机访问 ${candidate.code}（video ${candidate.videoId}）`);
      const result = await visitCandidate(candidate, db);
      visits++;
      log(`结果 ${candidate.code}: ${result.status}`, result.detail ?? "");

      if (
        result.status === "login_required" ||
        result.status === "blocked" ||
        result.status === "auth_required"
      ) {
        stopReason = result.status;
        break;
      }
      if (result.status === "timeout" || result.status === "error") {
        stopReason = result.status;
        break;
      }
      if (CONFIG.count !== 0 && visits >= CONFIG.count) break;
      if (result.status === "collected" || result.status === "not_found") {
        const waitSeconds = randomBetween(CONFIG.delayMinSeconds, CONFIG.delayMaxSeconds);
        log(`随机等待 ${Math.round(waitSeconds)} 秒后继续`);
        await sleep(waitSeconds * 1000);
      }
    }
    if (stopReason) {
      log(`已停止：${stopReason}`);
      process.exitCode = 2;
    } else {
      log(`完成，本次访问 ${visits} 部`);
    }
  }
} finally {
  db.close();
}
