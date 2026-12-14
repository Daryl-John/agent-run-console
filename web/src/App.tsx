import { useState } from "react";
import RunDetail from "./screens/RunDetail";
import Prompts from "./screens/Prompts";
import Compare from "./screens/Compare";
import Evals from "./screens/Evals";

type Tab = "runs" | "prompts" | "compare" | "evals";

const tabs: { id: Tab; label: string }[] = [
  { id: "runs", label: "Runs" },
  { id: "prompts", label: "Prompts" },
  { id: "compare", label: "Compare (planned)" },
  { id: "evals", label: "Evals (planned)" },
];

export default function App() {
  const [tab, setTab] = useState<Tab>("runs");
  return (
    <>
      <header className="topbar">
        <strong>Run console</strong>
        <nav>
          {tabs.map((t) => (
            <button
              key={t.id}
              className={t.id === tab ? "tab active" : "tab"}
              aria-current={t.id === tab ? "page" : undefined}
              onClick={() => setTab(t.id)}
            >
              {t.label}
            </button>
          ))}
        </nav>
      </header>
      <main className="page">
        {tab === "runs" && <RunDetail />}
        {tab === "prompts" && <Prompts />}
        {tab === "compare" && <Compare />}
        {tab === "evals" && <Evals />}
      </main>
    </>
  );
}
