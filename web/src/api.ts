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

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, { signal });
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
  return res.json() as Promise<T>;
}

export const listRuns = (source?: Source, signal?: AbortSignal) =>
  getJSON<Run[]>(`/api/runs${source ? `?source=${source}` : ""}`, signal);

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
