import { useEffect, useMemo, useRef, useState } from "react";
import { getRun, listRuns, sourceLabel, streamSteps, type Run, type StreamStatus, type Source, type Step } from "../api";

const POLL_MS = 5000;

export default function RunDetail() {
  const [source, setSource] = useState<Source | "">("");
  const [runs, setRuns] = useState<Run[]>();
  const [selectedId, setSelectedId] = useState<string>();
  const [run, setRun] = useState<Run>();
  const [steps, setSteps] = useState<Step[]>([]);
  const [selectedSeq, setSelectedSeq] = useState<number>();
  const [listError, setListError] = useState<string>();
  const [runError, setRunError] = useState<string>();
  const [streamStatus, setStreamStatus] = useState<StreamStatus>("connecting");
  const [reconnects, setReconnects] = useState(0);
  const pollFailed = useRef(false);

  useEffect(() => {
    let ctrl: AbortController | undefined;
    const load = () => {
      ctrl?.abort();
      const c = new AbortController();
      ctrl = c;
      listRuns(source || undefined, c.signal)
        .then((r) => {
          setRuns(r);
          setListError(undefined);
          // Through a proxy an open stream can hang without an error event when the API dies,
          // so reopen it on the first successful poll after a failed one.
          if (pollFailed.current) setReconnects((n) => n + 1);
          pollFailed.current = false;
          setSelectedId((id) => (id && r.some((x) => x.id === id) ? id : r[0]?.id));
        })
        .catch((e: Error) => {
          if (c.signal.aborted) return;
          pollFailed.current = true;
          setListError(e.message);
        });
    };
    setRuns(undefined);
    setListError(undefined);
    pollFailed.current = false;
    load();
    const timer = setInterval(load, POLL_MS);
    return () => {
      clearInterval(timer);
      ctrl?.abort();
    };
  }, [source]);

  useEffect(() => {
    setRun(undefined);
    setSteps([]);
    setSelectedSeq(undefined);
    setRunError(undefined);
    if (!selectedId) return;
    const ctrl = new AbortController();
    getRun(selectedId, ctrl.signal)
      .then((r) => {
        setRun(r);
        setRunError(undefined);
      })
      .catch((e: Error) => {
        if (!ctrl.signal.aborted) setRunError(e.message);
      });
    return () => ctrl.abort();
  }, [selectedId]);

  useEffect(() => {
    if (!selectedId) return;
    return streamSteps(
      selectedId,
      (s) => setSteps((prev) => (prev.some((p) => p.seq === s.seq) ? prev : [...prev, s])),
      setStreamStatus,
    );
  }, [selectedId, reconnects]);

  // A closed stream does not retry by itself: reopen it once a poll shows the API is back.
  // Depends only on [runs]: every successful poll sets a new array; a status change alone must not reopen it.
  useEffect(() => {
    if (streamStatus === "closed" && runs?.some((r) => r.id === selectedId)) {
      setReconnects((n) => n + 1);
    }
  }, [runs]);

  const totals = useMemo(() => {
    const ms = steps.reduce((a, s) => a + s.latency_ms, 0);
    const tokens = steps.reduce((a, s) => a + s.tokens_in + s.tokens_out, 0);
    const errors = steps.filter((s) => s.error).length;
    return { ms, tokens, errors };
  }, [steps]);

  // The polled list entry is fresher than `run`, which is fetched once on selection.
  const live = runs?.find((r) => r.id === selectedId) ?? run;
  const evalResult = live?.eval_result || "—";

  const cost = useMemo(() => runCost(steps), [steps]);
  const selected = steps.find((s) => s.seq === selectedSeq);
  let offset = 0;
  const promptCount = steps.filter(isPrompt).length;

  return (
    <div className="split">
      <aside className="sidebar">
        <label className="field">
          Source
          <select value={source} onChange={(e) => setSource(e.target.value as Source | "")}>
            <option value="">All</option>
            <option value="console">Console</option>
            <option value="claude_code">Claude Code</option>
            <option value="codex">Codex</option>
          </select>
        </label>
        {listError && <p className="error">{listError}</p>}
        {!runs && !listError && <p className="muted">Loading runs…</p>}
        {runs?.length === 0 && <p className="muted">No runs yet. Start one with the runner.</p>}
        {runs?.map((r) => (
          <button
            key={r.id}
            className={r.id === selectedId ? "run-item selected" : "run-item"}
            onClick={() => setSelectedId(r.id)}
          >
            <span className="strong">{r.task}</span>
            <span className="muted small">
              {sourceLabel[r.source]} · {r.model} · {r.status}
            </span>
          </button>
        ))}
      </aside>

      <section className="content">
        {!selectedId && <p className="muted">Select a run.</p>}
        {selectedId && runError && <p className="error">{runError}</p>}
        {selectedId && !run && !runError && <p className="muted">Loading run…</p>}
        {selectedId && (listError || streamStatus === "disconnected" || streamStatus === "closed") && (
          <p className="error">Live stream disconnected. Reconnecting…</p>
        )}
        {run && (
          <>
            <div>
              <h1>{run.task}</h1>
              <p className="muted">
                {sourceLabel[run.source]} · {run.model} · {live?.status ?? run.status}
                {run.repo ? ` · ${run.repo}${run.branch ? `@${run.branch}` : ""}` : ""}
              </p>
            </div>
            <div className="cards">
              <Card label="Eval" value={evalResult} error={evalResult === "fail"} />
              <Card label="Duration" value={`${(totals.ms / 1000).toFixed(1)} s`} />
              <Card label="Tokens" value={totals.tokens.toLocaleString()} />
              <Card
                label="Steps"
                value={String(steps.length)}
                note={promptCount > 0 ? `${promptCount} ${promptCount === 1 ? "prompt" : "prompts"}` : undefined}
              />
              <Card label="Errors" value={String(totals.errors)} />
              {cost !== undefined && <Card label="Cost" value={`$${cost.toFixed(4)}`} />}
            </div>
            <div className="panel">
              <h2>Timeline</h2>
              {steps.length === 0 && <p className="muted">No steps yet.</p>}
              {steps.map((s) => {
                const left = totals.ms ? (offset / totals.ms) * 100 : 0;
                const width = totals.ms ? Math.max((s.latency_ms / totals.ms) * 100, 1) : 0;
                offset += s.latency_ms;
                return (
                  <button
                    key={s.seq}
                    className={`step ${s.error ? "err" : ""} ${s.seq === selectedSeq ? "selected" : ""}`}
                    onClick={() => setSelectedSeq(s.seq)}
                  >
                    {isPrompt(s) ? (
                      <span aria-hidden="true">»</span>
                    ) : (
                      <span>{s.kind === "model" ? "■" : "▲"}</span>
                    )}
                    <span className={s.kind === "tool" ? "mono" : ""}>{isPrompt(s) ? "Prompt" : s.name}</span>
                    <span className="track">
                      <span className="bar" style={{ marginLeft: `${left}%`, width: `${width}%` }} />
                    </span>
                    <span className="muted right">{isPrompt(s) ? "—" : `${(s.latency_ms / 1000).toFixed(1)} s`}</span>
                  </button>
                );
              })}
            </div>
            {selected && (
              <div className="panel">
                <h2>
                  Step {selected.seq}: {isPrompt(selected) ? "Prompt (user_prompt)" : selected.name}
                </h2>
                {selected.error && <p className="error">{selected.error}</p>}
                <div className="cols">
                  <Json label="Input" value={selected.input} />
                  <Json label="Output" value={selected.output} />
                </div>
              </div>
            )}
          </>
        )}
      </section>
    </div>
  );
}

/** The last result step's total_cost_usd, when the runner recorded a number. */
function runCost(steps: Step[]): number | undefined {
  let cost: number | undefined;
  for (const s of steps) {
    if (s.kind !== "model" || s.name !== "result") continue;
    if (typeof s.output !== "object" || s.output === null) continue;
    const v = (s.output as Record<string, unknown>).total_cost_usd;
    if (typeof v === "number" && Number.isFinite(v)) cost = v;
  }
  return cost;
}

function isPrompt(s: Step): boolean {
  return s.kind === "model" && s.name === "user_prompt";
}

function Card({ label, value, error, note }: { label: string; value: string; error?: boolean; note?: string }) {
  return (
    <div className="card">
      <div className="muted small">{label}</div>
      <div className={error ? "metric error" : "metric"}>{value}</div>
      {note && <div className="muted small">{note}</div>}
    </div>
  );
}

const TRUNCATED = /\n(\[truncated: \d+ chars, showing first \d+\])$/;

// Decodes the JSON string prefix the hook cut at an arbitrary character.
function decodePrefix(prefix: string): string {
  if (!prefix.startsWith('"')) return prefix;
  const body = prefix.slice(1);
  for (let drop = 0; drop <= 6 && drop <= body.length; drop++) {
    try {
      return JSON.parse(`"${body.slice(0, body.length - drop)}"`) as string;
    } catch {
      // an escape may be cut in half: drop a trailing character and retry
    }
  }
  return prefix;
}

function formatValue(value: unknown): string {
  if (value === undefined) return "—";
  if (typeof value === "string") {
    const m = TRUNCATED.exec(value);
    if (!m) return value;
    return `${decodePrefix(value.slice(0, m.index))}\n${m[1]}`;
  }
  return JSON.stringify(value, null, 2);
}

function Json({ label, value }: { label: string; value: unknown }) {
  return (
    <div>
      <div className="muted small">{label}</div>
      <pre className="value">{formatValue(value)}</pre>
    </div>
  );
}
