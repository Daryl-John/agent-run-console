import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ModelInfo, Prompt } from "../api";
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
let modelsHandler: () => Promise<Reply>;

const allModels: ModelInfo[] = [
  { name: "mock", provider: "mock", enabled: true },
  { name: "ollama:llama3", provider: "ollama", enabled: true },
  { name: "openrouter:x/y", provider: "openrouter", enabled: false },
  { name: "claude-code", provider: "claude-code", enabled: true },
  { name: "codex", provider: "codex", enabled: false },
];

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
  return (url === "/api/models" ? modelsHandler() : handler(call)).then(({ status, body }) => {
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
  modelsHandler = () => ok(allModels);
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

const launchOk = () => Promise.resolve({ status: 201, body: { batch_id: "b", prompt_id: "p1", run_ids: ["r1"] } });

/** Serves one saved prompt and the launch endpoint. */
function serve() {
  handler = (c) => (c.url === "/api/launch" ? launchOk() : ok([prompt("p1", "Triage", "Do it")]));
}

async function openRunPanel() {
  render(<Prompts />);
  fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
  return screen.findByLabelText("Add model");
}

const launchBody = () => JSON.parse(calls.find((c) => c.url === "/api/launch")?.body ?? "{}") as Record<string, unknown>;

async function pick(name: string) {
  const select = await screen.findByLabelText("Add model");
  fireEvent.change(select, { target: { value: name } });
  fireEvent.click(screen.getByRole("button", { name: "Add" }));
}

describe("Prompts run", () => {
  it("launches the saved prompt on the chosen models", async () => {
    serve();
    await openRunPanel();
    await pick("ollama:llama3");
    fireEvent.click(screen.getByRole("button", { name: "Run on 2 models" }));
    expect(await screen.findByText(/Started 1 run/)).not.toBeNull();
    expect(launchBody()).toEqual({ prompt_id: "p1", models: ["mock", "ollama:llama3"] });
  });

  it("lists the models and disables the ones that need configuration", async () => {
    serve();
    const select = await openRunPanel();
    const options = within(select).getAllByRole("option") as HTMLOptionElement[];
    const byText = (t: string) => options.find((o) => o.textContent?.includes(t));
    expect(byText("ollama:llama3")?.disabled).toBe(false);
    expect(byText("openrouter:x/y")?.textContent).toContain("needs OPENROUTER_API_KEY");
    expect(byText("openrouter:x/y")?.disabled).toBe(true);
    expect(byText("codex")?.textContent).toContain("needs CONSOLE_ENABLE_CODEX=1");
    expect(byText("codex")?.disabled).toBe(true);
    expect(byText("claude-code")?.disabled).toBe(false);
  });

  it("does not add a disabled model", async () => {
    serve();
    await openRunPanel();
    await pick("codex");
    expect(screen.getByRole("button", { name: "Run on 1 model" })).not.toBeNull();
  });

  it("shows the server's reason for a model that needs the launch token", async () => {
    serve();
    modelsHandler = () =>
      ok(
        allModels.map((m) =>
          m.name === "claude-code" ? { ...m, enabled: false, reason: "needs CONSOLE_LAUNCH_TOKEN" } : m,
        ),
      );
    const select = await openRunPanel();
    const option = (within(select).getAllByRole("option") as HTMLOptionElement[]).find((o) =>
      o.textContent?.includes("claude-code"),
    );
    expect(option?.textContent).toContain("needs CONSOLE_LAUNCH_TOKEN");
    expect(option?.disabled).toBe(true);
    await pick("claude-code");
    expect(screen.getByRole("button", { name: "Run on 1 model" })).not.toBeNull();
  });

  it("enforces the cap of 4 models", async () => {
    serve();
    modelsHandler = () =>
      ok(["a", "b", "c", "d"].map((n) => ({ name: `ollama:${n}`, provider: "ollama", enabled: true })));
    await openRunPanel();
    await pick("ollama:a");
    await pick("ollama:b");
    await pick("ollama:c");
    await pick("ollama:d");
    expect(screen.getByRole("alert").textContent).toBe("At most 4 models per run.");
    expect(screen.getByRole("button", { name: "Run on 4 models" })).not.toBeNull();
  });

  it("shows a loading state while the model list is pending", async () => {
    serve();
    modelsHandler = () => new Promise<Reply>(() => {});
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    expect(screen.getByText("Loading models…")).not.toBeNull();
    expect(screen.queryByLabelText("Add model")).toBeNull();
  });

  it("shows an empty state for an empty model list", async () => {
    serve();
    modelsHandler = () => ok([]);
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    expect(await screen.findByText("No models available.")).not.toBeNull();
    expect(screen.queryByLabelText("Add model")).toBeNull();
  });

  it("falls back to free text when the model list fails", async () => {
    serve();
    modelsHandler = () => Promise.resolve({ status: 500, body: { error: "boom" } });
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    expect(await screen.findByText(/Could not load models: boom/)).not.toBeNull();
    const input = screen.getByLabelText("Add model");
    expect(input.tagName).toBe("INPUT");
    fireEvent.change(input, { target: { value: "mock:b" } });
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    fireEvent.click(screen.getByRole("button", { name: "Run on 2 models" }));
    expect(await screen.findByText(/Started 1 run/)).not.toBeNull();
    expect(launchBody()).toEqual({ prompt_id: "p1", models: ["mock", "mock:b"] });
  });

  it("hides the Sandbox control for mock, ollama and openrouter", async () => {
    serve();
    modelsHandler = () => ok([...allModels.slice(0, 3)].map((m) => ({ ...m, enabled: true })));
    await openRunPanel();
    expect(screen.queryByLabelText("Sandbox")).toBeNull();
    await pick("ollama:llama3");
    await pick("openrouter:x/y");
    expect(screen.queryByLabelText("Sandbox")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Run on 3 models" }));
    expect(await screen.findByText(/Started 1 run/)).not.toBeNull();
    expect(launchBody()).not.toHaveProperty("sandbox");
  });

  it("shows Sandbox for claude-code and sends the chosen value", async () => {
    serve();
    await openRunPanel();
    await pick("claude-code");
    const sandbox = screen.getByLabelText("Sandbox") as HTMLSelectElement;
    expect(sandbox.value).toBe("read-only");
    fireEvent.change(sandbox, { target: { value: "workspace-write" } });
    fireEvent.click(screen.getByRole("button", { name: "Run on 2 models" }));
    expect(await screen.findByText(/Started 1 run/)).not.toBeNull();
    expect(launchBody()).toEqual({ prompt_id: "p1", models: ["mock", "claude-code"], sandbox: "workspace-write" });
  });

  it("shows Sandbox for codex and defaults to read-only", async () => {
    serve();
    modelsHandler = () => ok(allModels.map((m) => ({ ...m, enabled: true })));
    await openRunPanel();
    await pick("codex");
    expect((screen.getByLabelText("Sandbox") as HTMLSelectElement).value).toBe("read-only");
    fireEvent.click(screen.getByRole("button", { name: "Run on 2 models" }));
    expect(await screen.findByText(/Started 1 run/)).not.toBeNull();
    expect(launchBody().sandbox).toBe("read-only");
  });

  it("shows the Sandbox control in the free-text fallback", async () => {
    serve();
    modelsHandler = () => Promise.resolve({ status: 500, body: "down" });
    render(<Prompts />);
    fireEvent.click(await screen.findByRole("button", { name: "Triage" }));
    fireEvent.change(await screen.findByLabelText("Add model"), { target: { value: "codex" } });
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.getByLabelText("Sandbox")).not.toBeNull();
  });

  it("shows the API error when the launch is refused", async () => {
    handler = (c) => {
      if (c.url === "/api/launch") return Promise.resolve({ status: 400, body: { error: 'sandbox "x" is not allowed' } });
      return ok([prompt("p1", "Triage", "Do it")]);
    };
    await openRunPanel();
    fireEvent.click(screen.getByRole("button", { name: "Run on 1 model" }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("is not allowed"));
  });
});
