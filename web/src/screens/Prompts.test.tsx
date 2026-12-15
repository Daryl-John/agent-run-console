import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Prompt } from "../api";
import Prompts from "./Prompts";

interface Call {
  method: string;
  url: string;
  body?: string;
}

interface Reply {
  status: number;
  body?: unknown;
}

const calls: Call[] = [];
let handler: (c: Call) => Promise<Reply>;

const prompt = (id: string, name: string, task: string): Prompt => ({
  id,
  name,
  task,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
});

function fakeFetch(url: string, init?: RequestInit): Promise<unknown> {
  const call: Call = { method: init?.method ?? "GET", url, body: init?.body as string | undefined };
  calls.push(call);
  return handler(call).then(({ status, body }) => {
    const text = body === undefined ? "" : typeof body === "string" ? body : JSON.stringify(body);
    return {
      ok: status >= 200 && status < 300,
      status,
      text: () => Promise.resolve(text),
      json: () => Promise.resolve(body),
    };
  });
}

beforeEach(() => {
  calls.length = 0;
  vi.stubGlobal("fetch", fakeFetch);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const ok = (body: unknown): Promise<Reply> => Promise.resolve({ status: 200, body });

describe("Prompts", () => {
  it("shows the loading state while the list is pending", () => {
    handler = () => new Promise<Reply>(() => {});
    render(<Prompts />);
    expect(screen.getByText("Loading prompts…")).not.toBeNull();
  });

  it("shows the empty state", async () => {
    handler = () => ok([]);
    render(<Prompts />);
    expect(await screen.findByText(/No prompts yet/)).not.toBeNull();
    expect(screen.getByRole("button", { name: "New prompt" })).not.toBeNull();
  });

  it("shows the error and loads the list on Retry", async () => {
    let fail = true;
    handler = () =>
      fail ? Promise.resolve({ status: 500, body: { error: "boom" } }) : ok([prompt("a", "Triage", "t")]);
    render(<Prompts />);
    expect(await screen.findByText("boom")).not.toBeNull();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("button", { name: "Triage" })).not.toBeNull();
    expect(screen.queryByText("boom")).toBeNull();
  });

  it("creates a prompt with POST", async () => {
    const created = prompt("n", "Triage", "Sort tickets");
    handler = (c) => (c.method === "POST" ? Promise.resolve({ status: 201, body: created }) : ok([]));
    render(<Prompts />);
    await screen.findByText(/No prompts yet/);
    fireEvent.click(screen.getByRole("button", { name: "New prompt" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Triage" } });
    fireEvent.change(screen.getByLabelText("Task"), { target: { value: "Sort tickets" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("button", { name: "Triage" })).not.toBeNull();
    const post = calls.find((c) => c.method === "POST");
    expect(post?.url).toBe("/api/prompts");
    expect(JSON.parse(post?.body ?? "{}")).toEqual({ name: "Triage", task: "Sort tickets" });
  });

  it("edits a prompt with PUT", async () => {
    const updated = prompt("a", "Triage v2", "New task");
    handler = (c) => (c.method === "PUT" ? ok(updated) : ok([prompt("a", "Triage", "Old task")]));
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Triage v2" } });
    fireEvent.change(screen.getByLabelText("Task"), { target: { value: "New task" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("button", { name: "Triage v2" })).not.toBeNull();
    const put = calls.find((c) => c.method === "PUT");
    expect(put?.url).toBe("/api/prompts/a");
    expect(JSON.parse(put?.body ?? "{}")).toEqual({ name: "Triage v2", task: "New task" });
  });

  it("keeps the prompt when delete is cancelled and removes it when confirmed", async () => {
    handler = (c) => (c.method === "DELETE" ? Promise.resolve({ status: 204 }) : ok([prompt("a", "Triage", "t")]));
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(screen.getByText("Delete Triage?")).not.toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByText("Delete Triage?")).toBeNull();
    expect(calls.some((c) => c.method === "DELETE")).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    fireEvent.click(within(screen.getByRole("group", { name: "Confirm delete" })).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Triage" })).toBeNull());
    expect(calls.find((c) => c.method === "DELETE")?.url).toBe("/api/prompts/a");
  });

  it("moves focus to the New prompt button after delete, and to Delete after Cancel", async () => {
    handler = (c) => (c.method === "DELETE" ? Promise.resolve({ status: 204 }) : ok([prompt("a", "Triage", "t")]));
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Delete" }));
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    fireEvent.click(within(screen.getByRole("group", { name: "Confirm delete" })).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("button", { name: "New prompt" })));
  });

  it("focuses the Name field for a new prompt", async () => {
    handler = () => ok([]);
    render(<Prompts />);
    await screen.findByText(/No prompts yet/);
    fireEvent.click(screen.getByRole("button", { name: "New prompt" }));
    expect(document.activeElement).toBe(screen.getByLabelText("Name"));
  });

  it("shows a 400 message next to the form and keeps the input", async () => {
    const msg = "invalid input: name and task are required";
    handler = (c) => (c.method === "POST" ? Promise.resolve({ status: 400, body: { error: msg } }) : ok([]));
    render(<Prompts />);
    await screen.findByText(/No prompts yet/);
    fireEvent.click(screen.getByRole("button", { name: "New prompt" }));
    fireEvent.change(screen.getByLabelText("Task"), { target: { value: "keep me" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect((await screen.findByRole("alert")).textContent).toBe(msg);
    expect((screen.getByLabelText("Task") as HTMLTextAreaElement).value).toBe("keep me");
  });
});

describe("Prompts run", () => {
  it("launches the saved prompt on the chosen models", async () => {
    handler = (c) => {
      if (c.url === "/api/launch") return Promise.resolve({ status: 201, body: { batch_id: "b", prompt_id: "p1", run_ids: ["r1", "r2"] } });
      return ok([prompt("p1", "Triage", "Do it")]);
    };
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    fireEvent.change(screen.getByLabelText("Add model"), { target: { value: "mock:b" } });
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    fireEvent.click(screen.getByRole("button", { name: "Run on 2 models" }));
    expect(await screen.findByText(/Started 2 runs/)).not.toBeNull();
    const launch = calls.find((c) => c.url === "/api/launch");
    expect(JSON.parse(launch?.body ?? "{}")).toEqual({ prompt_id: "p1", models: ["mock", "mock:b"] });
  });

  it("shows the API error when the launch is refused", async () => {
    handler = (c) => {
      if (c.url === "/api/launch") return Promise.resolve({ status: 400, body: { error: 'model "x" is not allowed' } });
      return ok([prompt("p1", "Triage", "Do it")]);
    };
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    fireEvent.click(screen.getByRole("button", { name: "Run on 1 model" }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("is not allowed"));
  });
});
