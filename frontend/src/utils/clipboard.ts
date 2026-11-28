/**
 * 把一段文字放进系统剪贴板。
 *
 * 桌面壳跑在 Wails 的 webview 里，`navigator.clipboard` 在部分环境不可用（不是 secure
 * context，或 webview 没实现），所以这里退化到 `execCommand("copy")` 的老办法：
 * 菜单里的「复制番号」是个轻动作，失败一次就得不偿失。
 *
 * 路径的复制不走这里——后端有 `copyPath`，它还知道网盘收藏该复制 remotePath 而不是
 * `cloud://` 这种实现细节。
 */
export async function copyText(text: string): Promise<void> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // 权限被拒或 webview 不支持：走下面的兜底。
    }
  }

  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.style.position = "fixed";
  area.style.top = "-1000px";
  area.style.opacity = "0";
  document.body.appendChild(area);
  area.select();
  try {
    if (!document.execCommand("copy")) throw new Error("复制失败");
  } finally {
    area.remove();
  }
}
