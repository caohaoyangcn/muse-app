/**
 * The five embedded ASS looks approved in
 * docs/design/changes/bilingual-subtitle-styles/interaction.html.
 *
 * Keep this list in sync with backend/subtitle/render.go: the IDs are persisted
 * in the subtitle config (`style`) and validated by the backend. The preview
 * values below approximate the ASS styles in the settings picker only; actual
 * player rendering always comes from the generated .ass file.
 */
export type SubtitleStyleID = "classic" | "plate" | "warm" | "pop" | "soft";

export type SubtitleStylePreview = {
  zhColor: string;
  jaColor: string;
  zhWeight: number;
  jaWeight: number;
  zhStroke: string;
  jaStroke: string;
  strokeColor: string;
  zhShadow: string;
  jaShadow: string;
  jaTracking: string;
  /** Dark plate behind both lines; only the plate variant uses it. */
  plateBackground?: string;
};

export type SubtitleStyleOption = {
  id: SubtitleStyleID;
  name: string;
  hint: string;
  description: string;
  zhSize: number;
  jaSize: number;
  preview: SubtitleStylePreview;
};

export const SUBTITLE_STYLE_FONT =
  '"Microsoft YaHei", "PingFang SC", "Noto Sans SC", "Hiragino Sans GB", sans-serif';

export const SUBTITLE_STYLE_SAMPLE = {
  zh: "我有点紧张……",
  ja: "ちょっと緊張してる……",
} as const;

export const SUBTITLE_STYLES: readonly SubtitleStyleOption[] = [
  {
    id: "classic",
    name: "经典影院",
    hint: "白字黑边 + 柔和阴影，最稳的默认观感",
    description: "粗体中文配黑描边，日文略小、浅灰白，任何片子都不出错。",
    zhSize: 58,
    jaSize: 34,
    preview: {
      zhColor: "#ffffff",
      jaColor: "#ececec",
      zhWeight: 700,
      jaWeight: 500,
      zhStroke: ".092em",
      jaStroke: ".062em",
      strokeColor: "rgba(0, 0, 0, 0.88)",
      zhShadow: ".034em .052em .09em rgba(0, 0, 0, 0.6)",
      jaShadow: ".028em .045em .07em rgba(0, 0, 0, 0.55)",
      jaTracking: ".015em",
    },
  },
  {
    id: "plate",
    name: "半透明底衬",
    hint: "无描边，深色底条托住两行字",
    description: "中文白字、日文灰白，整块落在半透明黑底条上，亮场花背景也干净。",
    zhSize: 56,
    jaSize: 33,
    preview: {
      zhColor: "#ffffff",
      jaColor: "#d9dce3",
      zhWeight: 600,
      jaWeight: 400,
      zhStroke: "0em",
      jaStroke: "0em",
      strokeColor: "transparent",
      zhShadow: "none",
      jaShadow: "none",
      jaTracking: ".02em",
      plateBackground: "rgba(8, 11, 18, 0.62)",
    },
  },
  {
    id: "warm",
    name: "暖金典雅",
    hint: "暖白中文 + 淡金日文，柔和电影感",
    description: "降低描边、加一点暖色与字距，气质更安静，适合剧情向内容。",
    zhSize: 58,
    jaSize: 34,
    preview: {
      zhColor: "#fff8ec",
      jaColor: "#e8c98e",
      zhWeight: 600,
      jaWeight: 500,
      zhStroke: ".064em",
      jaStroke: ".05em",
      strokeColor: "rgba(18, 12, 6, 0.82)",
      zhShadow: ".03em .06em .16em rgba(0, 0, 0, 0.55)",
      jaShadow: ".02em .04em .1em rgba(0, 0, 0, 0.45)",
      jaTracking: ".08em",
    },
  },
  {
    id: "pop",
    name: "高对比综艺",
    hint: "白字粗黑边 + 亮黄日文，最抓眼",
    description: "字最大、描边最厚，日文用亮黄强调；适合画面很花、想一眼读清。",
    zhSize: 62,
    jaSize: 38,
    preview: {
      zhColor: "#ffffff",
      jaColor: "#ffe066",
      zhWeight: 800,
      jaWeight: 700,
      zhStroke: ".12em",
      jaStroke: ".086em",
      strokeColor: "#000000",
      zhShadow: ".03em .075em 0 rgba(0, 0, 0, 0.85)",
      jaShadow: ".02em .05em 0 rgba(0, 0, 0, 0.85)",
      jaTracking: ".02em",
    },
  },
  {
    id: "soft",
    name: "极简柔影",
    hint: "无描边，只靠柔和投影浮在画面上",
    description: "更贴近电影字幕的克制感；在极亮背景上可读性略弱，是它的取舍。",
    zhSize: 58,
    jaSize: 34,
    preview: {
      zhColor: "#ffffff",
      jaColor: "#d4d7de",
      zhWeight: 600,
      jaWeight: 400,
      zhStroke: "0em",
      jaStroke: "0em",
      strokeColor: "transparent",
      zhShadow: ".045em .07em .22em rgba(0, 0, 0, 0.9), 0 0 .38em rgba(0, 0, 0, 0.55)",
      jaShadow: ".035em .055em .18em rgba(0, 0, 0, 0.9), 0 0 .3em rgba(0, 0, 0, 0.5)",
      jaTracking: ".04em",
    },
  },
];

export function subtitleStyleOption(id: string | undefined): SubtitleStyleOption {
  return SUBTITLE_STYLES.find((style) => style.id === id) ?? SUBTITLE_STYLES[2];
}
