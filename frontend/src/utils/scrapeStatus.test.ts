import { describe, expect, it } from "vitest";

import {
  scrapeErrorHint,
  scrapeErrorLabel,
  scrapeStatusLabel,
  scrapeStatusTone,
} from "./scrapeStatus";

describe("刮削状态的中文说法", () => {
  it("没有状态时说的是未开始，不是空白", () => {
    expect(scrapeStatusLabel(undefined)).toBe("未开始");
    expect(scrapeStatusLabel("")).toBe("未开始");
  });

  it("移动端不再把原始值打给用户", () => {
    expect(scrapeStatusLabel("succeeded")).toBe("已成功");
    expect(scrapeStatusLabel("running")).toBe("刮削中");
  });

  it("后端新增状态时原样返回，界面看得见", () => {
    expect(scrapeStatusLabel("rechecking")).toBe("rechecking");
  });

  it("状态点的颜色跟着状态走", () => {
    expect(scrapeStatusTone("succeeded")).toBe("success");
    expect(scrapeStatusTone("retryable")).toBe("warning");
    expect(scrapeStatusTone("not_found")).toBe("danger");
    expect(scrapeStatusTone("running")).toBe("neutral");
  });

  it("未开始是黄色（提醒还没刮过），不是灰色的进行中", () => {
    expect(scrapeStatusTone(undefined)).toBe("warning");
  });

  it("两端的失败码并集都能说出短名字与下一步", () => {
    // 桌面原来缺 video_missing，移动原来缺句子；现在两边都拿得到。
    expect(scrapeErrorLabel("video_missing")).toBe("文件缺失");
    expect(scrapeErrorHint("video_missing")).toContain("重新定位");
    expect(scrapeErrorLabel("provider_auth")).toBe("数据源鉴权失败");
    expect(scrapeErrorHint("rate_limited")).toContain("自动重试");
  });

  it("未知失败码不说假话：返回 null，调用方退回后端原文", () => {
    expect(scrapeErrorLabel("brand_new")).toBeNull();
    expect(scrapeErrorHint("brand_new")).toBeNull();
    expect(scrapeErrorLabel(undefined)).toBeNull();
  });
});
