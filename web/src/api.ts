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

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path);
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
  return res.json() as Promise<T>;
}

export const listRuns = (source?: Source) =>
  getJSON<Run[]>(`/api/runs${source ? `?source=${source}` : ""}`);

export const getRun = (id: string) => getJSON<Run>(`/api/runs/${id}`);

/** Calls onStep for every step of a run, existing ones first, then live ones. */
export function streamSteps(id: string, onStep: (s: Step) => void): () => void {
  const es = new EventSource(`/api/runs/${id}/stream`);
  es.addEventListener("step", (e) => onStep(JSON.parse((e as MessageEvent).data) as Step));
  return () => es.close();
}

export const sourceLabel: Record<Source, string> = {
  console: "Console",
  claude_code: "Claude Code",
  codex: "Codex",
};
