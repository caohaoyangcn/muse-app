import { STATUS_AVAILABLE, type Video } from "../types";

/**
 * 悬停 / 长按预览只对本地、在线、未删除的收藏生效。
 *
 * 文件缺失、磁盘未接入、网盘离线与网盘在线视频都不生成预览：后端即使收到请求也会
 * 返回 unavailable，前端提前拦住是为了不显示进度环、不发多余请求。源文件过短或
 * 生成失败由后端判定，界面在收到 unavailable 后静默回退封面。
 */
export function videoPreviewEligible(video: Video): boolean {
  if (video.deletedAt > 0) return false;
  if (video.sourceId > 0) return false;
  if (video.volumeOffline === true) return false;
  if (video.status !== STATUS_AVAILABLE) return false;
  return true;
}
