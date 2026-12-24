// Global JavDB collection pacing. The service worker is the only component
// that talks to JavDB, so this module is the single rate-limit authority. The
// state is persisted by background.js across service-worker restarts.

// Movie collections are the coarse ceiling; individual HTTP requests are the
// fine-grained limit. One movie can still mean several JavDB requests (search
// page, detail page, review AJAX), so pacing each request is what keeps the
// traffic profile respectful.
export const RATE_WINDOW_MS = 60_000;
export const MAX_MOVIES_PER_WINDOW = 2;

// Every JavDB HTTP request waits a randomized gap behind the previous one.
// Fixed intervals are the clearest automated-client signature, so every wait
// in this module is jittered instead of constant.
export const REQUEST_SPACING_MIN_MS = 10_000;
export const REQUEST_SPACING_MAX_MS = 30_000;

// Hard ceiling independent of pacing: at most 200 requests in any rolling
// hour, shared by background polls, page triggers and manual syncs.
export const REQUEST_WINDOW_MS = 60 * 60_000;
export const MAX_REQUESTS_PER_WINDOW = 200;

// 1 min -> 5 min -> 15 min (cap), jittered ±25%. A blocked or failed fetch
// must not hammer JavDB, and a single success inside a flaky period must not
// reset the escalation.
export const BACKOFF_DELAYS_MS = [60_000, 300_000, 900_000];
export const BACKOFF_JITTER_MIN = 0.75;
export const BACKOFF_JITTER_MAX = 1.25;

// Repeated blocks mean the account is being flagged: pause for half an hour
// instead of auto-retrying at the regular cap.
export const BLOCKED_STREAK_LIMIT = 3;
export const BLOCKED_PAUSE_MS = 30 * 60_000;

// A success only decays the escalation level after this much quiet time.
export const BACKOFF_DECAY_MS = 10 * 60_000;

/** Uniformly random integer delay in [minMs, maxMs]. */
export function jitterDelay(minMs, maxMs, random = Math.random) {
  const low = Math.max(0, Math.round(Number(minMs) || 0));
  const high = Math.max(low, Math.round(Number(maxMs) || 0));
  const roll = typeof random === "function" ? random() : Math.random();
  return low + Math.round((high - low) * Math.min(1, Math.max(0, roll)));
}

/** Keeps only timestamps inside the rolling window, sorted oldest first. */
export function recentTimestamps(values, now, windowMs) {
  if (!Array.isArray(values)) return [];
  const window = Math.max(1, Number(windowMs) || 1);
  return values
    .filter((value) => Number.isFinite(value) && value <= now && now - value < window)
    .sort((left, right) => left - right);
}

/** Keeps only movie starts inside the rolling window and sorts them. */
export function recentStarts(starts, now) {
  return recentTimestamps(starts, now, RATE_WINDOW_MS);
}

/**
 * Reserves one movie slot. The caller must persist the returned starts before
 * starting network work. The rolling window is the hard limit: at most two
 * movie starts in any 60 seconds, even across manual triggers and restarts.
 */
export function reserveMovieSlot(state, now) {
  const starts = recentStarts(state?.starts, now);
  const cooldownUntil = Number(state?.cooldownUntil) || 0;
  if (cooldownUntil > now) {
    return { allowed: false, reason: "cooldown", retryAt: cooldownUntil, starts };
  }
  if (starts.length >= MAX_MOVIES_PER_WINDOW) {
    return { allowed: false, reason: "rate_limit", retryAt: starts[0] + RATE_WINDOW_MS, starts };
  }
  starts.push(now);
  return { allowed: true, reason: "", retryAt: 0, starts };
}

/**
 * Reserves one JavDB HTTP request. `spacing` results are waitable: sleep
 * waitMs and call again. `cooldown` and `request_window` results must be
 * surfaced to the caller instead of retried in a loop.
 */
export function reserveJavDBRequest(state, now, random = Math.random) {
  const cooldownUntil = Number(state?.cooldownUntil) || 0;
  const requestStarts = recentTimestamps(state?.requestStarts, now, REQUEST_WINDOW_MS);
  if (cooldownUntil > now) {
    return {
      allowed: false,
      reason: "cooldown",
      retryAt: cooldownUntil,
      waitMs: 0,
      state: { ...state, requestStarts },
    };
  }
  if (requestStarts.length >= MAX_REQUESTS_PER_WINDOW) {
    return {
      allowed: false,
      reason: "request_window",
      retryAt: requestStarts[0] + REQUEST_WINDOW_MS,
      waitMs: 0,
      state: { ...state, requestStarts },
    };
  }
  const lastRequestAt = Number(state?.lastRequestAt) || 0;
  const spacing = jitterDelay(REQUEST_SPACING_MIN_MS, REQUEST_SPACING_MAX_MS, random);
  const earliest = lastRequestAt ? lastRequestAt + spacing : now;
  if (earliest > now) {
    return {
      allowed: false,
      reason: "spacing",
      retryAt: earliest,
      waitMs: earliest - now,
      state: { ...state, requestStarts },
    };
  }
  requestStarts.push(now);
  return {
    allowed: true,
    reason: "",
    retryAt: 0,
    waitMs: 0,
    state: { ...state, requestStarts, lastRequestAt: now },
  };
}

/** The jittered delay for the next blocked/failed attempt, ladder-capped. */
export function backoffDelay(level, random = Math.random) {
  const index = Number.isInteger(level) ? Math.max(0, level) : 0;
  const capped = BACKOFF_DELAYS_MS[Math.min(index, BACKOFF_DELAYS_MS.length - 1)];
  return jitterDelay(
    Math.round(capped * BACKOFF_JITTER_MIN),
    Math.round(capped * BACKOFF_JITTER_MAX),
    random
  );
}

/** Parses a Retry-After header (delay-seconds or HTTP-date) into ms. */
export function parseRetryAfterMs(value, now = Date.now()) {
  const text = String(value ?? "").trim();
  if (!text) return 0;
  if (/^\d+$/.test(text)) return Math.max(0, Number(text) * 1000);
  const date = Date.parse(text);
  if (!Number.isFinite(date)) return 0;
  return Math.max(0, date - now);
}

/**
 * Applies one block/failure step to the persisted state. Repeated blocks
 * switch from the jittered ladder to a long pause; an explicit Retry-After
 * always wins when it asks for more.
 */
export function applyBackoff(state, now, random = Math.random, retryAfterMs = 0) {
  const level = Math.max(
    0,
    Math.min(Number(state?.backoffLevel) || 0, BACKOFF_DELAYS_MS.length - 1)
  );
  const blockedStreak = (Number(state?.blockedStreak) || 0) + 1;
  const paused = blockedStreak >= BLOCKED_STREAK_LIMIT;
  const delay = Math.max(
    paused ? BLOCKED_PAUSE_MS : backoffDelay(level, random),
    Math.max(0, Number(retryAfterMs) || 0)
  );
  return {
    ...state,
    starts: recentStarts(state?.starts, now),
    requestStarts: recentTimestamps(state?.requestStarts, now, REQUEST_WINDOW_MS),
    cooldownUntil: now + delay,
    backoffLevel: Math.min(level + 1, BACKOFF_DELAYS_MS.length - 1),
    blockedStreak,
    lastBlockAt: now,
  };
}

/**
 * A successful (or confirmed absent) movie decays the limiter: the current
 * cooldown lifts and the block streak clears, but the escalation level only
 * resets after a quiet period so alternating success/error cycles escalate.
 */
export function noteJavDBSuccess(state, now) {
  const lastBlockAt = Number(state?.lastBlockAt) || 0;
  const quiet = !lastBlockAt || now - lastBlockAt >= BACKOFF_DECAY_MS;
  return {
    ...state,
    cooldownUntil: 0,
    backoffLevel: quiet ? 0 : Math.max(0, Number(state?.backoffLevel) || 0),
    blockedStreak: 0,
  };
}
