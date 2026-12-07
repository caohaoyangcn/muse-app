import { useCallback, useEffect, useMemo, useRef, useState } from "react";

/**
 * 收藏库的「抽一部」。
 *
 * 抽取池就是调用方已经筛好的列表：搜索、标签、演员、磁盘都在这里之前生效，
 * 这个 hook 只负责「随机、本轮不重复、抽完重开」。池的身份证是排序无关的 id
 * 集合——只改排序不会清空本轮，换搜索或换筛选才会。
 *
 * 关闭弹层（`close`）不重置本轮：用户可能只是出去看一眼，再点「抽一部」时
 * 应该接着上次的进度，而不是从同一池里重新开始。
 */
function poolSignature(pool: ReadonlyArray<{ id: number }>): string {
  return pool
    .map((item) => item.id)
    .sort((a, b) => a - b)
    .join(",");
}

export function useRandomPick<T extends { id: number }>(pool: readonly T[]) {
  const signature = useMemo(() => poolSignature(pool), [pool]);
  const [current, setCurrent] = useState<T | null>(null);
  const [drawnIds, setDrawnIds] = useState<ReadonlySet<number>>(() => new Set());
  const poolRef = useRef(pool);
  const signatureRef = useRef(signature);
  const drawnRef = useRef<Set<number>>(new Set());

  poolRef.current = pool;

  const resetRound = useCallback(() => {
    drawnRef.current = new Set();
    setDrawnIds(new Set());
  }, []);

  // 池变了就作废本轮。排序只改变 pool 的顺序，signature 不变，因此不会触发。
  useEffect(() => {
    if (signatureRef.current === signature) return;
    signatureRef.current = signature;
    resetRound();
    setCurrent(null);
  }, [signature, resetRound]);

  const draw = useCallback(() => {
    const list = poolRef.current;
    if (list.length === 0) {
      setCurrent(null);
      return null;
    }

    // 池在本轮 draw 之前刚变、effect 还没跑完时，也从新的一轮开始。
    const nextSignature = poolSignature(list);
    if (signatureRef.current !== nextSignature) {
      signatureRef.current = nextSignature;
      resetRound();
    }

    const remaining = list.filter((item) => !drawnRef.current.has(item.id));
    let available: readonly T[] = remaining;
    if (remaining.length === 0) {
      resetRound();
      available = list;
    }

    const pick = available[Math.floor(Math.random() * available.length)];
    drawnRef.current.add(pick.id);
    setDrawnIds(new Set(drawnRef.current));
    setCurrent(pick);
    return pick;
  }, [resetRound]);

  const close = useCallback(() => setCurrent(null), []);

  return {
    current,
    draw,
    drawNext: draw,
    close,
    remaining: Math.max(0, pool.length - drawnIds.size),
  };
}
