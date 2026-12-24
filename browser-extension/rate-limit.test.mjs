import assert from "node:assert/strict";
import test from "node:test";

import {
  applyBackoff,
  BACKOFF_DECAY_MS,
  BACKOFF_DELAYS_MS,
  BLOCKED_PAUSE_MS,
  BLOCKED_STREAK_LIMIT,
  jitterDelay,
  MAX_REQUESTS_PER_WINDOW,
  noteJavDBSuccess,
  parseRetryAfterMs,
  REQUEST_SPACING_MAX_MS,
  REQUEST_WINDOW_MS,
  reserveJavDBRequest,
  reserveMovieSlot,
} from "./rate-limit.js";

test("jitterDelay stays inside its bounds for any roll", () => {
  assert.equal(jitterDelay(10_000, 30_000, () => 0), 10_000);
  assert.equal(jitterDelay(10_000, 30_000, () => 1), 30_000);
  assert.equal(jitterDelay(10_000, 30_000, () => 0.5), 20_000);
});

test("a fresh request state reserves one request and remembers it", () => {
  const now = 1_000_000;
  const reserved = reserveJavDBRequest({ starts: [] }, now, () => 0.99);
  assert.equal(reserved.allowed, true);
  assert.equal(reserved.state.lastRequestAt, now);
  assert.deepEqual(reserved.state.requestStarts, [now]);
});

test("back-to-back requests wait a randomized spacing gap", () => {
  const now = 2_000_000;
  const state = { requestStarts: [now - 100], lastRequestAt: now - 100 };
  const reserved = reserveJavDBRequest(state, now, () => 1);
  assert.equal(reserved.allowed, false);
  assert.equal(reserved.reason, "spacing");
  assert.equal(reserved.waitMs, REQUEST_SPACING_MAX_MS - 100);
});

test("the rolling hour window caps total request volume", () => {
  const now = 10_000_000;
  const requestStarts = Array.from(
    { length: MAX_REQUESTS_PER_WINDOW },
    (_, index) => now - index * 1_000
  );
  const reserved = reserveJavDBRequest(
    { requestStarts, lastRequestAt: now - 60_000 },
    now,
    () => 0
  );
  assert.equal(reserved.allowed, false);
  assert.equal(reserved.reason, "request_window");
  const oldest = Math.min(...requestStarts);
  assert.equal(reserved.retryAt, oldest + REQUEST_WINDOW_MS);
});

test("an active cooldown rejects requests before any fetch", () => {
  const now = 5_000_000;
  const reserved = reserveJavDBRequest({ cooldownUntil: now + 1 }, now, () => 0);
  assert.equal(reserved.allowed, false);
  assert.equal(reserved.reason, "cooldown");
  assert.equal(reserved.retryAt, now + 1);
});

test("movie starts still cap at two per rolling minute", () => {
  const now = 7_000_000;
  const first = reserveMovieSlot({ starts: [] }, now);
  const second = reserveMovieSlot({ starts: first.starts }, now + 1_000);
  const third = reserveMovieSlot({ starts: second.starts }, now + 2_000);
  assert.equal(first.allowed, true);
  assert.equal(second.allowed, true);
  assert.equal(third.allowed, false);
  assert.equal(third.reason, "rate_limit");
});

test("blocks escalate the jittered ladder and then pause", () => {
  const now = 100_000;
  let state = { starts: [], requestStarts: [] };
  const delays = [];
  for (let step = 0; step < BLOCKED_STREAK_LIMIT; step += 1) {
    state = applyBackoff(state, now + step, () => 1);
    delays.push(state.cooldownUntil - (now + step));
  }
  assert.deepEqual(delays, [
    Math.round(BACKOFF_DELAYS_MS[0] * 1.25),
    Math.round(BACKOFF_DELAYS_MS[1] * 1.25),
    BLOCKED_PAUSE_MS,
  ]);
  assert.equal(state.blockedStreak, BLOCKED_STREAK_LIMIT);
});

test("an explicit Retry-After longer than the ladder wins", () => {
  const now = 200_000;
  const state = applyBackoff({ starts: [] }, now, () => 0, 20 * 60_000);
  assert.equal(state.cooldownUntil, now + 20 * 60_000);
});

test("success lifts the cooldown but keeps recent escalation", () => {
  const now = 300_000;
  const blocked = applyBackoff({ starts: [] }, now, () => 0);
  const soon = noteJavDBSuccess(blocked, now + 1_000);
  assert.equal(soon.cooldownUntil, 0);
  assert.equal(soon.blockedStreak, 0);
  assert.equal(soon.backoffLevel, blocked.backoffLevel);

  const quiet = noteJavDBSuccess(blocked, now + BACKOFF_DECAY_MS + 1_000);
  assert.equal(quiet.backoffLevel, 0);
});

test("Retry-After parses seconds, dates and garbage", () => {
  const now = Date.parse("2026-12-24T00:00:00Z");
  assert.equal(parseRetryAfterMs("90", now), 90_000);
  assert.equal(parseRetryAfterMs("Fri, 25 Dec 2026 00:00:00 GMT", now), 86_400_000);
  assert.equal(parseRetryAfterMs("soon", now), 0);
  assert.equal(parseRetryAfterMs(null, now), 0);
});
