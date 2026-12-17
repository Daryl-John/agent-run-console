export type Source = "console" | "claude_code" | "codex";

export interface Step {
  seq: number;
  kind: "model" | "tool";
  name: string;
  input?: unknown;
  output?: unknown;
  latency_ms: number;
  tokens_in: number;
  tokens_out: number;
  error?: string;
}

export interface Run {
  id: string;
  task: string;
  source: Source;
  model: string;
  status: "running" | "passed" | "failed" | "done";
  repo?: string;
  branch?: string;
  started_at: string;
  ended_at?: string;
  eval_result?: string;
  steps?: Step[];
}

export interface Prompt {
  id: string;
  name: string;
  task: string;
  created_at: string;
  updated_at: string;
}

export type PromptInput = { name: string; task: string };

/** An HTTP failure. `message` is the API's {"error"} text when the body is JSON, else the raw body. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

async function apiError(res: Response): Promise<ApiError> {
  const text = await res.text();
  let message = text;
  try {
    const body = JSON.parse(text) as { error?: unknown };
    if (typeof body.error === "string") message = body.error;
  } catch {
    // Not JSON: keep the raw text.
  }
  return new ApiError(res.status, message);
}

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, { signal });
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
  return res.json() as Promise<T>;
}

export const listRuns = (source?: Source, signal?: AbortSignal) =>
  getJSON<Run[]>(`/api/runs${source ? `?source=${source}` : ""}`, signal);

async function sendJSON<T>(method: "POST" | "PUT", path: string, input: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
  if (!res.ok) throw await apiError(res);
  return res.json() as Promise<T>;
}

export const listPrompts = async (signal?: AbortSignal) => {
  const res = await fetch("/api/prompts", { signal });
  if (!res.ok) throw await apiError(res);
  return res.json() as Promise<Prompt[]>;
};

export const createPrompt = (input: PromptInput) => sendJSON<Prompt>("POST", "/api/prompts", input);

export const updatePrompt = (id: string, input: PromptInput) =>
  sendJSON<Prompt>("PUT", `/api/prompts/${id}`, input);

export type Sandbox = "read-only" | "workspace-write";

export interface ModelInfo {
  name: string;
  provider: string;
  enabled: boolean;
  reason?: string;
}

/** The models a launch accepts. Disabled ones need server configuration. */
export const listModels = async (signal?: AbortSignal) => {
  const res = await fetch("/api/models", { signal });
  if (!res.ok) throw await apiError(res);
  return res.json() as Promise<ModelInfo[]>;
};

export interface LaunchResult {
  batch_id: string;
  prompt_id: string;
  run_ids: string[];
}

/** Starts one run per model for a saved prompt. Accepted from the local machine only. */
export const launchPrompt = (promptId: string, models: string[], sandbox?: Sandbox) =>
  sendJSON<LaunchResult>("POST", "/api/launch", {
    prompt_id: promptId,
    models,
    ...(sandbox !== undefined && { sandbox }),
  });

export async function deletePrompt(id: string): Promise<void> {
  const res = await fetch(`/api/prompts/${id}`, { method: "DELETE" });
  if (!res.ok) throw await apiError(res);
}

export const getRun = (id: string, signal?: AbortSignal) => getJSON<Run>(`/api/runs/${id}`, signal);

/** "disconnected": the browser is retrying. "closed": it gave up and the stream must be reopened. */
export type StreamStatus = "connecting" | "open" | "disconnected" | "closed";

/** Calls onStep for every step of a run, existing ones first, then live ones. */
export function streamSteps(
  id: string,
  onStep: (s: Step) => void,
  onStatus?: (status: StreamStatus) => void,
): () => void {
  const es = new EventSource(`/api/runs/${id}/stream`);
  onStatus?.("connecting");
  es.addEventListener("open", () => onStatus?.("open"));
  es.addEventListener("error", () =>
    onStatus?.(es.readyState === EventSource.CLOSED ? "closed" : "disconnected"),
  );
  es.addEventListener("step", (e) => onStep(JSON.parse((e as MessageEvent).data) as Step));
  return () => es.close();
}

export const sourceLabel: Record<Source, string> = {
  console: "Console",
  claude_code: "Claude Code",
  codex: "Codex",
};
