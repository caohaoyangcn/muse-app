/**
 * LAN access URL helpers shared by the header control and Settings → 局域网访问.
 *
 * The QR code and the copied link must encode exactly the same address: the
 * mobile shell reads `?key=` once and then drops it from the address bar.
 */

/** First non-localhost URL from the server status; empty when no LAN address exists. */
export function lanAccessURL(urls?: readonly string[] | null): string {
  return urls?.find((url) => !url.startsWith("http://localhost:")) ?? "";
}

/** Adds the access key to a LAN base URL so the phone logs in on arrival. */
export function mobileAccessURL(baseURL: string, accessKey?: string | null): string {
  if (!baseURL) return "";
  try {
    const target = new URL(`${baseURL}/`);
    if (accessKey) target.searchParams.set("key", accessKey);
    return target.toString();
  } catch {
    return baseURL;
  }
}
