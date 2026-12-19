import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { invalidate } from "../services/live";
import { useLiveQuery, type LiveQuery } from "./useLiveQuery";

let latest: LiveQuery<string> | null = null;
let root: Root | null = null;
let host: HTMLElement | null = null;

function state(): LiveQuery<string> {
  if (!latest) throw new Error("the live query has not rendered yet");
  return latest;
}

function deferred(): { promise: Promise<string>; resolve: (value: string) => void } {
  let resolve!: (value: string) => void;
  const promise = new Promise<string>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(async () => {
  latest = null;
  await act(async () => {
    root?.unmount();
  });
  root = null;
  host?.remove();
  host = null;
  vi.useRealTimers();
});

function Query({ fetcher, queryKey }: { fetcher: () => Promise<string>; queryKey: string }) {
  latest = useLiveQuery(fetcher, queryKey);
  return null;
}

async function mount(fetcher: () => Promise<string>, queryKey: string): Promise<void> {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<Query fetcher={fetcher} queryKey={queryKey} />);
  });
}

async function rerender(fetcher: () => Promise<string>, queryKey: string): Promise<void> {
  await act(async () => {
    root?.render(<Query fetcher={fetcher} queryKey={queryKey} />);
  });
}

describe("useLiveQuery", () => {
  it("keeps an in-flight first read and folds later invalidations into one follow-up", async () => {
    const first = deferred();
    const second = deferred();
    const fetcher = vi
      .fn<() => Promise<string>>()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);

    await mount(fetcher, "tasks");
    expect(state().loading).toBe(true);
    expect(fetcher).toHaveBeenCalledTimes(1);

    act(() => {
      invalidate();
      invalidate();
    });
    await act(async () => {
      vi.advanceTimersByTime(250);
    });
    expect(fetcher).toHaveBeenCalledTimes(1);

    await act(async () => {
      first.resolve("first");
      await first.promise;
    });
    expect(state().data).toBe("first");
    expect(state().loading).toBe(false);
    expect(fetcher).toHaveBeenCalledTimes(2);

    await act(async () => {
      second.resolve("second");
      await second.promise;
    });
    expect(state().data).toBe("second");
  });

  it("starts a new key immediately and ignores the superseded answer", async () => {
    const previous = deferred();
    const next = deferred();
    const fetcher = vi
      .fn<() => Promise<string>>()
      .mockReturnValueOnce(previous.promise)
      .mockReturnValueOnce(next.promise);

    await mount(fetcher, "first");
    await rerender(fetcher, "second");
    expect(fetcher).toHaveBeenCalledTimes(2);

    await act(async () => {
      next.resolve("second");
      await next.promise;
    });
    expect(state().data).toBe("second");

    await act(async () => {
      previous.resolve("first");
      await previous.promise;
    });
    expect(state().data).toBe("second");
  });
});
