// JavDB card helper.
//
// The one rule that matters: this script never guesses a 番号. JavDB renders
// the code of every card as its own element (the <strong> inside the card's
// title); the script reads that element's text and hands it to Muse, which
// already knows how to answer "is this collected?". There is deliberately no
// pattern matching here — a wrong guess would badge a card for a different
// work, and the page already tells us which work it is.
(() => {
  // Site structure. Only these two selectors describe where the code lives;
  // a JavDB redesign should be a one-line change to CARD_SELECTOR and one to
  // CODE_SELECTOR.
  //
  // CARD_SELECTOR deliberately does not name a list container (.movie-list,
  // #videos): JavDB renders the same card markup on search, actor, ranking and
  // home pages, and pinning a container makes the extension silently do
  // nothing on every page that uses another one. A card is "an /v/ link whose
  // title carries the rendered code", which is the property actually relied on
  // — and it excludes the site's many other /v/ links (nav, recommendations)
  // because those have no .video-title.
  const CARD_SELECTOR = "a.box[href^='/v/']";
  const CODE_SELECTOR = ".video-title strong";
  const TITLE_SELECTOR = ".video-title";

  // The manifest injects into subframes as well as the top page. JAV-JHS (a
  // popular userscript) opens a detail page in a same-origin layer iframe
  // ("/v/<id>?hideNav=1") without changing the tab URL, so the detail page's
  // content script has to run inside that frame to collect its rating and
  // reviews. Card badges stay on the top-level listing page only.
  const isTopFrame = (() => {
    try {
      return window.top === window;
    } catch {
      return false;
    }
  })();

  // A page that renders no cards is either not a listing page or a redesign;
  // the observer keeps watching instead of giving up.
  const RESCAN_DELAY_MS = 10000;
  // Cards are queried as soon as they render; this window only folds one burst
  // of DOM inserts into a single request.
  const BATCH_WINDOW_MS = 200;
  // The endpoint answers at most this many codes per request.
  const MAX_BATCH = 100;
  const CACHE_TTL_MS = 60000;
  // A failed batch may be a one-off timeout; do not pin the page to "未连接"
  // for a full minute. Failed answers expire quickly and are retried with a
  // short growing delay while the tab is visible.
  const FAILURE_CACHE_TTL_MS = 5000;
  const FAILURE_RETRY_BASE_MS = 8000;
  const FAILURE_RETRY_MAX_MS = 60000;
  const DETAIL_CODE_SELECTORS = ["h2.title > strong:first-child", ".video-title strong"];
  const MAX_REVIEW_CANDIDATES = 30;
  // Visible to the page's main world so an automation script driving this tab
  // can tell "submitted and matched" from "still waiting". It carries only the
  // code, outcome and matched count — never a token, cookie or page content.
  const VISIT_ACK_ATTR = "data-muse-javdb-visit";

  /** @type {Map<string, {result: any, at: number}>} */
  const cache = new Map();
  /** Cards currently being looked at: element -> { code, state }. */
  const cardState = new WeakMap();
  let popover = null;
  let pendingCodes = new Set();
  let pendingTimer = null;
  let offlineAnnounced = false;
  let failureRetryTimer = null;
  let failureRetries = 0;
  let collectedHref = "";

  // ---------- reading the page ----------

  /**
   * Reads one card's 番号 from the element JavDB renders it in. Whitespace and
   * zero-width characters are stripped and letters upper-cased: that is a
   * literal clean-up of the same value, not a parse.
   */
  function readCode(card) {
    const node = card.querySelector(CODE_SELECTOR);
    if (!node) return "";
    // Keep the value literal: trim the padding JavDB adds, drop zero-width
    // characters, and leave every other character alone. The backend applies
    // the same clean-up, so both sides compare the same string; a separator
    // written differently on the page is still the page's own spelling.
    return String(node.textContent ?? "")
      .replace(/[\u200b\ufeff]/g, "")
      .replace(/^[\s\u00a0\u3000]+|[\s\u00a0\u3000]+$/g, "")
      .toUpperCase();
  }

  function readTitle(card) {
    const node = card.querySelector(TITLE_SELECTOR);
    if (!node) return "";
    // Drop the code node's own text so the title reads as the work's name.
    let text = "";
    for (const child of node.childNodes) {
      if (child.nodeType === Node.ELEMENT_NODE && child.matches("strong")) continue;
      text += child.textContent ?? "";
    }
    return text.replace(/\s+/g, " ").trim();
  }

  // ---------- badge ----------

  function ensureBadge(card) {
    let badge = card.querySelector(":scope > .muse-javdb-badge");
    if (badge) return badge;
    badge = document.createElement("span");
    badge.className = "muse-javdb-badge";
    badge.setAttribute("role", "button");
    badge.setAttribute("tabindex", "0");
    card.appendChild(badge);
    card.classList.add("muse-javdb-card");
    return badge;
  }

  function setBadge(badge, state, label, title) {
    badge.dataset.state = state;
    badge.textContent = label;
    badge.title = title;
  }

  function stateFor(result) {
    if (!result) return { state: "idle", label: "·", title: "Muse：等待查询" };
    if (result.ok === false) {
      if (result.reason === "context") {
        return {
          state: "offline",
          label: "⚠",
          title: "扩展已重新加载：请刷新本页（F5）以恢复角标",
        };
      }
      if (result.reason === "noPermission") {
        return {
          state: "offline",
          label: "⚠",
          title: `扩展没有访问 ${result.base} 的权限：请打开扩展「选项」，点「允许访问该地址」`,
        };
      }
      if (result.reason === "offline" || result.reason === "timeout") {
        const title =
          result.reason === "timeout"
            ? `Muse 响应超时（${result.base ?? museBase}）：Muse 可能正忙，稍后会自动重试`
            : result.message === "扩展后台不可用"
              ? "扩展后台未响应：请刷新页面重试"
              : `Muse 未连接（${result.base ?? museBase}）：请确认 Muse 正在运行，并在扩展「选项」里填写正确地址`;
        return { state: "offline", label: "⚠", title };
      }
      return { state: "offline", label: "⚠", title: `Muse 返回错误：${result.message ?? result.status}` };
    }
    if (!result.check) return { state: "idle", label: "·", title: "Muse" };
    const count = result.check.matches.length;
    if (count === 0) return { state: "none", label: "✗", title: "Muse 中未收藏该番号" };
    const inTrash = result.check.matches.every((m) => m.inTrash);
    if (inTrash) return { state: "trash", label: "🗑", title: `仅在 Muse 回收站中（${count} 个）` };
    return { state: "found", label: `✓${count > 1 ? count : ""}`, title: `Muse 已收藏（${count} 个版本）` };
  }

  // ---------- querying ----------

  function cached(code) {
    const entry = cache.get(code);
    if (!entry) return null;
    const ttl = entry.result?.ok === false ? FAILURE_CACHE_TTL_MS : CACHE_TTL_MS;
    if (Date.now() - entry.at > ttl) {
      cache.delete(code);
      return null;
    }
    return entry.result;
  }

  /**
   * Queues a code for the next batch. Cards are queryable as soon as they are
   * rendered, so a listing page asks about all of them at once; the 200 ms
   * window only coalesces the burst into as few requests as the server accepts.
   */
  function enqueue(code, card) {
    pendingCodes.add(code);
    card.dataset.musePending = "1";
    if (pendingTimer != null) return;
    pendingTimer = window.setTimeout(() => {
      pendingTimer = null;
      const queued = Array.from(pendingCodes);
      pendingCodes = new Set();
      // The endpoint caps a batch; a long page simply takes more than one round
      // trip instead of being rejected.
      for (let i = 0; i < queued.length; i += MAX_BATCH) {
        void runBatch(queued.slice(i, i + MAX_BATCH));
      }
    }, BATCH_WINDOW_MS);
  }

  async function runBatch(codes) {
    let response;
    try {
      response = await chrome.runtime.sendMessage({ type: "check", codes });
    } catch (error) {
      // Reloading or updating the extension orphans this page's content script.
      // No message can get through until the page is refreshed; say so instead
      // of blaming Muse.
      const invalidated = /Extension context invalidated/i.test(String(error?.message ?? error ?? ""));
      response = invalidated
        ? { ok: false, reason: "context", message: "扩展已重新加载，请刷新页面" }
        : { ok: false, reason: "offline", message: "扩展后台不可用" };
    }
    if (!response || response.ok === false) {
      for (const code of codes) cache.set(code, { result: response, at: Date.now() });
      announceOfflineOnce(response);
      refreshBadges();
      if (response?.reason !== "context") scheduleFailureRetry();
      return;
    }
    failureRetries = 0;
    const byCode = new Map((response.codes ?? []).map((entry) => [entry.code, entry]));
    for (const code of codes) {
      cache.set(code, { result: { ok: true, check: byCode.get(code) ?? null }, at: Date.now() });
    }
    refreshBadges();
  }

  /**
   * Re-queues cards whose query failed, after a growing delay. Only the failed
   * cache entries are dropped; successful badges stay as they are. The page
   * badge then recovers on its own instead of waiting for a reload.
   */
  function scheduleFailureRetry() {
    if (failureRetryTimer != null) return;
    failureRetries += 1;
    const delay = Math.min(
      FAILURE_RETRY_MAX_MS,
      FAILURE_RETRY_BASE_MS * 2 ** Math.min(failureRetries - 1, 3),
    );
    failureRetryTimer = window.setTimeout(() => {
      failureRetryTimer = null;
      if (document.visibilityState !== "visible") return;
      for (const card of document.querySelectorAll(CARD_SELECTOR)) {
        const code = readCode(card);
        if (code && cache.get(code)?.result?.ok === false) cache.delete(code);
      }
      decorate();
    }, delay);
  }

  function announceOfflineOnce(result) {
    if (offlineAnnounced) return;
    offlineAnnounced = true;
    if (result?.reason === "context") {
      toast("扩展已重新加载，请刷新本页（F5）以恢复角标。");
      return;
    }
    // Do not nag: one toast per page, and the badges keep saying 未连接. The
    // message names the configured address, because a wrong port is the usual
    // cause and the default one is not necessarily what the user runs.
    toast(`Muse 未连接：请确认 Muse 正在运行，并在扩展选项里填写正确的服务地址（当前 ${museBase}）。`);
  }

  /** Repaints every badge on the page from the cache. */
  function refreshBadges() {
    for (const card of document.querySelectorAll(CARD_SELECTOR)) {
      const badge = ensureBadge(card);
      const code = readCode(card);
      if (!code) {
        setBadge(badge, "unknown", "?", "该卡片没有番号字段");
        cardState.set(card, { code: "", result: null });
        continue;
      }
      const result = cached(code);
      if (!result) continue; // still queued or in flight; the next round paints it
      const view = stateFor(result);
      setBadge(badge, view.state, view.label, view.title);
      cardState.set(card, { code, result });
      if (card.dataset.musePending) delete card.dataset.musePending;
    }
  }

  function mark(card, view) {
    setBadge(ensureBadge(card), view.state, view.label, view.title);
  }

  // ---------- popover ----------

  function closePopover() {
    if (popover) {
      popover.remove();
      popover = null;
    }
  }

  function formatSize(bytes) {
    if (!bytes) return "";
    const gb = bytes / (1 << 30);
    if (gb >= 1) return `${gb.toFixed(2)} GB`;
    return `${Math.max(1, Math.round(bytes / (1 << 20)))} MB`;
  }

  function openPopover(card, anchor) {
    closePopover();
    const { code, result } = cardState.get(card) ?? {};
    if (!code) {
      toast("该卡片没有番号字段，无法判断是否已收藏。");
      return;
    }
    if (!result) {
      mark(card, { state: "loading", label: "…", title: "查询 Muse 中…" });
      enqueue(code, card);
      return;
    }
    if (result.ok === false) {
      toast(
        result.reason === "context"
          ? "扩展已重新加载，请刷新本页（F5）以恢复角标。"
          : "Muse 未连接。请启动 Muse，并确认局域网服务处于开启状态（默认端口 8899）。",
      );
      return;
    }
    const check = result.check;
    if (!check || check.matches.length === 0) {
      toast(`Muse 中未收藏 ${code}。`);
      return;
    }

    const box = document.createElement("div");
    box.className = "muse-javdb-popover";
    const header = document.createElement("div");
    header.className = "muse-javdb-popover-title";
    header.textContent = `${code} · ${check.matches.length} 个版本`;
    box.appendChild(header);

    for (const match of check.matches) {
      const row = document.createElement("button");
      row.type = "button";
      row.className = "muse-javdb-match";
      row.title = "在 Muse 中打开";

      const cover = document.createElement("img");
      cover.alt = "";
      // Muse serves the cover and the generated thumbnail from the same base
      // URL the query went to; both files are addressed by their data-dir
      // relative path ("covers/jav/<id>.jpg" or "thumbnails/<id>.jpg").
      cover.src = `${museBase}/${match.coverPath || `thumbnails/${match.videoId}.jpg`}`;
      cover.loading = "lazy";
      cover.addEventListener("error", () => cover.remove(), { once: true });
      row.appendChild(cover);

      const meta = document.createElement("div");
      meta.className = "muse-javdb-match-meta";
      const name = document.createElement("div");
      name.className = "muse-javdb-match-name";
      name.textContent = match.label || match.fileName;
      meta.appendChild(name);
      const detail = document.createElement("div");
      detail.className = "muse-javdb-match-detail";
      detail.textContent = [
        match.width && match.height ? `${match.width}×${match.height}` : "",
        formatSize(match.fileSize),
        (match.actors ?? []).slice(0, 2).join(" / "),
      ]
        .filter(Boolean)
        .join(" · ");
      meta.appendChild(detail);
      const tags = [];
      if (match.inTrash) tags.push("回收站");
      if (match.sourceName) tags.push(`网盘：${match.sourceName}`);
      if (match.volumeOffline) tags.push("磁盘未接入");
      if (match.status === "missing") tags.push("文件缺失");
      if (tags.length > 0) {
        const tagLine = document.createElement("div");
        tagLine.className = "muse-javdb-match-tags";
        tagLine.textContent = tags.join(" · ");
        meta.appendChild(tagLine);
      }
      row.appendChild(meta);

      row.addEventListener("click", (event) => {
        event.preventDefault();
        event.stopPropagation();
        closePopover();
        void chrome.runtime.sendMessage({ type: "openVideo", videoId: match.videoId });
      });
      box.appendChild(row);
    }

    document.body.appendChild(box);
    const rect = anchor.getBoundingClientRect();
    const top = rect.bottom + window.scrollY + 6;
    const left = Math.min(
      rect.left + window.scrollX,
      window.scrollX + document.documentElement.clientWidth - box.offsetWidth - 12,
    );
    box.style.top = `${top}px`;
    box.style.left = `${Math.max(8, left)}px`;
    popover = box;
  }

  // The assets base follows the configured Muse address, which is stored (not
  // secret) and readable here synchronously after the first read.
  let museBase = "http://127.0.0.1:8899";
  chrome.storage.local
    .get("museBaseUrl")
    .then((stored) => {
      if (stored && stored.museBaseUrl) museBase = String(stored.museBaseUrl).replace(/\/+$/, "");
    })
    .catch(() => undefined);

  // ---------- toast ----------

  let toastNode = null;
  function toast(text) {
    if (!toastNode) {
      toastNode = document.createElement("div");
      toastNode.className = "muse-javdb-toast";
      document.body.appendChild(toastNode);
    }
    toastNode.textContent = text;
    toastNode.classList.add("muse-javdb-toast-visible");
    window.clearTimeout(toastNode.museTimer);
    toastNode.museTimer = window.setTimeout(() => {
      toastNode?.classList.remove("muse-javdb-toast-visible");
    }, 4000);
  }

  // ---------- JavDB rating and review collection ----------

  function normalizeCode(value) {
    return String(value ?? "")
      .replace(/[\u200b\ufeff]/g, "")
      .replace(/[\s\u00a0\u3000]+/g, " ")
      .trim()
      .toUpperCase()
      .replace(/^FC2-PPV-/, "FC2-");
  }

  function readDetailCode() {
    for (const selector of DETAIL_CODE_SELECTORS) {
      const node = document.querySelector(selector);
      if (!node) continue;
      const code = normalizeCode(node.textContent);
      if (code) return code;
    }
    for (const block of document.querySelectorAll(".movie-panel-info .panel-block")) {
      const label = String(block.querySelector("strong")?.textContent ?? "");
      if (!/番號|番号|编号|編號/.test(label)) continue;
      const code = normalizeCode(block.querySelector(".value")?.textContent ?? "");
      if (code) return code;
    }
    return "";
  }

  function parseRating() {
    let rating = 0;
    let ratingCount = 0;
    for (const block of document.querySelectorAll(".movie-panel-info .panel-block, .panel-block")) {
      const label = String(block.querySelector("strong")?.textContent ?? "");
      if (!/評分|评分/.test(label)) continue;
      const text = String(block.querySelector(".value")?.textContent ?? block.textContent ?? "");
      const scoreMatch = text.match(/([\d.]+)\s*分/);
      const countMatch = text.match(/(?:由\s*)?([\d,]+)\s*人\s*(?:評價|评价|評分|评分)?/);
      if (scoreMatch) rating = Number.parseFloat(scoreMatch[1]) || 0;
      if (countMatch) ratingCount = Number.parseInt(countMatch[1].replace(/,/g, ""), 10) || 0;
      if (rating > 0) break;
    }
    return { rating, ratingCount };
  }

  function reviewContainer(contentNode) {
    return (
      contentNode.closest(".review-item, .review, .item") ||
      contentNode.parentElement?.parentElement ||
      contentNode.parentElement
    );
  }

  function parseCount(value) {
    const parsed = Number.parseInt(String(value ?? "").replace(/,/g, ""), 10);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  }

  function parseUsefulCount(container) {
    if (!container) return 0;
    for (const node of [container, ...container.querySelectorAll("[data-useful-count], [data-likes-count]")]) {
      const dataValue = parseCount(node.dataset?.usefulCount ?? node.dataset?.likesCount);
      if (dataValue > 0) return dataValue;
    }
    const likesNode = container.querySelector(".likes, .review-likes, .likes-count, .review-votes, .useful-count, .review-useful");
    const nodes = likesNode ? [likesNode] : [...container.querySelectorAll("button, a")];
    for (const node of nodes) {
      const text = String(node.textContent ?? "").replace(/\s+/g, " ").trim();
      const labelled =
        text.match(/(?:有用|有幫助|有帮助|helpful|赞|讚|顶|頂)\D*(\d[\d,]*)/i) ||
        text.match(/(\d[\d,]*)\s*(?:人\s*)?(?:覺得|觉得)?(?:有用|有幫助|有帮助|helpful|赞|讚|顶|頂)/i);
      if (labelled) return parseCount(labelled[1]);
      if (node === likesNode) {
        const bare = text.match(/^\D*(\d[\d,]*)\D*$/);
        if (bare) return parseCount(bare[1]);
      }
    }
    return 0;
  }

  function reviewContentNodes(root) {
    const nodes = [];
    const seen = new Set();
    const add = (node) => {
      if (!node || seen.has(node) || node.closest(".muse-javdb-badge")) return;
      seen.add(node);
      nodes.push(node);
    };
    for (const selector of [".review-items .review-item .content", ".review-item .content", ".review-content"]) {
      for (const node of root.querySelectorAll(selector)) add(node);
    }
    return nodes;
  }

  function extractReviewCandidates(root) {
    const nodes = reviewContentNodes(root);
    const seen = new Set();
    const out = [];
    for (const node of nodes) {
      const content = String(node.innerText ?? node.textContent ?? "")
        .replace(/[\u200b\ufeff]/g, "")
        .replace(/[ \t]+\n/g, "\n")
        .replace(/\n{3,}/g, "\n\n")
        .trim();
      if (!content) continue;
      const key = content.toLowerCase().replace(/\s+/g, " ");
      if (seen.has(key)) continue;
      seen.add(key);
      const container = reviewContainer(node);
      const containerText = String(container?.innerText ?? container?.textContent ?? "");
      const authorNode = container?.querySelector(
        ".review-title a[href*='/users/'], .review-author, .author, .user-name, a[href*='/users/']",
      );
      const author = String(authorNode?.textContent ?? "").replace(/\s+/g, " ").trim();
      const timeText = String(container?.querySelector(".time, time")?.textContent ?? "");
      const dateMatch = timeText.match(/\d{4}-\d{2}-\d{2}/) || containerText.match(/\d{4}-\d{2}-\d{2}/);
      out.push({
        author,
        content,
        usefulCount: parseUsefulCount(container),
        postedAt: dateMatch ? dateMatch[0] : "",
      });
      if (out.length >= 120) break;
    }
    return out;
  }

  function finalizeCandidates(candidates) {
    const unique = [];
    const seen = new Set();
    for (const candidate of candidates) {
      const key = String(candidate.content ?? "").toLowerCase().replace(/\s+/g, " ").trim();
      if (!key || seen.has(key)) continue;
      seen.add(key);
      unique.push(candidate);
    }
    const indexed = unique.map((candidate, index) => ({ candidate, index }));
    if (indexed.some((entry) => entry.candidate.usefulCount > 0)) {
      indexed.sort((left, right) => {
        const delta = right.candidate.usefulCount - left.candidate.usefulCount;
        return delta || left.index - right.index;
      });
    }
    return {
      candidates: indexed.slice(0, MAX_REVIEW_CANDIDATES).map((entry) => entry.candidate),
      candidateCount: indexed.length,
    };
  }

  const LOGIN_WALL_PATTERN = /短評請[\s\S]{0,24}登入後查看|短评请[\s\S]{0,24}登录后查看/i;
  const FIRST_REVIEW_DELAY_MS = [1000, 2600];
  const NEXT_PAGE_DELAY_MS = [1500, 4200];
  // Not every visit should paginate 短评: a constant two-page pattern is easy to
  // separate from natural reading. The first page is always fetched; the next
  // page is requested only some of the time.
  const NEXT_PAGE_FETCH_PROBABILITY = 0.35;

  function randomDelay([minMs, maxMs]) {
    return Math.round(minMs + (maxMs - minMs) * Math.random());
  }

  function sleep(ms) {
    return new Promise((resolve) => window.setTimeout(resolve, ms));
  }

  function looksBlockedHTML(html) {
    const text = String(html ?? "");
    return /Just a moment|cf-chl|cf-browser-verification|verify you are human|人机验证|人機驗證|安全验证|安全驗證|Too Many Requests|請求過於頻繁|请求过于频繁/i.test(text) ||
      /<title>[^<]*(?:Attention Required|Cloudflare)/i.test(text);
  }

  function looksLikeLoginPage(html) {
    const text = String(html ?? "");
    return /^\s*window\.(?:openAuthModal|location\.href)\b/i.test(text) ||
      /<title>\s*(?:登入|登录|Sign in|Log in)\s*\|/i.test(text) ||
      /<form[^>]+action=["']\/login["']/i.test(text) ||
      /短評請[^<]{0,24}登入後查看|短评请[^<]{0,24}登录后查看/i.test(text);
  }

  function pageLooksBlocked() {
    const title = String(document.title ?? "");
    return (
      Boolean(document.querySelector("#challenge-form, #cf-challenge-running, #challenge-running")) ||
      /Just a moment|Attention Required|Cloudflare|verify you are human|人机验证|人機驗證|安全验证|安全驗證|Too Many Requests/i.test(title)
    );
  }

  function isLoginDocument() {
    return /^\/login(?:\/|\?|$)/i.test(window.location.pathname) ||
      /^(?:登入|登录|Sign in|Log in)\s*\|/i.test(String(document.title ?? "").trim());
  }

  /**
   * Fetches the 短评 first page and, with a random probability, the next page
   * from the page's own origin, with a random gap before each request. These
   * are the only JavDB requests the extension sends, and they happen only on a
   * detail page the user opened.
   */
  async function fetchReviewCandidates(movieId, pageUrl) {
    const csrf = document.querySelector('meta[name="csrf-token"]')?.getAttribute("content") ?? "";
    const headers = { "X-Requested-With": "XMLHttpRequest", Accept: "text/html" };
    if (csrf) headers["X-CSRF-Token"] = csrf;
    const all = [];
    let authRequired = false;
    let blocked = false;
    const tabEndpoint =
      document.querySelector(".review-tab")?.dataset?.url || (movieId ? `/v/${movieId}/reviews/lastest` : "");
    if (!tabEndpoint) return { candidates: all, authRequired, blocked };
    let nextURL = new URL(tabEndpoint, window.location.origin).href;
    const visited = new Set();
    for (let page = 0; page < 2 && nextURL && all.length < MAX_REVIEW_CANDIDATES; page++) {
      if (page > 0 && Math.random() >= NEXT_PAGE_FETCH_PROBABILITY) break;
      await sleep(randomDelay(page === 0 ? FIRST_REVIEW_DELAY_MS : NEXT_PAGE_DELAY_MS));
      if (window.location.href !== pageUrl) break;
      if (visited.has(nextURL)) break;
      visited.add(nextURL);
      try {
        const res = await fetch(nextURL, {
          credentials: "same-origin",
          headers,
          cache: "no-store",
        });
        const text = await res.text();
        if (res.redirected && /\/login(?:\/|\?|$)/i.test(new URL(res.url).pathname)) {
          authRequired = true;
          break;
        }
        if (res.status === 403 || res.status === 429) {
          blocked = true;
          break;
        }
        if (looksBlockedHTML(text)) {
          blocked = true;
          break;
        }
        if (looksLikeLoginPage(text)) {
          authRequired = true;
          break;
        }
        if (!res.ok) break;
        let html = text;
        if (text.trim().startsWith("{")) {
          try {
            const parsedJSON = JSON.parse(text);
            html = String(parsedJSON.html ?? parsedJSON.content ?? parsedJSON.reviews ?? "");
          } catch {
            html = "";
          }
        }
        if (!html) break;
        const parsed = new DOMParser().parseFromString(html, "text/html");
        const batch = extractReviewCandidates(parsed);
        if (batch.length === 0) break;
        all.push(...batch);
        if (all.length >= MAX_REVIEW_CANDIDATES) break;
        const nextAnchor = parsed.querySelector("a[rel='next'], .pagination-next a, a.pagination-next");
        const nextHref = nextAnchor?.getAttribute("href");
        if (!nextHref) break;
        const resolved = new URL(nextHref, res.url || window.location.origin);
        if (resolved.origin !== window.location.origin) break;
        nextURL = resolved.href;
      } catch {
        break;
      }
    }
    return { candidates: all, authRequired, blocked };
  }

  async function submitVisitPayload(payload) {
    try {
      const response = await chrome.runtime.sendMessage({ type: "javdbVisit", payload });
      if (!response || response.ok === false) {
        return {
          ok: false,
          submitted: false,
          code: payload.code,
          result: payload.result,
          message: response?.message ?? "无法连接 Muse",
        };
      }
      return {
        ok: true,
        submitted: true,
        code: payload.code,
        result: payload.result,
        updated: response.updated ?? 0,
      };
    } catch {
      return { ok: false, submitted: false, code: payload.code, result: payload.result, message: "扩展后台不可用" };
    }
  }

  function recordVisitAck(result) {
    try {
      const ack = {
        ok: Boolean(result?.ok),
        submitted: Boolean(result?.submitted),
        code: String(result?.code ?? ""),
        result: String(result?.result ?? ""),
        updated: Number(result?.updated) || 0,
        reason: String(result?.reason ?? ""),
        message: String(result?.message ?? ""),
        at: Date.now(),
      };
      document.documentElement?.setAttribute(VISIT_ACK_ATTR, JSON.stringify(ack));
    } catch {
      // Best effort: a DOM write failure must not change the collection result.
    }
    return result;
  }

  /**
   * Reads the detail page the user is already viewing and sends what the page
   * rendered to Muse. The only extra JavDB requests are the 短评 first page and
   * (when offered) its next page, each after a random delay.
   */
  async function runCollectCurrentPage({ force = false } = {}) {
    if (!window.location.pathname.startsWith("/v/")) {
      return { ok: false, submitted: false, reason: "not_detail" };
    }
    if (!force && collectedHref === window.location.href) {
      return { ok: true, submitted: false, reason: "already_collected" };
    }
    collectedHref = window.location.href;
    const code = readDetailCode();
    if (!code) {
      return { ok: false, submitted: false, reason: "no_code" };
    }
    const base = {
      code,
      result: "ok",
      errorCode: "",
      message: "",
      rating: 0,
      ratingCount: 0,
      candidates: [],
      candidateCount: 0,
    };
    if (isLoginDocument()) {
      return submitVisitPayload({
        ...base,
        result: "auth_required",
        errorCode: "login_required",
        message: "请在浏览器中登录 JavDB",
      });
    }
    if (pageLooksBlocked()) {
      return submitVisitPayload({
        ...base,
        result: "blocked",
        errorCode: "blocked",
        message: "JavDB 触发了验证，请在浏览器中完成验证后重试",
      });
    }

    const { rating, ratingCount } = parseRating();
    base.rating = rating;
    base.ratingCount = ratingCount;

    const bodyText = String(document.body?.innerText ?? document.body?.textContent ?? "");
    const loginWallPresent = LOGIN_WALL_PATTERN.test(bodyText);
    const tab = document.querySelector(".review-tab");
    const countText = String(tab?.textContent ?? "");
    const declaredCount = Number.parseInt((countText.match(/\((\d+)\)/) || [])[1] ?? "", 10) || 0;
    const candidates = extractReviewCandidates(document);
    const movieId = window.location.pathname.match(/^\/v\/([^/]+)/)?.[1] ?? "";
    let authRequired = false;
    let commentsBlocked = false;
    const hasCommentsHint = !tab || declaredCount > 0 || candidates.length > 0;
    if ((movieId || tab) && hasCommentsHint) {
      const fetched = await fetchReviewCandidates(movieId, window.location.href);
      commentsBlocked = fetched.blocked;
      authRequired = fetched.authRequired || (loginWallPresent && fetched.candidates.length === 0);
      candidates.push(...fetched.candidates);
    } else if (loginWallPresent && candidates.length === 0) {
      authRequired = true;
    }
    if (commentsBlocked) {
      return submitVisitPayload({
        ...base,
        result: "blocked",
        errorCode: "blocked",
        message: "JavDB 评论请求触发了验证，请在浏览器中完成验证后重试",
      });
    }
    if (candidates.length === 0 && authRequired) {
      return submitVisitPayload({
        ...base,
        result: "auth_required",
        errorCode: "login_required",
        message: "请在浏览器中登录 JavDB",
      });
    }
    const finalized = finalizeCandidates(candidates);
    base.candidates = finalized.candidates;
    base.candidateCount = finalized.candidateCount;
    return submitVisitPayload(base);
  }

  async function collectCurrentPage(options = {}) {
    return recordVisitAck(await runCollectCurrentPage(options));
  }

  chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
    if (!message || typeof message.type !== "string") return false;
    if (message.type === "collectCurrentPage") {
      collectCurrentPage({ force: message.force === true }).then(sendResponse);
      return true;
    }
    return false;
  });

  async function shouldAutoCollect() {
    try {
      const stored = await chrome.storage.local.get("openOnJavDB");
      return stored?.openOnJavDB !== false;
    } catch {
      return true;
    }
  }

  function whenDocumentVisible(callback) {
    if (document.visibilityState === "visible") {
      callback();
      return;
    }
    // A tab opened in the background (middle-click) is only collected once the
    // user actually looks at it.
    document.addEventListener(
      "visibilitychange",
      () => {
        if (document.visibilityState === "visible") callback();
      },
      { once: true },
    );
  }

  if (window.location.pathname.startsWith("/v/")) {
    window.setTimeout(() => {
      void shouldAutoCollect().then((enabled) => {
        if (enabled) whenDocumentVisible(() => void collectCurrentPage());
      });
    }, 900);
  }

  // ---------- wiring ----------

  /**
   * Paints a badge for every card on the page and queues the ones that have not
   * been answered yet. The status is the point of the extension, so it is
   * fetched eagerly: a page of 40 cards costs one batched request, and the user
   * never has to hover to learn anything.
   */
  function decorate() {
    const cards = document.querySelectorAll(CARD_SELECTOR);
    if (cards.length === 0) return 0;
    for (const card of cards) {
      const badge = ensureBadge(card);
      const code = readCode(card);
      if (!code) {
        setBadge(badge, "unknown", "?", "该卡片没有番号字段");
        cardState.set(card, { code: "", result: null });
        continue;
      }
      const result = cached(code);
      if (!result) {
        setBadge(badge, "loading", "…", "查询 Muse 中…");
        cardState.set(card, { code, result: null });
        enqueue(code, card);
      } else {
        const view = stateFor(result);
        setBadge(badge, view.state, view.label, view.title);
        cardState.set(card, { code, result });
      }
    }
    return cards.length;
  }

  // Hover is only a hint for a card whose query is still in flight; it never
  // gates the query itself.
  function onCardEnter(event) {
    const card = event.target instanceof Element ? event.target.closest(CARD_SELECTOR) : null;
    if (!card) return;
    const state = cardState.get(card);
    if (!state || !state.code || state.result) return;
    enqueue(state.code, card);
  }

  function onBadgeClick(event) {
    const badge = event.target instanceof Element ? event.target.closest(".muse-javdb-badge") : null;
    if (!badge) return;
    const card = badge.closest(CARD_SELECTOR);
    if (!card) return;
    // The badge lives inside the card's link; never follow it or open the work.
    event.preventDefault();
    event.stopPropagation();
    openPopover(card, badge);
  }

  function onBadgeKey(event) {
    if (event.key !== "Enter" && event.key !== " ") return;
    onBadgeClick(event);
  }

  if (isTopFrame) {
    document.addEventListener("mouseover", onCardEnter, true);
    document.addEventListener("click", onBadgeClick, true);
    document.addEventListener("keydown", onBadgeKey, true);
    document.addEventListener("mouseover", (event) => {
      // Clicking anywhere else dismisses the popover.
      if (popover && !(event.target instanceof Element && event.target.closest(".muse-javdb-popover"))) {
        closePopover();
      }
    });
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") {
        cache.clear();
        decorate();
      }
    });

    // New cards appear on pagination and infinite scroll; repaint after each
    // mutation burst instead of on every node change.
    let repaintTimer = null;
    const observer = new MutationObserver(() => {
      if (repaintTimer != null) return;
      repaintTimer = window.setTimeout(() => {
        repaintTimer = null;
        decorate();
      }, 120);
    });
    observer.observe(document.body, { childList: true, subtree: true });

    if (decorate() === 0) {
      // Not a listing page yet (or a redesign): keep watching, and retry once in
      // case the cards arrive without a mutation we can see.
      window.setTimeout(() => {
        decorate();
      }, RESCAN_DELAY_MS);
    }
  }
})();
