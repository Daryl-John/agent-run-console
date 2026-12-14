import { useState } from "react";
import RunDetail from "./screens/RunDetail";
import Compare from "./screens/Compare";
import Evals from "./screens/Evals";

type Tab = "runs" | "compare" | "evals";

const tabs: { id: Tab; label: string }[] = [
  { id: "runs", label: "Runs" },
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
        {tab === "compare" && <Compare />}
        {tab === "evals" && <Evals />}
      </main>
    </>
  );
}
