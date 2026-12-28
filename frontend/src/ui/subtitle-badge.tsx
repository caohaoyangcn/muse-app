import { cn } from "../lib/utils";
import { Badge, compactBadgeClass } from "./astryx";

/**
 * The Chinese subtitle badge shared by desktop and mobile cards.
 *
 * Only the Simplified Chinese track matters to the reader: a finished record
 * with HasZh shows 「中文字幕」 next to a small Chinese flag; Japanese-only
 * results stay quiet. The flag is an inline SVG because Windows does not
 * render colour flag emoji.
 */
function ChinaFlagIcon() {
  return (
    <svg
      aria-hidden="true"
      className="h-[9px] w-[13.5px] shrink-0 rounded-[1.5px]"
      viewBox="0 0 30 20"
      xmlns="http://www.w3.org/2000/svg"
    >
      <rect fill="#DE2910" height="20" width="30" />
      <path
        d="M5 2.2l1.05 2.15 2.37.34-1.71 1.67.4 2.36L5 7.6 2.89 8.72l.4-2.36L1.58 4.69l2.37-.34z"
        fill="#FFDE00"
      />
      <circle cx="10.2" cy="2.2" fill="#FFDE00" r="0.9" />
      <circle cx="12.1" cy="4.2" fill="#FFDE00" r="0.9" />
      <circle cx="12.1" cy="6.8" fill="#FFDE00" r="0.9" />
      <circle cx="10.2" cy="8.8" fill="#FFDE00" r="0.9" />
    </svg>
  );
}

export function SubtitleBadge({
  hasZh,
  compact = true,
  className,
}: {
  hasZh: boolean;
  compact?: boolean;
  className?: string;
}) {
  if (!hasZh) return null;
  return (
    <span className={cn("inline-flex shrink-0", className)} title="已生成简体中文字幕">
      <Badge
        className={compact ? compactBadgeClass : undefined}
        icon={<ChinaFlagIcon />}
        label="中文字幕"
        variant="teal"
      />
    </span>
  );
}
