import { useCallback, useEffect, useRef, useState } from "react";

import { client } from "../services/client";
import type { PreviewState } from "../types";
import { videoPreviewURL } from "../utils/format";

/** 生成中轮询后端状态的间隔。 */
export const PREVIEW_POLL_MS = 400;
/** 首次生成（含 4K60 排队）的最长等待；超过后静默回退封面。 */
export const PREVIEW_POLL_TIMEOUT_MS = 25_000;

export type PreviewPhase = "idle" | "loading" | "ready";

export type PreviewRequest = {
  /** idle = 留在封面；loading = 等生成；ready = 可播放。 */
  phase: PreviewPhase;
  /** ready 时的预览片地址，其余情况为 null。 */
  mediaURL: string | null;
  /** 开始一次预览：已缓存时很快进入 ready，否则轮询到完成或超时。 */
  activate: () => void;
  /** 立即停止等待/播放并回到封面；不影响后端已排队的生成。 */
  stop: () => void;
};

// 同一时间只允许一张卡片预览（桌面悬停或移动长按共用）。后触发的卡片会
// 立即停掉前一张，避免两个视频同时解码。
let activeStop: (() => void) | null = null;

/**
 * 按需向客户端要一段视频预览，并管理轮询与过期响应。
 *
 * 后端只返回三态：ready / pending / unavailable。这里不向界面暴露错误：
 * 请求失败、超时或 unavailable 都静默回到封面，下一次悬停/长按再试。
 */
export function usePreviewRequest(videoId: number, eligible: boolean): PreviewRequest {
  const [state, setState] = useState<{ phase: PreviewPhase; mediaURL: string | null }>({
    phase: "idle",
    mediaURL: null,
  });

  const token = useRef(0);
  const active = useRef(false);
  const pollTimer = useRef<number | null>(null);
  const timeoutTimer = useRef<number | null>(null);
  const eligibleRef = useRef(eligible);
  eligibleRef.current = eligible;
  const videoIdRef = useRef(videoId);
  videoIdRef.current = videoId;
  const stopRef = useRef<() => void>(() => {});

  const clearTimers = useCallback(() => {
    if (pollTimer.current !== null) {
      window.clearTimeout(pollTimer.current);
      pollTimer.current = null;
    }
    if (timeoutTimer.current !== null) {
      window.clearTimeout(timeoutTimer.current);
      timeoutTimer.current = null;
    }
  }, []);

  const stop = useCallback(() => {
    active.current = false;
    token.current += 1;
    clearTimers();
    if (activeStop === stopRef.current) activeStop = null;
    setState({ phase: "idle", mediaURL: null });
  }, [clearTimers]);
  stopRef.current = stop;

  const activate = useCallback(() => {
    if (!eligibleRef.current || active.current) return;
    // 停掉前一张正在加载/播放的卡片；即使对方尚未挂起也会被标记为 idle。
    if (activeStop && activeStop !== stopRef.current) activeStop();
    active.current = true;
    activeStop = stopRef.current;
    const mine = ++token.current;
    clearTimers();
    setState({ phase: "loading", mediaURL: null });

    const finishUnavailable = () => {
      if (mine !== token.current) return;
      active.current = false;
      token.current += 1;
      clearTimers();
      if (activeStop === stopRef.current) activeStop = null;
      setState({ phase: "idle", mediaURL: null });
    };

    // 独立于轮询的兜底计时：即使某个请求一直不返回，也按 25 秒回退封面。
    timeoutTimer.current = window.setTimeout(finishUnavailable, PREVIEW_POLL_TIMEOUT_MS);

    const poll = async () => {
      let next: PreviewState;
      try {
        next = await client.ensureVideoPreview(videoIdRef.current);
      } catch {
        finishUnavailable();
        return;
      }
      if (mine !== token.current) return;
      if (next.status === "ready" && next.mediaPath) {
        if (timeoutTimer.current !== null) {
          window.clearTimeout(timeoutTimer.current);
          timeoutTimer.current = null;
        }
        setState({ phase: "ready", mediaURL: videoPreviewURL(next) });
        return;
      }
      if (next.status !== "pending") {
        finishUnavailable();
        return;
      }
      pollTimer.current = window.setTimeout(() => {
        pollTimer.current = null;
        if (mine !== token.current) return;
        void poll();
      }, PREVIEW_POLL_MS);
    };

    void poll();
  }, [clearTimers]);

  // 换片或离开页面：立即放弃当前等待，忽略在途响应。
  useEffect(() => {
    return () => {
      stopRef.current();
    };
  }, [videoId]);

  useEffect(() => {
    if (!eligible) stopRef.current();
  }, [eligible]);

  return { phase: state.phase, mediaURL: state.mediaURL, activate, stop };
}
