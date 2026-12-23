// Global JavDB collection pacing. The service worker is the only component
// that talks to JavDB, so this module is the single rate-limit authority. The
// state is persisted by background.js across service-worker restarts.

export const RATE_WINDOW_MS = 60_000;
export const MAX_MOVIES_PER_WINDOW = 2;

// 30s -> 60s -> 120s (cap). A blocked or failed fetch must not hammer JavDB;
// the cap stays at two minutes so the queue can recover quickly after a
// transient verification challenge.
export const BACKOFF_DELAYS_MS = [30_000, 60_000, 120_000];

/** Keeps only starts inside the rolling window and sorts them oldest first. */
export function recentStarts(starts, now) {
  if (!Array.isArray(starts)) return [];
  return starts
    .filter((value) => Number.isFinite(value) && value <= now && now - value < RATE_WINDOW_MS)
    .sort((left, right) => left - right);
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

/** The exponential delay for the next blocked/failed attempt, capped at 2 min. */
export function backoffDelay(level) {
  const index = Number.isInteger(level) ? Math.max(0, level) : 0;
  return BACKOFF_DELAYS_MS[Math.min(index, BACKOFF_DELAYS_MS.length - 1)];
}

/** Applies one block/failure step to the persisted state. */
export function applyBackoff(state, now) {
  const level = Math.max(0, Math.min(Number(state?.backoffLevel) || 0, BACKOFF_DELAYS_MS.length - 1));
  const delay = backoffDelay(level);
  return {
    ...state,
    starts: recentStarts(state?.starts, now),
    cooldownUntil: now + delay,
    backoffLevel: Math.min(level + 1, BACKOFF_DELAYS_MS.length - 1),
    lastBlockAt: now,
  };
}
