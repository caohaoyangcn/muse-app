import { useCallback, useEffect, useRef } from "react";

import { usePreviewRequest, type PreviewPhase } from "../hooks/usePreviewRequest";

/** 鼠标在卡片上停留多久才请求预览：够短不迟钝，够长不会扫过就播。 */
export const HOVER_INTENT_MS = 250;

export type HoverPreview = {
  phase: PreviewPhase;
  mediaURL: string | null;
  onMouseEnter: () => void;
  onMouseLeave: () => void;
};

/**
 * 桌面端收藏库卡片的悬停意图。
 *
 * 只在 `enabled`（设置开启且系统未要求减少动态效果）且卡片可用时启动：
 * 进入卡片开始 250ms 计时，期间离开就取消；到点才交给 usePreviewRequest 请求。
 * 离开立即停止播放并回到封面，但后端生成会继续完成，下次悬停直接命中缓存。
 * 键盘聚焦不触发自动播放，仍保留现有的 ▶ 与元信息浮层。
 */
export function useHoverPreview(
  videoId: number,
  eligible: boolean,
  enabled: boolean,
): HoverPreview {
  const canPreview = eligible && enabled;
  const { phase, mediaURL, activate, stop } = usePreviewRequest(videoId, canPreview);
  const timer = useRef<number | null>(null);
  const hovering = useRef(false);

  const clearTimer = useCallback(() => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current);
      timer.current = null;
    }
  }, []);

  useEffect(() => {
    if (!canPreview) {
      hovering.current = false;
      clearTimer();
      stop();
    }
  }, [canPreview, clearTimer, stop]);

  useEffect(() => {
    return () => {
      hovering.current = false;
      clearTimer();
    };
  }, [clearTimer]);

  const onMouseEnter = useCallback(() => {
    if (!canPreview || hovering.current) return;
    hovering.current = true;
    clearTimer();
    timer.current = window.setTimeout(() => {
      timer.current = null;
      if (!hovering.current) return;
      activate();
    }, HOVER_INTENT_MS);
  }, [activate, canPreview, clearTimer]);

  const onMouseLeave = useCallback(() => {
    hovering.current = false;
    clearTimer();
    stop();
  }, [clearTimer, stop]);

  return { phase, mediaURL, onMouseEnter, onMouseLeave };
}
