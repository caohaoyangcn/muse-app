// Hidden HTML parser for the pure-fetch JavDB path. This document never loads
// JavDB content; it only receives HTML fetched by the service worker and turns
// it into the same candidate shapes the content-script path produces.
//
// Keep the selectors here in sync with content.js: both paths parse the same
// detail/review markup and should degrade together when JavDB changes it.

const REVIEW_CONTENT_SELECTORS = [
  ".review-items .review-item .content",
  ".review-item .content",
  ".review-content",
];
const DETAIL_CODE_SELECTORS = ["h2.title > strong:first-child", ".video-title strong"];
const LOGIN_WALL_PATTERN = /短評請[\s\S]{0,24}登入後查看|短评请[\s\S]{0,24}登录后查看/i;

function normalizeCode(value) {
  return String(value ?? "")
    .replace(/[\u200b\ufeff]/g, "")
    .replace(/[\s\u00a0\u3000]+/g, " ")
    .trim()
    .toUpperCase()
    .replace(/^FC2-PPV-/, "FC2-");
}

function readableText(node) {
  if (!node) return "";
  const clone = node.cloneNode(true);
  for (const br of clone.querySelectorAll("br")) br.replaceWith("\n");
  for (const block of clone.querySelectorAll("p, div")) {
    if (block !== clone) block.append("\n");
  }
  return String(clone.textContent ?? "");
}

function readDetailCode(root) {
  for (const selector of DETAIL_CODE_SELECTORS) {
    const node = root.querySelector(selector);
    if (!node) continue;
    const code = normalizeCode(node.textContent);
    if (code) return code;
  }
  for (const block of root.querySelectorAll(".movie-panel-info .panel-block")) {
    const label = String(block.querySelector("strong")?.textContent ?? "");
    if (!/番號|番号|编号|編號/.test(label)) continue;
    const code = normalizeCode(block.querySelector(".value")?.textContent ?? "");
    if (code) return code;
  }
  return "";
}

function parseRating(root) {
  let rating = 0;
  let ratingCount = 0;
  for (const block of root.querySelectorAll(".movie-panel-info .panel-block, .panel-block")) {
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
  const likesNode = container.querySelector(
    ".likes, .review-likes, .likes-count, .review-votes, .useful-count, .review-useful",
  );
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

function reviewContainer(contentNode) {
  return (
    contentNode.closest(".review-item, .review, .item") ||
    contentNode.parentElement?.parentElement ||
    contentNode.parentElement
  );
}

function reviewContentNodes(root) {
  const nodes = [];
  const seen = new Set();
  const add = (node) => {
    if (!node || seen.has(node)) return;
    seen.add(node);
    nodes.push(node);
  };
  for (const selector of REVIEW_CONTENT_SELECTORS) {
    for (const node of root.querySelectorAll(selector)) add(node);
  }
  return nodes;
}

function extractReviewCandidates(root) {
  const nodes = reviewContentNodes(root);
  const seen = new Set();
  const out = [];
  for (const node of nodes) {
    const content = readableText(node)
      .replace(/[\u200b\ufeff]/g, "")
      .replace(/[ \t]+\n/g, "\n")
      .replace(/\n{3,}/g, "\n\n")
      .trim();
    if (!content) continue;
    const key = content.toLowerCase().replace(/\s+/g, " ");
    if (seen.has(key)) continue;
    seen.add(key);
    const container = reviewContainer(node);
    const containerText = readableText(container);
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

function documentText(doc) {
  return String(doc.body?.textContent ?? doc.documentElement?.textContent ?? "");
}

function parseDetail(html, url) {
  const doc = new DOMParser().parseFromString(String(html ?? ""), "text/html");
  const tab = doc.querySelector(".review-tab");
  const countText = String(tab?.textContent ?? "");
  const declaredReviewCount = Number.parseInt((countText.match(/\((\d+)\)/) || [])[1] ?? "", 10) || 0;
  const csrf = doc.querySelector('meta[name="csrf-token"]')?.getAttribute("content") ?? "";
  let movieId = "";
  try {
    movieId = new URL(url).pathname.match(/^\/v\/([^/]+)/)?.[1] ?? "";
  } catch {
    movieId = "";
  }
  const { rating, ratingCount } = parseRating(doc);
  return {
    code: readDetailCode(doc),
    rating,
    ratingCount,
    csrf,
    reviewTabUrl: tab?.getAttribute("data-url") ?? "",
    hasReviewTab: Boolean(tab),
    movieId,
    declaredReviewCount,
    loginWall: LOGIN_WALL_PATTERN.test(documentText(doc)),
    candidates: extractReviewCandidates(doc),
  };
}

function parseReviews(html, baseUrl) {
  const doc = new DOMParser().parseFromString(String(html ?? ""), "text/html");
  const nextAnchor = doc.querySelector("a[rel='next'], .pagination-next a, a.pagination-next");
  const nextHref = nextAnchor?.getAttribute("href") ?? "";
  let nextUrl = "";
  if (nextHref) {
    try {
      nextUrl = new URL(nextHref, baseUrl).href;
    } catch {
      nextUrl = "";
    }
  }
  return {
    candidates: extractReviewCandidates(doc),
    nextUrl,
    loginWall: LOGIN_WALL_PATTERN.test(documentText(doc)),
  };
}

chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
  if (!message || typeof message.type !== "string") return false;
  if (message.type === "parseJavDBDetail") {
    try {
      sendResponse({ ok: true, data: parseDetail(message.html, message.url) });
    } catch (error) {
      sendResponse({ ok: false, error: String(error?.message ?? error) });
    }
    return false;
  }
  if (message.type === "parseJavDBReviews") {
    try {
      sendResponse({ ok: true, data: parseReviews(message.html, message.url) });
    } catch (error) {
      sendResponse({ ok: false, error: String(error?.message ?? error) });
    }
    return false;
  }
  return false;
});
