import { useCallback, useEffect, useRef, useState } from "react";
import { Monitor, Square } from "lucide-react";
import { serverStatus, startServer, stopServer } from "../services/desktop";
import type { ServerStartInfo } from "../types";
import { Button } from "../ui/button";
import { IconButton } from "../ui/astryx";

/**
 * Header control for the LAN server mode. Lets the user start/stop the HTTP
 * server and see/copy the URL a phone on the same network can open for the
 * mobile web UI.
 */
export default function ServerBar() {
  const [info, setInfo] = useState<ServerStartInfo | null>(null);
  const [starting, setStarting] = useState(false);
  const [copied, setCopied] = useState(false);
  const checkTimer = useRef<number | null>(null);

  const refresh = useCallback(async () => {
    try {
      setInfo(await serverStatus());
    } catch {
      /* server polling failures are non-fatal */
    }
  }, []);

  useEffect(() => {
    void refresh();
    // While running, poll lightly so the port/IP stays current the moment the
    // machine's LAN address changes.
    checkTimer.current = window.setInterval(() => void refresh(), 5000);
    return () => {
      if (checkTimer.current != null) window.clearInterval(checkTimer.current);
    };
  }, [refresh]);

  const handleToggle = async () => {
    if (info?.running) {
      try {
        await stopServer();
        setInfo({ running: false, urls: [], local: "", port: 0 });
      } catch (e) {
        setInfo({ running: false, urls: [], local: "", port: 0, error: String(e) });
      }
      return;
    }
    setStarting(true);
    try {
      setInfo(await startServer(0));
    } catch (e) {
      setInfo({ running: false, urls: [], local: "", port: 0, error: String(e) });
    } finally {
      setStarting(false);
    }
  };

  const copy = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard unavailable */
    }
  };

  const url = info?.urls?.find((u) => !u.startsWith("http://localhost:"));
  // The address the phone should open carries the key: the mobile shell logs in
  // on arrival and then drops the parameter from the address bar, so the user
  // never has to type the 16 characters. The bare IP still works, but lands on
  // the login form.
  const loginURL = (() => {
    if (!url) return "";
    try {
      const target = new URL(`${url}/`);
      if (info?.key) target.searchParams.set("key", info.key);
      return target.toString();
    } catch {
      return url;
    }
  })();
  const noLanAddress = info?.running && !url;
  const startError = info?.error && info.error !== "not running" ? info.error : "";

  return (
    <div className="flex items-center gap-1.5" data-tour="server">
      {info?.running ? (
        <>
          {/* 运行中：一个按钮就是「复制带口令的手机地址」，绿点表示正在服务；
              停止收成紧挨着的图标按钮——它是危险动作，不该和主按钮一样大。 */}
          <Button
            className="h-8 max-w-[220px] gap-2 border-[var(--border)] px-3 text-[13px]"
            disabled={copied}
            onClick={() => void copy(loginURL)}
            title={`${loginURL || info.local} — 点击复制带访问口令的手机地址`}
          >
            <span aria-hidden="true" className="size-1.5 shrink-0 rounded-full bg-[var(--success)]" />
            <span className="truncate">{copied ? "已复制（含口令）" : "局域网访问"}</span>
          </Button>
          <IconButton
            className="size-8 rounded-md"
            icon={<Square className="size-3.5" />}
            label="停止局域网访问"
            onClick={() => void handleToggle()}
            size="md"
            tooltip="停止局域网访问"
            variant="ghost"
          />
          {noLanAddress && (
            <span
              className="text-[11px] text-[#e0b64f]"
              title="未检测到可与手机互通的局域网 IP，请检查电脑是否已连接网络，以及手机和电脑是否在同一局域网"
            >
              未找到局域网地址
            </span>
          )}
        </>
      ) : (
        <>
          <Button
            className="h-8 gap-2 border-[var(--border)] px-3 text-[13px]"
            disabled={starting}
            onClick={() => void handleToggle()}
            title="启动局域网 Web 服务，可在同一网络下的手机上访问收藏库"
          >
            <Monitor className="size-4 text-[var(--muted)]" />
            {starting ? "启动中…" : "局域网访问"}
          </Button>
          {startError && (
            <span
              className="max-w-[220px] truncate text-[11px] text-[var(--danger)]"
              title={startError}
            >
              ⚠ {startError}
            </span>
          )}
        </>
      )}
    </div>
  );
}
