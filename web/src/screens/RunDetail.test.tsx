import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Run } from "../api";
import RunDetail from "./RunDetail";

interface Reply {
  status: number;
  body: unknown;
}

interface Deferred<T> {
  promise: Promise<T>;
  resolve: (value: T) => void;
}

function deferred<T>(): Deferred<T> {
  let resolve: (value: T) => void = () => {};
  const promise = new Promise<T>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

const okReply = (body: unknown): Reply => ({ status: 200, body });
const failReply = (status: number, body: string): Reply => ({ status, body });

const makeRun = (id: string, task: string): Run => ({
  id,
  task,
  source: "console",
  model: "mock",
  status: "done",
  started_at: "2026-01-01T00:00:00Z",
});

// Routes map a URL to a handler that is called once per request.
const routes = new Map<string, () => Promise<Reply>>();
const requested: string[] = [];

function route(url: string, handler: () => Promise<Reply>) {
  routes.set(url, handler);
}

function fakeFetch(input: string, init?: RequestInit): Promise<unknown> {
  requested.push(input);
  const signal = init?.signal;
  return new Promise((resolve, reject) => {
    const abort = () => reject(new DOMException("Aborted", "AbortError"));
    if (signal?.aborted) {
      abort();
      return;
    }
    signal?.addEventListener("abort", abort);
    const handler = routes.get(input);
    if (!handler) {
      reject(new Error(`unrouted fetch ${input}`));
      return;
    }
    handler().then(({ status, body }) => {
      resolve({
        ok: status >= 200 && status < 300,
        status,
        text: () => Promise.resolve(typeof body === "string" ? body : JSON.stringify(body)),
        json: () => Promise.resolve(body),
      });
    }, reject);
  });
}

class FakeEventSource {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;
  static instances: FakeEventSource[] = [];

  readyState = FakeEventSource.CONNECTING;
  private listeners = new Map<string, Array<(e: Event) => void>>();

  constructor(readonly url: string) {
    FakeEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: (e: Event) => void) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }

  close() {
    this.readyState = FakeEventSource.CLOSED;
  }

  fire(type: string, readyState: number, event: Event = new Event(type)) {
    this.readyState = readyState;
    act(() => {
      this.listeners.get(type)?.forEach((l) => l(event));
    });
  }
}

const latestStream = () => FakeEventSource.instances[FakeEventSource.instances.length - 1];

async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

const NOTICE = "Live stream disconnected. Reconnecting…";

beforeEach(() => {
  vi.useFakeTimers();
  routes.clear();
  requested.length = 0;
  FakeEventSource.instances = [];
  vi.stubGlobal("fetch", fakeFetch);
  vi.stubGlobal("EventSource", FakeEventSource);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("RunDetail", () => {
  it("shows the loading state while the first list request is pending", async () => {
    route("/api/runs", () => new Promise<Reply>(() => {}));
    render(<RunDetail />);
    await advance(0);
    expect(screen.getByText("Loading runs…")).not.toBeNull();
  });

  it("shows the empty state for an empty list", async () => {
    route("/api/runs", () => Promise.resolve(okReply([])));
    render(<RunDetail />);
    await advance(0);
    expect(screen.getByText("No runs yet. Start one with the runner.")).not.toBeNull();
    expect(screen.getByText("Select a run.")).not.toBeNull();
  });

  it("shows the list error and hides the loading text", async () => {
    route("/api/runs", () => Promise.resolve(failReply(500, "boom")));
    render(<RunDetail />);
    await advance(0);
    expect(screen.getByText("500 boom")).not.toBeNull();
    expect(screen.queryByText("Loading runs…")).toBeNull();
  });

  it("clears the list error when a later poll succeeds", async () => {
    const run = makeRun("a", "Task A");
    let polls = 0;
    route("/api/runs", () => {
      polls += 1;
      return Promise.resolve(polls === 2 ? failReply(500, "boom") : okReply([run]));
    });
    route("/api/runs/a", () => Promise.resolve(okReply(run)));
    render(<RunDetail />);
    await advance(0);
    expect(screen.getByRole("button", { name: /Task A/ })).not.toBeNull();
    expect(screen.queryByText("500 boom")).toBeNull();

    await advance(5000);
    expect(screen.getByText("500 boom")).not.toBeNull();

    await advance(5000);
    expect(screen.queryByText("500 boom")).toBeNull();
    expect(screen.getByRole("button", { name: /Task A/ })).not.toBeNull();
  });

  it("ignores a stale getRun response after the selection changed", async () => {
    const runA = makeRun("a", "Run A");
    const runB = makeRun("b", "Run B");
    const heldA = deferred<Reply>();
    route("/api/runs", () => Promise.resolve(okReply([runA, runB])));
    route("/api/runs/a", () => heldA.promise);
    route("/api/runs/b", () => Promise.resolve(okReply(runB)));
    render(<RunDetail />);
    await advance(0);

    fireEvent.click(screen.getByRole("button", { name: /Run B/ }));
    await advance(0);
    expect(screen.getByRole("heading", { level: 1, name: "Run B" })).not.toBeNull();

    heldA.resolve(okReply(runA));
    await advance(0);
    expect(screen.getByRole("heading", { level: 1, name: "Run B" })).not.toBeNull();
    expect(screen.queryByRole("heading", { level: 1, name: "Run A" })).toBeNull();
  });

  it("clears the selection when the source filter returns an empty list", async () => {
    const runA = makeRun("a", "Run A");
    const runB = makeRun("b", "Run B");
    const filtered = deferred<Reply>();
    route("/api/runs", () => Promise.resolve(okReply([runA, runB])));
    route("/api/runs/a", () => Promise.resolve(okReply(runA)));
    route("/api/runs?source=codex", () => filtered.promise);
    render(<RunDetail />);
    await advance(0);
    expect(screen.getByRole("heading", { level: 1, name: "Run A" })).not.toBeNull();

    fireEvent.change(screen.getByRole("combobox"), { target: { value: "codex" } });
    await advance(0);
    expect(requested).toContain("/api/runs?source=codex");
    expect(screen.getByText("Loading runs…")).not.toBeNull();

    filtered.resolve(okReply([]));
    await advance(0);
    expect(screen.getByText("Select a run.")).not.toBeNull();
    expect(screen.queryByRole("heading", { level: 1, name: "Run A" })).toBeNull();
  });

  it("shows the stream-disconnected notice and clears it when the stream reopens", async () => {
    const run = makeRun("a", "Run A");
    route("/api/runs", () => Promise.resolve(okReply([run])));
    route("/api/runs/a", () => Promise.resolve(okReply(run)));
    render(<RunDetail />);
    await advance(0);

    latestStream().fire("open", FakeEventSource.OPEN);
    expect(screen.queryByText(NOTICE)).toBeNull();

    latestStream().fire("error", FakeEventSource.CONNECTING);
    expect(screen.getByText(NOTICE)).not.toBeNull();

    latestStream().fire("open", FakeEventSource.OPEN);
    expect(screen.queryByText(NOTICE)).toBeNull();
  });
});
