import { useCallback, useEffect, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";

import { usePreviewRequest, type PreviewPhase } from "./usePreviewRequest";

/** 按住多久后出现进度环。 */
export const PRESS_RING_DELAY_MS = 120;
/** 按住多久触发预览（进度环填满）。 */
export const PRESS_TRIGGER_MS = 400;
/** 手指移动超过这个距离就取消长按（留给页面滚动）。 */
export const PRESS_MOVE_TOLERANCE_PX = 8;
/** 触发后松手，阻止紧随其后的 click 打开详情页。 */
export const PRESS_CLICK_SUPPRESS_MS = 700;

export type LongPressPreview = {
  phase: PreviewPhase;
  mediaURL: string | null;
  /** 120ms 后显示进度环；只在可预览卡片上出现。 */
  ringVisible: boolean;
  /** 卡片 onClick 先问这里：长按触发后的一次 click 需要被吞掉。 */
  consumeClickSuppression: () => boolean;
  onPointerDown: (event: ReactPointerEvent<HTMLElement>) => void;
};

/**
 * 移动端海报卡片的「长按封面预览」。
 *
 * 手势节奏与交互稿一致：按住 120ms 出现进度环，400ms 触发预览；提前松手仍按
 * 轻点打开详情。触发后松手不会停止预览，只吞掉紧随其后的 click；预览保持循环
 * 播放，直到用户跳转到其他页面（卡片卸载）或长按另一张卡片（同一时间只允许
 * 一张卡片在播，新预览会停掉旧预览）。
 *
 * 滑动超过 8px、pointercancel、页面隐藏或窗口失焦只在触发前取消手势，避免误触；
 * 触发后的预览不会因为这些动作停止。
 *
 * 不可预览的卡片（缺失、磁盘未接入、网盘离线/在线、减少动态效果）不显示进度环、
 * 不发请求；但按住超过 400ms 后松手同样不打开详情页，避免误触。
 */
export function useLongPressPreview(
  videoId: number,
  eligible: boolean,
  enabled = true,
): LongPressPreview {
  const canPreview = eligible && enabled;
  const { phase, mediaURL, activate, stop } = usePreviewRequest(videoId, canPreview);
  const [ringVisible, setRingVisible] = useState(false);

  const canPreviewRef = useRef(canPreview);
  canPreviewRef.current = canPreview;
  const activateRef = useRef(activate);
  activateRef.current = activate;
  const stopRef = useRef(stop);
  stopRef.current = stop;
  const ringTimer = useRef<number | null>(null);
  const triggerTimer = useRef<number | null>(null);
  const pressRef = useRef<{
    pointerId: number;
    x: number;
    y: number;
    activated: boolean;
  } | null>(null);
  const suppressClickUntil = useRef(0);
  const cancelActiveRef = useRef<(() => void) | null>(null);

  const clearTimers = useCallback(() => {
    if (ringTimer.current !== null) {
      window.clearTimeout(ringTimer.current);
      ringTimer.current = null;
    }
    if (triggerTimer.current !== null) {
      window.clearTimeout(triggerTimer.current);
      triggerTimer.current = null;
    }
  }, []);

  useEffect(() => {
    return () => {
      cancelActiveRef.current?.();
      cancelActiveRef.current = null;
      clearTimers();
      setRingVisible(false);
    };
  }, [clearTimers]);

  // 卡片在手指按住期间换片：放弃当前手势。
  useEffect(() => {
    return () => {
      cancelActiveRef.current?.();
      cancelActiveRef.current = null;
      clearTimers();
      setRingVisible(false);
    };
  }, [videoId, clearTimers]);

  const onPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => {
      if (event.button !== 0 || event.isPrimary === false) return;
      const target = event.target as Element | null;
      if (target?.closest?.("[data-preview-ignore]")) return;

      // 上一个手势没清干净（理论上不会发生），先取消。
      cancelActiveRef.current?.();
      clearTimers();
      setRingVisible(false);

      const pointerId = event.pointerId;
      const press = {
        pointerId,
        x: event.clientX,
        y: event.clientY,
        activated: false,
      };
      pressRef.current = press;
      const canPreviewNow = canPreviewRef.current;

      const detach = () => {
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", onUp);
        window.removeEventListener("pointercancel", onCancel);
        window.removeEventListener("blur", onBlur);
        document.removeEventListener("visibilitychange", onVisibility);
      };

      const finish = (stopPreview: boolean, suppressClick: boolean) => {
        if (pressRef.current !== press) return;
        pressRef.current = null;
        cancelActiveRef.current = null;
        clearTimers();
        detach();
        setRingVisible(false);
        if (stopPreview && press.activated) stopRef.current();
        if (suppressClick && press.activated) {
          suppressClickUntil.current = Date.now() + PRESS_CLICK_SUPPRESS_MS;
        }
      };

      const onMove = (move: PointerEvent) => {
        if (move.pointerId !== pointerId) return;
        const dx = move.clientX - press.x;
        const dy = move.clientY - press.y;
        // 滑动是滚动/翻页意图：触发前取消且不吞 click；触发后保留预览。
        if (dx * dx + dy * dy > PRESS_MOVE_TOLERANCE_PX * PRESS_MOVE_TOLERANCE_PX) {
          finish(false, false);
        }
      };
      const onUp = (up: PointerEvent) => {
        if (up.pointerId !== pointerId) return;
        // 松手只吞掉 click，不停止已经触发的预览。
        finish(false, true);
      };
      const onCancel = (cancel: PointerEvent) => {
        if (cancel.pointerId !== pointerId) return;
        finish(false, true);
      };
      const onBlur = () => finish(false, true);
      const onVisibility = () => {
        if (document.visibilityState === "hidden") finish(false, true);
      };

      cancelActiveRef.current = () => {
        // 卸载时不要 setState，只清掉监听与在途状态。
        if (pressRef.current === press) {
          pressRef.current = null;
          clearTimers();
          detach();
          stopRef.current();
        }
      };

      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", onUp);
      window.addEventListener("pointercancel", onCancel);
      window.addEventListener("blur", onBlur);
      document.addEventListener("visibilitychange", onVisibility);

      if (canPreviewNow) {
        ringTimer.current = window.setTimeout(() => {
          ringTimer.current = null;
          if (pressRef.current === press) setRingVisible(true);
        }, PRESS_RING_DELAY_MS);
      }

      triggerTimer.current = window.setTimeout(() => {
        triggerTimer.current = null;
        if (pressRef.current !== press) return;
        press.activated = true;
        setRingVisible(false);
        if (canPreviewNow) activateRef.current();
      }, PRESS_TRIGGER_MS);
    },
    [clearTimers],
  );

  const consumeClickSuppression = useCallback(() => {
    if (Date.now() >= suppressClickUntil.current) return false;
    suppressClickUntil.current = 0;
    return true;
  }, []);

  return { phase, mediaURL, ringVisible, consumeClickSuppression, onPointerDown };
}
