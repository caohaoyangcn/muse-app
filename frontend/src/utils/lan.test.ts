import { describe, expect, it } from "vitest";

import { lanAccessURL, mobileAccessURL } from "./lan";

describe("LAN access URL", () => {
  it("picks the first LAN address instead of localhost", () => {
    expect(
      lanAccessURL(["http://localhost:8899", "http://192.168.1.23:8899"]),
    ).toBe("http://192.168.1.23:8899");
  });

  it("returns an empty string when only localhost is available", () => {
    expect(lanAccessURL(["http://localhost:8899"])).toBe("");
  });

  it("embeds the access key in the link the phone opens", () => {
    expect(mobileAccessURL("http://192.168.1.23:8899", "abcd-efgh")).toBe(
      "http://192.168.1.23:8899/?key=abcd-efgh",
    );
  });

  it("leaves the base address intact when the key is missing", () => {
    expect(mobileAccessURL("http://192.168.1.23:8899", "")).toBe(
      "http://192.168.1.23:8899/",
    );
  });
});
