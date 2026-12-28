/**
 * 刮削状态的唯一一份中文说法。
 *
 * 同一串后端枚举值会在三处出现：任务页的每一行、详情页的刮削状态栏、移动端的状态行。
 * 之前它们各抄一份（任务页 `DETAIL_LABELS`、详情页 `statusLabels`），于是移动端少两组、
 * 还把原始值 `状态：done` 直接打给用户看——「错了不会报错，只是界面悄悄不对」的典型。
 *
 * 这里只管**展示**：`tone` 决定状态点的颜色（成功绿 / 待重试黄 / 失败红 / 进行中灰），
 * 文案与错误原因是给人看的中文。后端新增状态时，未知值原样返回，界面上立刻看得见。
 */

export type ScrapeTone = "success" | "warning" | "danger" | "neutral";

/** 单条任务/详情记录的真实状态。比任务页的分组细：同一「进行中」里还分排队、刮削、等重试。 */
const STATUS: Record<string, { label: string; tone: ScrapeTone }> = {
  queued: { label: "排队中", tone: "neutral" },
  running: { label: "刮削中", tone: "neutral" },
  retryable: { label: "等待重试", tone: "warning" },
  succeeded: { label: "已成功", tone: "success" },
  no_code: { label: "未识别到番号", tone: "warning" },
  not_found: { label: "未找到作品", tone: "danger" },
  blocked: { label: "请求被阻止", tone: "danger" },
  disabled: { label: "已跳过", tone: "neutral" },
};

/** 状态的中文名；空值给「未开始」，未知值原样返回，方便发现后端新增了状态。 */
export function scrapeStatusLabel(status?: string | null): string {
  if (!status) return "未开始";
  return STATUS[status]?.label ?? status;
}

/** 状态点的颜色语义。空值当「未开始」（黄），未知值当进行中（灰）。 */
export function scrapeStatusTone(status?: string | null): ScrapeTone {
  if (!status) return "warning";
  return STATUS[status]?.tone ?? "neutral";
}

/**
 * 失败原因码 → 一句「为什么 / 接下来怎么办」。
 *
 * 只给用户做判断，不复述后端：`lastError` 里的原始信息（例如 `javdb 404`）仍然显示在
 * 这行下面，两者不冲突。码表取桌面与移动两份的并集——移动端原来多了 HTTP/封面/数据库
 * 几个码，桌面端原来少了 `video_missing`。
 */
const ERROR_HINTS: Record<string, { label: string; hint: string }> = {
  no_code: { label: "未识别到番号", hint: "文件名里没有识别到番号，可以改成手动番号再刮。" },
  not_found: { label: "未找到作品", hint: "数据源里没有这部作品，换一个数据源或手动填番号。" },
  provider_auth: { label: "数据源鉴权失败", hint: "数据源要求验证或鉴权，可在「设置 → 刮削与连通」测试站点并重试。" },
  blocked: { label: "请求被拦截", hint: "数据源拒绝了请求，可在「设置 → 刮削与连通」测试站点，或稍后重试。" },
  rate_limited: { label: "请求过于频繁", hint: "数据源限流了，稍后会自动重试。" },
  network: { label: "网络错误", hint: "网络请求失败，稍后会自动重试。" },
  parse: { label: "解析失败", hint: "数据源返回的内容无法解析，可能是站点改版。" },
  http: { label: "数据源异常", hint: "数据源返回了异常状态码，稍后会自动重试。" },
  cover_download: { label: "封面下载失败", hint: "元数据已经拿到，只是封面图没下载下来，可以重新刮削。" },
  provider_unavailable: { label: "数据源不可用", hint: "当前数据源连不上，换一个数据源或稍后重试。" },
  video_missing: { label: "文件缺失", hint: "源文件已经不在原来的位置，重新定位后再刮。" },
  database: { label: "数据库错误", hint: "本地数据库写入失败，重启应用后重试。" },
};

/** 失败原因码的短名字；未知码返回 null（调用方退回原始 `lastError`）。 */
export function scrapeErrorLabel(code?: string | null): string | null {
  if (!code) return null;
  return ERROR_HINTS[code]?.label ?? null;
}

/** 失败原因码对应的「怎么办」；未知码返回 null。 */
export function scrapeErrorHint(code?: string | null): string | null {
  if (!code) return null;
  return ERROR_HINTS[code]?.hint ?? null;
}
