import { useEffect, useMemo, useState } from "react";
import { getRun, listRuns, sourceLabel, streamSteps, type Run, type Source, type Step } from "../api";

export default function RunDetail() {
  const [source, setSource] = useState<Source | "">("");
  const [runs, setRuns] = useState<Run[]>([]);
  const [selectedId, setSelectedId] = useState<string>();
  const [run, setRun] = useState<Run>();
  const [steps, setSteps] = useState<Step[]>([]);
  const [selectedSeq, setSelectedSeq] = useState<number>();
  const [error, setError] = useState<string>();

  useEffect(() => {
    listRuns(source || undefined)
      .then((r) => {
        setRuns(r);
        setSelectedId((id) => id ?? r[0]?.id);
      })
      .catch((e: Error) => setError(e.message));
  }, [source]);

  useEffect(() => {
    if (!selectedId) return;
    setSteps([]);
    getRun(selectedId).then(setRun).catch((e: Error) => setError(e.message));
    return streamSteps(selectedId, (s) =>
      setSteps((prev) => (prev.some((p) => p.seq === s.seq) ? prev : [...prev, s])),
    );
  }, [selectedId]);

  const totals = useMemo(() => {
    const ms = steps.reduce((a, s) => a + s.latency_ms, 0);
    const tokens = steps.reduce((a, s) => a + s.tokens_in + s.tokens_out, 0);
    const errors = steps.filter((s) => s.error).length;
    return { ms, tokens, errors };
  }, [steps]);

  const selected = steps.find((s) => s.seq === selectedSeq);
  let offset = 0;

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
        {runs.length === 0 && <p className="muted">No runs yet. Start one with the runner.</p>}
        {runs.map((r) => (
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
        {error && <p className="error">{error}</p>}
        {run && (
          <>
            <div>
              <h1>{run.task}</h1>
              <p className="muted">
                {sourceLabel[run.source]} · {run.model} · {run.status}
                {run.repo ? ` · ${run.repo}${run.branch ? `@${run.branch}` : ""}` : ""}
              </p>
            </div>
            <div className="cards">
              <Card label="Duration" value={`${(totals.ms / 1000).toFixed(1)} s`} />
              <Card label="Tokens" value={totals.tokens.toLocaleString()} />
              <Card label="Steps" value={String(steps.length)} />
              <Card label="Errors" value={String(totals.errors)} />
            </div>
            <div className="panel">
              <h2>Timeline</h2>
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
                    <span>{s.kind === "model" ? "■" : "▲"}</span>
                    <span className={s.kind === "tool" ? "mono" : ""}>{s.name}</span>
                    <span className="track">
                      <span className="bar" style={{ marginLeft: `${left}%`, width: `${width}%` }} />
                    </span>
                    <span className="muted right">{(s.latency_ms / 1000).toFixed(1)} s</span>
                  </button>
                );
              })}
            </div>
            {selected && (
              <div className="panel">
                <h2>
                  Step {selected.seq}: {selected.name}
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

function Card({ label, value }: { label: string; value: string }) {
  return (
    <div className="card">
      <div className="muted small">{label}</div>
      <div className="metric">{value}</div>
    </div>
  );
}

function Json({ label, value }: { label: string; value: unknown }) {
  return (
    <div>
      <div className="muted small">{label}</div>
      <pre>{value === undefined ? "—" : JSON.stringify(value, null, 2)}</pre>
    </div>
  );
}
