import { Fragment } from "react";

import type { Video } from "../types";
import { DropdownMenuDivider, DropdownMenuItem } from "../ui/astryx";
import { Icon, type MuseIconName } from "../ui/icon";
import { MenuSurface } from "../ui/menu";

export type MenuAction =
  | "open"
  | "details"
  | "watchLater"
  | "openFolder"
  | "copyCode"
  | "copyPath"
  | "edit"
  | "remove";

interface ContextMenuProps {
  x: number;
  y: number;
  video: Video;
  onAction: (action: MenuAction, video: Video) => void;
  onClose: () => void;
}

const ITEMS: {
  action: MenuAction;
  label: string;
  icon: MuseIconName;
  danger?: boolean;
  dividerBefore?: boolean;
}[] = [
  { action: "open", label: "打开", icon: "play" },
  { action: "details", label: "查看详情…", icon: "star" },
  { action: "watchLater", label: "稍后再看", icon: "clock" },
  { action: "openFolder", label: "打开所在文件夹", icon: "folder", dividerBefore: true },
  { action: "copyCode", label: "复制番号", icon: "hash" },
  { action: "copyPath", label: "复制路径", icon: "link" },
  { action: "edit", label: "编辑信息…", icon: "pencil" },
  { action: "remove", label: "移入回收站", icon: "archive", danger: true },
];

/**
 * Right-click menu for a library card (画布 `收藏库 · 卡片右键菜单`).
 *
 * 顺序按画布：打开 / 查看详情… / 稍后再看 / ─ / 打开所在文件夹 / 复制番号 / 复制路径 / 编辑信息… / ─ / 移入回收站。
 * 「移入回收站」与其它项之间有一条分隔线——它不可逆（源文件虽不动，记录要恢复回来得进回收站），
 * 与上一行只有 1px 的间距不够，误点的代价太大。
 *
 * 网盘收藏没有本地文件夹可定位，两行路径动作改成它真正会做的事（在 OpenList 打开 / 复制网盘路径）。
 * 画布上没画「编辑信息…」——它是现有功能，删掉等于把"在卡片上直接改标题"变成"先开详情再改"，
 * 所以保留，并记在 `changes/library-overlays` 的差异里。
 */
export default function ContextMenu({
  x,
  y,
  video,
  onAction,
  onClose,
}: ContextMenuProps) {
  const remote = video.sourceId > 0;
  const hasCode = (video.javCode ?? "").trim() !== "";

  return (
    <MenuSurface label="收藏操作" onClose={onClose} x={x} y={y}>
      {ITEMS.filter((item) => item.action !== "copyCode" || hasCode).map((item) => (
        <Fragment key={item.action}>
          {item.danger || item.dividerBefore ? <DropdownMenuDivider /> : null}
          <DropdownMenuItem
            className={item.action === "watchLater" ? "text-[var(--accent-text)]" : undefined}
            icon={<Icon className="size-3.5" name={item.icon} />}
            label={
              item.action === "watchLater"
                ? video.watchLaterAt > 0
                  ? "移出稍后再看"
                  : "加入稍后再看"
                : item.action === "openFolder" && remote
                ? "在 OpenList 中打开"
                : item.action === "copyPath" && remote
                  ? "复制网盘路径"
                  : item.label
            }
            onClick={() => onAction(item.action, video)}
            variant={item.danger ? "destructive" : "default"}
          />
        </Fragment>
      ))}
    </MenuSurface>
  );
}
