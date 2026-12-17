import { useCallback, useEffect, useRef, useState } from "react";
import {
  ApiError,
  createPrompt,
  deletePrompt,
  launchPrompt,
  listModels,
  listPrompts,
  updatePrompt,
  type ModelInfo,
  type Prompt,
  type Sandbox,
} from "../api";

/** A prompt id, or "new" for an unsaved prompt. */
type Selection = string;

/** The API accepts at most this many models per launch. */
const MAX_MODELS = 4;

/** Why a model is disabled, by provider. */
const DISABLED_REASON: Record<string, string> = {
  openrouter: "needs OPENROUTER_API_KEY",
  "claude-code": "needs CONSOLE_CLAUDE_CODE=1",
  codex: "needs CONSOLE_ENABLE_CODEX=1",
};

export default function Prompts() {
  const [prompts, setPrompts] = useState<Prompt[]>();
  const [listError, setListError] = useState<string>();
  const [selected, setSelected] = useState<Selection>();
  const [name, setName] = useState("");
  const [task, setTask] = useState("");
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [formError, setFormError] = useState<string>();
  const [actionError, setActionError] = useState<string>();

  const [models, setModels] = useState<string[]>(["mock"]);
  const [modelDraft, setModelDraft] = useState("");
  const [modelList, setModelList] = useState<ModelInfo[]>();
  const [modelsError, setModelsError] = useState<string>();
  const [sandbox, setSandbox] = useState<Sandbox>("read-only");
  const [launching, setLaunching] = useState(false);
  const [launchError, setLaunchError] = useState<string>();
  const [launched, setLaunched] = useState<string>();

  const newRef = useRef<HTMLButtonElement>(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const deleteRef = useRef<HTMLButtonElement>(null);
  const [focusTarget, setFocusTarget] = useState<"new" | "name" | "delete">();

  // Moves focus once the element for the action exists, so it never falls back to the body.
  useEffect(() => {
    if (!focusTarget) return;
    const el = { new: newRef, name: nameRef, delete: deleteRef }[focusTarget].current;
    el?.focus();
    setFocusTarget(undefined);
  }, [focusTarget]);

  const load = useCallback((signal?: AbortSignal) => {
    setListError(undefined);
    return listPrompts(signal)
      .then(setPrompts)
      .catch((e: Error) => {
        if (!signal?.aborted) setListError(e.message);
      });
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    void load(ctrl.signal);
    return () => ctrl.abort();
  }, [load]);

  useEffect(() => {
    const ctrl = new AbortController();
    listModels(ctrl.signal)
      .then(setModelList)
      .catch((e: Error) => {
        if (!ctrl.signal.aborted) setModelsError(e.message);
      });
    return () => ctrl.abort();
  }, []);

  const clearMessages = () => {
    setFormError(undefined);
    setActionError(undefined);
    setConfirming(false);
    setLaunchError(undefined);
    setLaunched(undefined);
  };

  const open = (p: Prompt) => {
    clearMessages();
    setSelected(p.id);
    setName(p.name);
    setTask(p.task);
  };

  const openNew = () => {
    clearMessages();
    setSelected("new");
    setName("");
    setTask("");
    setFocusTarget("name");
  };

  const retry = () => {
    setPrompts(undefined);
    void load();
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected) return;
    setFormError(undefined);
    setActionError(undefined);
    setSaving(true);
    try {
      const saved =
        selected === "new" ? await createPrompt({ name, task }) : await updatePrompt(selected, { name, task });
      setPrompts((list) =>
        selected === "new" ? [saved, ...(list ?? [])] : (list ?? []).map((p) => (p.id === saved.id ? saved : p)),
      );
      setSelected(saved.id);
      setName(saved.name);
      setTask(saved.task);
      if (selected === "new") setFocusTarget("name");
    } catch (err) {
      if (err instanceof ApiError && err.status === 400) {
        setFormError(err.message);
      } else {
        setActionError(`Could not save: ${(err as Error).message}`);
        if (err instanceof ApiError && err.status === 404) void load();
      }
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    if (!selected || selected === "new") return;
    setActionError(undefined);
    setDeleting(true);
    try {
      await deletePrompt(selected);
      setPrompts((list) => (list ?? []).filter((p) => p.id !== selected));
      setSelected(undefined);
      setName("");
      setTask("");
      setConfirming(false);
      setFocusTarget("new");
    } catch (err) {
      setConfirming(false);
      setFocusTarget("delete");
      setActionError(`Could not delete: ${(err as Error).message}`);
      if (err instanceof ApiError && err.status === 404) void load();
    } finally {
      setDeleting(false);
    }
  };

  const addModel = () => {
    const m = modelDraft.trim();
    if (!m || modelList?.some((x) => x.name === m && !x.enabled)) return;
    if (models.includes(m)) {
      setLaunchError(`${m} is already in the list.`);
    } else if (models.length >= MAX_MODELS) {
      setLaunchError(`At most ${MAX_MODELS} models per run.`);
    } else {
      setModels([...models, m]);
      setModelDraft("");
      setLaunchError(undefined);
    }
  };

  const run = async () => {
    if (!selected || selected === "new") return;
    setLaunchError(undefined);
    setLaunched(undefined);
    setLaunching(true);
    try {
      const res = await launchPrompt(selected, models, needsSandbox ? sandbox : undefined);
      setLaunched(`Started ${res.run_ids.length} ${res.run_ids.length === 1 ? "run" : "runs"}. Open the Runs tab to follow ${res.run_ids.length === 1 ? "it" : "them"}.`);
    } catch (err) {
      setLaunchError(`Could not start: ${(err as Error).message}`);
    } finally {
      setLaunching(false);
    }
  };

  const needsSandbox = models.includes("claude-code") || models.includes("codex");
  const current = prompts?.find((p) => p.id === selected);

  return (
    <div className="split">
      <aside className="sidebar" aria-label="Saved prompts">
        <button ref={newRef} className="btn primary" onClick={openNew}>
          New prompt
        </button>
        {listError ? (
          <div role="alert">
            <p className="error">{listError}</p>
            <button className="btn" onClick={retry}>
              Retry
            </button>
          </div>
        ) : !prompts ? (
          <p className="muted">Loading prompts…</p>
        ) : prompts.length === 0 ? (
          <p className="muted">No prompts yet. Create one to save a task you can run on several models later.</p>
        ) : (
          prompts.map((p) => (
            <button
              key={p.id}
              className={p.id === selected ? "run-item selected" : "run-item"}
              aria-current={p.id === selected ? "true" : undefined}
              onClick={() => open(p)}
            >
              <span className="strong">{p.name}</span>
            </button>
          ))
        )}
      </aside>
      <section className="content">
        {!selected ? (
          <p className="muted">Select a prompt, or create a new one.</p>
        ) : (
          <form className="panel" onSubmit={save} aria-label={selected === "new" ? "New prompt" : "Edit prompt"}>
            <h1 className="editor-title">{selected === "new" ? "New prompt" : (current?.name ?? "Edit prompt")}</h1>
            <label className="field">
              Name
              <input
                ref={nameRef}
                value={name}
                maxLength={200}
                onChange={(e) => setName(e.target.value)}
                aria-describedby={formError ? "prompt-form-error" : undefined}
              />
            </label>
            <label className="field">
              Task
              <textarea
                value={task}
                onChange={(e) => setTask(e.target.value)}
                aria-describedby={formError ? "prompt-form-error" : undefined}
              />
            </label>
            {formError && (
              <p id="prompt-form-error" role="alert" className="error">
                {formError}
              </p>
            )}
            {actionError && (
              <p role="alert" className="error">
                {actionError}
              </p>
            )}
            <div className="actions">
              <button type="submit" className="btn primary" disabled={saving}>
                {saving ? "Saving…" : "Save"}
              </button>
              {selected !== "new" && !confirming && (
                <button ref={deleteRef} type="button" className="btn danger" onClick={() => setConfirming(true)}>
                  Delete
                </button>
              )}
            </div>
            {selected !== "new" && confirming && (
              <div className="actions" role="group" aria-label="Confirm delete">
                <span>Delete {current?.name ?? name}?</span>
                <button type="button" className="btn danger" disabled={deleting} onClick={() => void remove()}>
                  {deleting ? "Deleting…" : "Delete"}
                </button>
                <button type="button" className="btn" onClick={() => {
                    setConfirming(false);
                    setFocusTarget("delete");
                  }}
                >
                  Cancel
                </button>
              </div>
            )}
          </form>
        )}
        {selected && selected !== "new" && current && (
          <section className="panel run-panel" aria-label="Run this prompt">
            <h2 className="editor-title">Run</h2>
            <ul className="chips" aria-label="Models">
              {models.map((m) => (
                <li key={m} className="chip">
                  {m}
                  <button
                    type="button"
                    className="chip-x"
                    aria-label={`Remove ${m}`}
                    disabled={models.length === 1}
                    onClick={() => setModels(models.filter((x) => x !== m))}
                  >
                    ×
                  </button>
                </li>
              ))}
            </ul>
            <div className="actions">
              {modelsError ? (
                <>
                  <p role="alert" className="error">
                    Could not load models: {modelsError}
                  </p>
                  <label className="field inline">
                    Add model
                    <input
                      value={modelDraft}
                      placeholder="mock:label or ollama:name"
                      onChange={(e) => setModelDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.preventDefault();
                          addModel();
                        }
                      }}
                    />
                  </label>
                  <button type="button" className="btn" onClick={addModel}>
                    Add
                  </button>
                </>
              ) : !modelList ? (
                <p className="muted">Loading models…</p>
              ) : modelList.length === 0 ? (
                <p className="muted">No models available.</p>
              ) : (
                <>
                  <label className="field inline">
                    Add model
                    <select value={modelDraft} onChange={(e) => setModelDraft(e.target.value)}>
                      <option value="">Choose a model</option>
                      {modelList.map((m) => (
                        <option key={m.name} value={m.name} disabled={!m.enabled}>
                          {m.enabled ? m.name : `${m.name} (${m.reason ?? DISABLED_REASON[m.provider] ?? "disabled"})`}
                        </option>
                      ))}
                    </select>
                  </label>
                  <button type="button" className="btn" onClick={addModel}>
                    Add
                  </button>
                </>
              )}
            </div>
            {needsSandbox && (
              <label className="field inline">
                Sandbox
                <select value={sandbox} onChange={(e) => setSandbox(e.target.value as Sandbox)}>
                  <option value="read-only">read-only</option>
                  <option value="workspace-write">workspace-write</option>
                </select>
              </label>
            )}
            {name !== current.name || task !== current.task ? (
              <p className="muted">Save your changes to run them. Run uses the saved prompt.</p>
            ) : null}
            {launchError && (
              <p role="alert" className="error">
                {launchError}
              </p>
            )}
            {launched && <p role="status" className="success">{launched}</p>}
            <div className="actions">
              <button
                type="button"
                className="btn primary"
                disabled={launching || name !== current.name || task !== current.task}
                onClick={() => void run()}
              >
                {launching ? "Starting…" : `Run on ${models.length} ${models.length === 1 ? "model" : "models"}`}
              </button>
            </div>
          </section>
        )}
      </section>
    </div>
  );
}
