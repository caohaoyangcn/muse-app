// Package cli implements muse-cli, a read-only console client for a Muse
// library. It opens app.db without migrating or writing and delegates reads to
// the same api.Library façade as the desktop and LAN clients.
package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// Version is replaced at build time with the release version.
var Version = "dev"

type globalOptions struct {
	JSON    bool
	DataDir string
	DBPath  string
}

// Run executes one CLI invocation and returns its process exit code. It never
// calls os.Exit, which keeps every command testable with a writer pair.
func Run(args []string, stdout, stderr io.Writer) int {
	global, rest, rootHelp, version, err := splitGlobals(args)
	if err != nil {
		writeError(stderr, global.JSON, err)
		return exitUsage
	}
	if version {
		if global.JSON {
			_ = writeJSON(stdout, map[string]string{"name": "muse-cli", "version": Version})
		} else {
			_, _ = fmt.Fprintf(stdout, "muse-cli %s\n", Version)
		}
		return exitOK
	}
	if rootHelp || len(rest) == 0 {
		printRootHelp(stdout)
		return exitOK
	}

	command, commandArgs := rest[0], rest[1:]
	var runErr error
	switch command {
	case "list":
		runErr = runList(global, commandArgs, stdout, stderr)
	case "show":
		runErr = runShow(global, commandArgs, stdout, stderr)
	case "actors":
		runErr = runActors(global, commandArgs, stdout, stderr)
	case "tags":
		runErr = runTags(global, commandArgs, stdout, stderr)
	case "playlists":
		runErr = runPlaylists(global, commandArgs, stdout, stderr)
	case "tasks":
		runErr = runTasks(global, commandArgs, stdout, stderr)
	case "task":
		runErr = runTask(global, commandArgs, stdout, stderr)
	case "previews":
		runErr = runPreviews(global, commandArgs, stdout, stderr)
	case "facets":
		runErr = runFacets(global, commandArgs, stdout, stderr)
	case "fields":
		runErr = runFields(global, commandArgs, stdout)
	case "stats":
		runErr = runStats(global, commandArgs, stdout, stderr)
	case "trash":
		runErr = runTrash(global, commandArgs, stdout, stderr)
	case "info":
		runErr = runInfo(global, commandArgs, stdout, stderr)
	case "version":
		runErr = runVersion(global, commandArgs, stdout)
	case "help":
		printRootHelp(stdout)
	default:
		runErr = usageError("未知命令 %q；运行 muse-cli --help 查看命令列表", command)
	}
	if runErr == nil {
		return exitOK
	}

	var ce *cliError
	if errors.As(runErr, &ce) {
		writeError(stderr, global.JSON, ce)
		return ce.exit
	}
	writeError(stderr, global.JSON, runErr)
	return exitInternal
}

// splitGlobals removes --json/--data-dir/--db wherever they appear so command
// flagsets only see their own flags. --help/--version before the command are
// global; after it they belong to the command.
func splitGlobals(args []string) (globalOptions, []string, bool, bool, error) {
	var global globalOptions
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			global.JSON = true
		case arg == "--data-dir":
			if i+1 >= len(args) {
				return global, rest, false, false, usageError("--data-dir 需要一个目录")
			}
			i++
			global.DataDir = args[i]
		case strings.HasPrefix(arg, "--data-dir="):
			global.DataDir = strings.TrimPrefix(arg, "--data-dir=")
		case arg == "--db":
			if i+1 >= len(args) {
				return global, rest, false, false, usageError("--db 需要一个 app.db 路径")
			}
			i++
			global.DBPath = args[i]
		case strings.HasPrefix(arg, "--db="):
			global.DBPath = strings.TrimPrefix(arg, "--db=")
		case (arg == "--help" || arg == "-h") && len(rest) == 0:
			return global, rest, true, false, nil
		case arg == "--version" && len(rest) == 0:
			return global, rest, false, true, nil
		default:
			rest = append(rest, arg)
		}
	}
	return global, rest, false, false, nil
}

func parseFlags(fs *flag.FlagSet, args []string, stdout io.Writer, usage string) (bool, error) {
	var buf bytes.Buffer
	fs.SetOutput(&buf)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(&buf, "usage: %s\n\n", usage)
		fs.PrintDefaults()
	}
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		_, _ = stdout.Write(buf.Bytes())
		return true, nil
	}
	if err != nil {
		detail := strings.TrimSpace(buf.String())
		if detail == "" {
			detail = err.Error()
		}
		return false, usageError("%s", detail)
	}
	return false, nil
}

func printRootHelp(w io.Writer) {
	_, _ = fmt.Fprint(w, `muse-cli — 只读查询本地 Muse 影片库

用法:
  muse-cli [全局参数] <命令> [命令参数]

命令:
  list      列出影片，支持本地文件元数据、刮削与 JavDB 元数据筛选
  show      按 ID、番号、文件名或路径查看一部影片（含 JavDB 评分与评论）
  actors    查看演员索引
  tags      查看标签及出现次数
  playlists 查看片单（含内置的稍后再看）
  tasks     查看统一任务中心的任务与可重试状态
  task      查看单个任务详情、重试记录与工作项
  previews  查看悬停预览缓存汇总与后台批量开关
  facets    查看可筛选的元数据取值分布
  fields    查看所有可筛选字段（机器可读契约）
  stats     查看片库统计
  trash     查看回收站
  info      查看数据目录、数据库与 schema 版本
  version   查看版本
  help      查看本帮助

全局参数:
  --json             输出机器可读 JSON
  --data-dir <路径>  Muse 数据目录（默认自动探测）
  --db <路径>        app.db 路径（优先于 --data-dir）
  --help             查看帮助
  --version          查看版本

示例:
  muse-cli list --json --limit 20
  muse-cli list --min-height 1080 --video-codec hevc --min-size 2GB --json
  muse-cli list --ext mkv --min-duration 60m --sort bitrate --order desc --json
  muse-cli list --never-opened --status available --json
  muse-cli list --watch-later --json
  muse-cli list --min-rating 4 --json
  muse-cli list --playlist 稍后再看 --json
  muse-cli playlists --json
  muse-cli list --studio FALENO --year 2024 --with-metadata --json
  muse-cli show ABW-180 --json
  muse-cli tasks --retryable --json
  muse-cli task 42 --json
  muse-cli list --preview none --json
  muse-cli previews --json
  muse-cli facets --json
  muse-cli fields --json

数据目录优先级: --data-dir > MUSE_DATA_DIR > Muse 默认数据目录。
`)
}

func runVersion(global globalOptions, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	help, err := parseFlags(fs, args, stdout, "muse-cli version")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("version 不接受位置参数")
	}
	if global.JSON {
		return writeJSON(stdout, map[string]string{"name": "muse-cli", "version": Version})
	}
	_, _ = fmt.Fprintf(stdout, "muse-cli %s\n", Version)
	return nil
}
