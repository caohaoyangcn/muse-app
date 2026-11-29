import { ChevronLeft, ChevronRight } from "lucide-react";

import { Button } from "../ui/button";
import { IconButton } from "../ui/astryx";
import ServerBar from "./ServerBar";

/**
 * 顶栏（画布：`01 · 收藏库 · 桌面 1440×900` 的顶栏，56 高）。
 *
 * 五件事，从左到右：品牌、历史前进/后退、添加视频、留白、右侧的局域网访问
 * / 帮助 / 设置。搜索不在顶栏——它过滤的是当前列表，留在工具栏里（见
 * `library-redesign` 决策 8）。
 *
 * 品牌用 26 的方块字标而不是整张 logo 图：logo 图在 56 高的顶栏里要么缩到看不清，
 * 要么把顶栏撑高；方块字标与侧栏、抽屉、引导浮层里的一致。
 */
export default function TopBar({
  canGoBack,
  canGoForward,
  onBack,
  onForward,
  onAddVideo,
  onOpenHelp,
  onOpenSettings,
}: {
  canGoBack: boolean;
  canGoForward: boolean;
  onBack: () => void;
  onForward: () => void;
  onAddVideo: () => void;
  onOpenHelp: () => void;
  onOpenSettings: () => void;
}) {
  return (
    <header className="flex h-14 shrink-0 items-center gap-3 border-b border-[var(--border)] bg-[var(--panel)] px-5">
      <div className="flex items-center gap-2.5">
        <span
          aria-hidden="true"
          className="grid size-[26px] place-items-center rounded-[8px] bg-[var(--accent)] text-[13px] font-bold leading-none text-white"
        >
          M
        </span>
        <h1 className="m-0 whitespace-nowrap text-[16px] font-semibold leading-[26px]">Muse Video</h1>
      </div>

      <div className="flex items-center gap-0.5">
        <IconButton
          className="size-8 rounded-md"
          isDisabled={!canGoBack}
          icon={<ChevronLeft className="size-4" />}
          label="后退"
          onClick={onBack}
          size="md"
          tooltip="后退 (Alt+←)"
          variant="ghost"
        />
        <IconButton
          className="size-8 rounded-md"
          isDisabled={!canGoForward}
          icon={<ChevronRight className="size-4" />}
          label="前进"
          onClick={onForward}
          size="md"
          tooltip="前进 (Alt+→)"
          variant="ghost"
        />
      </div>

      <Button
        data-tour="add-video"
        className="h-8 gap-1.5 px-3 text-[13px]"
        onClick={onAddVideo}
        variant="primary"
      >
        + 添加视频
      </Button>

      <div className="flex-1" />

      <div className="flex items-center gap-1.5">
        <ServerBar />
        {/* 帮助进「新手引导」页：重播与快捷键都在那里，不再单独开一个浮层。 */}
        <Button
          aria-label="打开帮助与新手引导"
          className="size-8 rounded-md px-0 text-[13px] text-[var(--muted)]"
          onClick={onOpenHelp}
          title="帮助与新手引导"
          variant="ghost"
        >
          ?
        </Button>
        <Button
          aria-label="打开设置"
          className="size-8 rounded-md px-0 text-[var(--muted)]"
          data-tour="settings-open"
          onClick={onOpenSettings}
          title="设置"
          variant="ghost"
        >
          ⚙
        </Button>
      </div>
    </header>
  );
}
