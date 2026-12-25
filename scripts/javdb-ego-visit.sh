#!/usr/bin/env bash
# Randomly visit JavDB detail pages for favorites without collected comments,
# using the ego browser profile that has the Muse extension and JavDB login.
# Requires Muse to be running (the opened page posts to /api/extension/javdb/visit).
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
db=""
profile="Profile 1"
count=1
delay_min=40
delay_max=180
session_min=1
session_max=5
rest_min=1800
rest_max=9000
active_start=9
active_end=23.5
search_dwell_min=1200
search_dwell_max=4500
detail_dwell_min=2500
detail_dwell_max=8000
max_wait=60
stop_file=""
log_file=""
dry_run=0

usage() {
  cat <<'EOF'
用法: scripts/javdb-ego-visit.sh [选项]

按浏览会话随机构造 JavDB 详情页访问，让已加载到 ego 浏览器的 Muse 扩展自动采集评论。
每次会话连续浏览 1–5 部，会话内间隔较短，会话之间休息较久，夜间默认休眠。
默认访问 1 部影片；设为 --count 0 表示持续访问，直到登录失效、验证拦截或停止文件出现。

选项:
  --db <路径>            Muse app.db 路径（默认依次读取 MUSE_DB、MUSE_DATA_DIR、
                         build/bin/muse.config.json、系统默认数据目录）
  --profile <id>         ego 浏览器 profile id（默认 Profile 1）
  --count <N>            访问数量；0 表示无限循环（默认 1）
  --delay-min <秒>       同一会话内两次访问间随机等待的最小秒数（默认 40）
  --delay-max <秒>       同一会话内两次访问间随机等待的最大秒数（默认 180）
  --session-min <部>     每次浏览会话的最少访问部数（默认 1）
  --session-max <部>     每次浏览会话的最多访问部数（默认 5）
  --rest-min <秒>        两个会话之间随机休息的最小秒数（默认 1800）
  --rest-max <秒>        两个会话之间随机休息的最大秒数（默认 9000）
  --active-start <小时>  活跃时段开始（默认 9）
  --active-end <小时>    活跃时段结束（默认 23.5）
  --search-dwell-min <毫秒>  搜索页点击前随机停留的最小毫秒数（默认 1200）
  --search-dwell-max <毫秒>  搜索页点击前随机停留的最大毫秒数（默认 4500）
  --detail-dwell-min <毫秒>  详情页采集后随机停留的最小毫秒数（默认 2500）
  --detail-dwell-max <毫秒>  详情页采集后随机停留的最大毫秒数（默认 8000）
  --max-wait <秒>        打开详情页后等待 Muse 写入快照的最长秒数（默认 60）
  --stop-file <路径>     该文件存在时在下一个检查点停止脚本（默认不启用）
  --log-file <路径>      实时追加进度日志（含下次激活时间；默认只输出到 stdout）
  --dry-run              只随机选出下一部候选，不打开浏览器
  -h, --help             显示本帮助

示例:
  scripts/javdb-ego-visit.sh --dry-run
  scripts/javdb-ego-visit.sh --count 1
  scripts/javdb-ego-visit.sh --count 0 --stop-file D:/MuseData/logs/javdb-ego-visit.stop
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --db) db=${2:?--db 需要路径}; shift 2 ;;
    --profile) profile=${2:?--profile 需要 id}; shift 2 ;;
    --count) count=${2:?--count 需要数字}; shift 2 ;;
    --delay-min) delay_min=${2:?--delay-min 需要秒数}; shift 2 ;;
    --delay-max) delay_max=${2:?--delay-max 需要秒数}; shift 2 ;;
    --session-min) session_min=${2:?--session-min 需要数字}; shift 2 ;;
    --session-max) session_max=${2:?--session-max 需要数字}; shift 2 ;;
    --rest-min) rest_min=${2:?--rest-min 需要秒数}; shift 2 ;;
    --rest-max) rest_max=${2:?--rest-max 需要秒数}; shift 2 ;;
    --active-start) active_start=${2:?--active-start 需要小时数}; shift 2 ;;
    --active-end) active_end=${2:?--active-end 需要小时数}; shift 2 ;;
    --search-dwell-min) search_dwell_min=${2:?--search-dwell-min 需要毫秒数}; shift 2 ;;
    --search-dwell-max) search_dwell_max=${2:?--search-dwell-max 需要毫秒数}; shift 2 ;;
    --detail-dwell-min) detail_dwell_min=${2:?--detail-dwell-min 需要毫秒数}; shift 2 ;;
    --detail-dwell-max) detail_dwell_max=${2:?--detail-dwell-max 需要毫秒数}; shift 2 ;;
    --max-wait) max_wait=${2:?--max-wait 需要秒数}; shift 2 ;;
    --stop-file) stop_file=${2:?--stop-file 需要路径}; shift 2 ;;
    --log-file) log_file=${2:?--log-file 需要路径}; shift 2 ;;
    --dry-run) dry_run=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "未知参数: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if ! command -v node >/dev/null 2>&1; then
  echo "需要 Node.js 来解析配置与生成脚本" >&2
  exit 1
fi
if ! command -v ego-browser >/dev/null 2>&1; then
  echo "找不到 ego-browser；请先安装 ego lite 并确认 ego-browser 在 PATH 中" >&2
  exit 1
fi

if [[ -z "$db" ]]; then
  if [[ -n "${MUSE_DB:-}" ]]; then
    db=$MUSE_DB
  elif [[ -n "${MUSE_DATA_DIR:-}" ]]; then
    db="${MUSE_DATA_DIR%/}/app.db"
  elif [[ -f "$root/build/bin/muse.config.json" ]]; then
    db=$(node - "$root/build/bin/muse.config.json" <<'NODE'
const fs = require("fs");
const path = require("path");
try {
  const config = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
  if (config.dataDir) {
    const dir = path.isAbsolute(config.dataDir)
      ? config.dataDir
      : path.resolve(path.dirname(process.argv[2]), config.dataDir);
    console.log(path.join(dir, "app.db"));
  }
} catch {}
NODE
)
  fi
fi

if [[ -z "$db" ]]; then
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*)
      if [[ -n "${LOCALAPPDATA:-}" ]]; then
        db="$LOCALAPPDATA/Muse/app.db"
      fi
      ;;
    Darwin)
      db="$HOME/Library/Application Support/Muse/app.db"
      ;;
  esac
fi

if [[ -z "$db" || ! -f "$db" ]]; then
  echo "找不到 Muse 数据库：${db:-未解析到路径}；请用 --db 指定 app.db" >&2
  exit 1
fi

config_json=$(node - "$db" "$profile" "$count" "$delay_min" "$delay_max" "$session_min" "$session_max" "$rest_min" "$rest_max" "$active_start" "$active_end" "$search_dwell_min" "$search_dwell_max" "$detail_dwell_min" "$detail_dwell_max" "$max_wait" "$stop_file" "$log_file" "$dry_run" <<'NODE'
const [
  dbPath,
  profileId,
  count,
  delayMin,
  delayMax,
  sessionMin,
  sessionMax,
  restMin,
  restMax,
  activeStart,
  activeEnd,
  searchDwellMin,
  searchDwellMax,
  detailDwellMin,
  detailDwellMax,
  maxWait,
  stopFile,
  logFile,
  dryRun,
] = process.argv.slice(2);
console.log(JSON.stringify({
  dbPath,
  profileId,
  count: Number(count),
  delayMinSeconds: Number(delayMin),
  delayMaxSeconds: Number(delayMax),
  sessionMinSize: Number(sessionMin),
  sessionMaxSize: Number(sessionMax),
  restMinSeconds: Number(restMin),
  restMaxSeconds: Number(restMax),
  activeStartHour: Number(activeStart),
  activeEndHour: Number(activeEnd),
  searchDwellMinMs: Number(searchDwellMin),
  searchDwellMaxMs: Number(searchDwellMax),
  detailDwellMinMs: Number(detailDwellMin),
  detailDwellMaxMs: Number(detailDwellMax),
  maxWaitSeconds: Number(maxWait),
  stopFile,
  logFile,
  dryRun: dryRun === "1",
}));
NODE
)

tmp=$(mktemp "${TMPDIR:-/tmp}/javdb-ego-visit.XXXXXX.mjs")
trap 'rm -f "$tmp"' EXIT
{
  printf 'globalThis.__MUSE_VISIT_CONFIG__ = %s;\n' "$config_json"
  cat "$root/scripts/javdb-ego-visit.mjs"
} > "$tmp"

ego-browser nodejs < "$tmp"
