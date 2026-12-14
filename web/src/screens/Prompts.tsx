import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, createPrompt, deletePrompt, listPrompts, updatePrompt, type Prompt } from "../api";

/** A prompt id, or "new" for an unsaved prompt. */
type Selection = string;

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

  const clearMessages = () => {
    setFormError(undefined);
    setActionError(undefined);
    setConfirming(false);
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
      </section>
    </div>
  );
}
