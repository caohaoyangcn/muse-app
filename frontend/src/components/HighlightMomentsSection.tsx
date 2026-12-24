import { useState } from "react";

import { deleteVideoHighlight, retryVideoHighlight } from "../services/desktop";
import { invalidate } from "../services/live";
import type { Highlight, Video } from "../types";
import { highlightURL } from "../utils/format";
import { highlightLabel, isHighlightPending, isHighlightRange, isHighlightReady, isHighlightVideo } from "../utils/highlightTime";
import { useVideoHighlights } from "../views/highlights/useVideoHighlights";
import { Banner, ClickableCard, MoreMenu, Spinner } from "../ui/astryx";
import type { DropdownMenuOption } from "../ui/astryx";
import { Button } from "../ui/button";
import { LoopingClip } from "../ui/clip";
import { Dialog, DialogCloseButton, DialogContent } from "../ui/dialog";
import ConfirmDialog from "./ConfirmDialog";
import HighlightMomentDialog from "./HighlightMomentDialog";

/** 生成中的占位文案：时间段是视频，时刻是单帧截图。 */
function pendingLabel(h: Highlight): string {
  if (h.status === "queued") return "排队中";
  return h.kind === "range" ? "正在生成视频…" : "正在截取…";
}

/** 一张卡片的第二行：这条时刻现在算什么状态。 */
function cardHint(h: Highlight): string {
  if (isHighlightPending(h)) return pendingLabel(h);
  if (h.status === "failed") return h.error ? `生成失败 · ${h.error}` : "生成失败";
  return isHighlightRange(h) ? "1–20 秒循环 · 已生成" : "截图 · 已生成";
}

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/**
 * 详情页的「精彩时刻」：生成的截图与循环视频。
 *
 * 取数与状态在 `useVideoHighlights` 里（手机端共用），这里只负责桌面端的展示与
 * 写入口：新增、重试、删除都只有桌面能做（移动端是只读的局域网页面）。
 *
 * 版面按交互稿：一条 hero 式的横排——每张卡片是「缩略图 + 时刻 + 状态」的一行，
 * 而不是原来一整面 16:9 大卡。删除与重试收进卡片的 `⋯`：危险动作不该常驻在每一张
 * 图上（评审记的「删除无确认」已经由确认对话框兜住，这里再把入口收一层）。
 *
 * 桌面不轮询：`video:highlight:updated` 已经接进失效列表，生成完成会自动重读这
 * 一栏。读失败时用一个可重试的 Banner，而不是让整段消失——这里不像「类似影片」
 * 那样只是附属信息，用户可能正等着它。
 */
export default function HighlightMomentsSection({ video }: { video: Video }) {
  const { items, loading, error, reload } = useVideoHighlights(video.id);
  const [addOpen, setAddOpen] = useState(false);
  const [preview, setPreview] = useState<Highlight | null>(null);
  const [pendingDelete, setPendingDelete] = useState<Highlight | null>(null);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  // 源文件读不到时仍然展示已生成的图片（它们是本地文件），只是不能再新增。
  // 文案与后端 worker 拒绝时给出的理由一致，用户不会在两个地方读到两种说法。
  const sourceUnavailableReason =
    video.volumeOffline
      ? "磁盘未接入，无法生成精彩时刻"
      : video.sourceOffline
        ? "网盘离线，无法生成精彩时刻"
        : video.status === "missing"
          ? "源文件缺失，无法生成精彩时刻"
          : undefined;

  const remove = async () => {
    if (!pendingDelete) return;
    const target = pendingDelete;
    setPendingDelete(null);
    setActionError(null);
    setBusyId(target.id);
    try {
      await deleteVideoHighlight(video.id, target.id);
      invalidate();
    } catch (e) {
      setActionError(errorText(e));
    } finally {
      setBusyId(null);
    }
  };

  const retry = async (h: Highlight) => {
    setActionError(null);
    setBusyId(h.id);
    try {
      await retryVideoHighlight(video.id, h.id);
      invalidate();
    } catch (e) {
      setActionError(errorText(e));
    } finally {
      setBusyId(null);
    }
  };

  /** 每张卡片的 `⋯`：查看/重试/删除，危险项用 destructive 变体。 */
  const menuItems = (h: Highlight): DropdownMenuOption[] => {
    const rows: DropdownMenuOption[] = [];
    if (isHighlightReady(h)) {
      rows.push({ label: isHighlightRange(h) ? "播放片段" : "查看截图", onClick: () => setPreview(h) });
    }
    if (h.status === "failed") {
      rows.push({ label: "重试生成", onClick: () => void retry(h), isDisabled: busyId === h.id });
    }
    rows.push({ type: "divider" });
    rows.push({
      label: "删除",
      variant: "destructive",
      onClick: () => setPendingDelete(h),
      isDisabled: busyId === h.id,
    });
    return rows;
  };

  return (
    <section className="flex min-w-0 flex-col gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold">精彩时刻</h3>
        <span className="text-[11px] text-[var(--faint)]">
          {items.length > 0
            ? `${items.length} 条 · 截图与 1–20 秒循环视频`
            : "记录一个时刻生成截图，或记录 1–20 秒生成循环视频"}
        </span>
        <div className="ml-auto">
          <Button
            disabled={sourceUnavailableReason !== undefined}
            onClick={() => setAddOpen(true)}
            size="sm"
            title={sourceUnavailableReason ?? "新增精彩时刻"}
          >
            + 新增精彩时刻
          </Button>
        </div>
      </div>

      {sourceUnavailableReason && (
        <p className="text-[11px] text-[var(--muted)]">{sourceUnavailableReason}</p>
      )}

      {error ? (
        <Banner
          endContent={
            <Button onClick={reload} size="sm">
              重试
            </Button>
          }
          status="error"
          title={error}
        />
      ) : null}

      {actionError ? <Banner status="error" title={actionError} /> : null}

      {loading && items.length === 0 ? (
        <div className="flex min-h-[72px] items-center justify-center">
          <Spinner label="正在读取精彩时刻…" />
        </div>
      ) : items.length === 0 ? (
        error ? null : <p className="text-sm text-[var(--muted)]">还没有精彩时刻</p>
      ) : (
        <div className="flex min-w-0 max-w-full gap-2.5 overflow-x-auto pb-1">
          {items.map((h) => (
            <div
              className="flex w-[320px] shrink-0 items-center gap-2.5 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-2"
              key={h.id}
            >
              <div className="h-16 w-28 shrink-0 overflow-hidden rounded-[6px] bg-[var(--media)]">
                {isHighlightReady(h) ? (
                  <ClickableCard
                    className="block size-full"
                    label={`查看 ${highlightLabel(h)}`}
                    onClick={() => setPreview(h)}
                    padding={0}
                  >
                    {isHighlightVideo(h) ? (
                      <LoopingClip
                        aspect={null}
                        className="size-full"
                        fit="cover"
                        label={highlightLabel(h)}
                        src={highlightURL(h)}
                      />
                    ) : (
                      <img
                        alt={highlightLabel(h)}
                        className="block size-full object-cover"
                        loading="lazy"
                        src={highlightURL(h)}
                      />
                    )}
                  </ClickableCard>
                ) : (
                  <div className="flex size-full items-center justify-center px-1 text-center">
                    {h.status === "failed" ? (
                      <span className="text-[11px] text-[var(--danger)]">生成失败</span>
                    ) : (
                      <Spinner label={pendingLabel(h)} size="sm" />
                    )}
                  </div>
                )}
              </div>

              <div className="min-w-0 flex-1">
                <p className="truncate text-xs font-semibold" title={highlightLabel(h)}>
                  {highlightLabel(h)}
                </p>
                <p
                  className={`truncate text-[11px] ${h.status === "failed" ? "text-[var(--danger)]" : "text-[var(--faint)]"}`}
                  title={cardHint(h)}
                >
                  {cardHint(h)}
                </p>
              </div>

              <MoreMenu
                items={menuItems(h)}
                label={`${highlightLabel(h)} 的更多操作`}
                size="sm"
              />
            </div>
          ))}
        </div>
      )}

      <HighlightMomentDialog
        durationMs={video.durationMs}
        onClose={() => setAddOpen(false)}
        open={addOpen}
        sourceUnavailableReason={sourceUnavailableReason}
        videoId={video.id}
      />

      <Dialog
        label={preview ? highlightLabel(preview) : "精彩时刻"}
        onOpenChange={(next) => !next && setPreview(null)}
        open={preview !== null}
        width="min(1000px, calc(100vw - 48px))"
      >
        <DialogContent className="p-4">
          <DialogCloseButton />
          <div className="flex max-h-[calc(100vh-96px)] min-h-[240px] items-center justify-center overflow-auto rounded-[var(--radius)] bg-black/30 p-2">
            {preview &&
              (isHighlightVideo(preview) ? (
                <LoopingClip
                  aspect={null}
                  className="h-[min(70vh,calc(100vh-160px))] rounded-[var(--radius)]"
                  fit="contain"
                  label={highlightLabel(preview)}
                  src={highlightURL(preview)}
                />
              ) : (
                <img
                  alt={highlightLabel(preview)}
                  className="max-h-[calc(100vh-128px)] max-w-full object-contain"
                  src={highlightURL(preview)}
                />
              ))}
          </div>
        </DialogContent>
      </Dialog>

      {pendingDelete && (
        <ConfirmDialog
          cancelLabel="取消"
          confirmLabel="删除"
          danger
          message={`${highlightLabel(pendingDelete)}：${
            isHighlightPending(pendingDelete)
              ? "删除会取消这次生成，"
              : "只删除这条生成的截图/视频记录与文件，"
          }源视频不受影响。`}
          onCancel={() => setPendingDelete(null)}
          onConfirm={() => void remove()}
          title="删除精彩时刻"
        />
      )}
    </section>
  );
}
