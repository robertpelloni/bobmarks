import React, { useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";

// bobmarks — bookmarks manager (Standard view) with the inherited Borg
// intelligence panels behind the Full switch. The manager is the product's
// default face as of v1.3.0 (build slice 1): collections + tags + search over
// the corpus, Netscape import/export. The dual-HUD app in src/App.tsx is not
// wired into this entry — see CHANGELOG v1.3.0 for the known condition.

async function get<T>(p: string): Promise<T> {
  const r = await fetch(p);
  return r.json();
}

type NameCount = { name: string; value: number };
type BM = {
  id: number;
  url: string;
  title?: string;
  page_title?: string;
  short_description?: string;
  category?: string;
  tags?: string;
  imported_at?: string;
  research_level?: string;
};

function splitCSV(s?: string): string[] {
  if (!s) return [];
  return s.split(",").map((x) => x.trim()).filter(Boolean);
}

function Manager() {
  const [cats, setCats] = useState<NameCount[]>([]);
  const [tags, setTags] = useState<NameCount[]>([]);
  const [q, setQ] = useState("");
  const [category, setCategory] = useState("");
  const [page, setPage] = useState(1);
  const [data, setData] = useState<{ bookmarks: BM[]; total: number; pages: number }>({ bookmarks: [], total: 0, pages: 1 });
  const [importMsg, setImportMsg] = useState("");
  const [busy, setBusy] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  async function loadFacets() {
    setCats(await get<NameCount[]>("/api/analytics/categories"));
    setTags(await get<NameCount[]>("/api/analytics/tags"));
  }

  async function loadBookmarks() {
    const params = new URLSearchParams({ page: String(page), per_page: "25" });
    if (q.trim()) params.set("q", q.trim());
    if (category) params.set("category", category);
    setData(await get(`/api/bookmarks?${params.toString()}`));
  }

  useEffect(() => { loadFacets(); }, []);
  useEffect(() => { loadBookmarks(); }, [page, category]);

  async function onImportFile(e: React.ChangeEvent<HTMLInputElement>) {
    const f = e.target.files?.[0];
    if (!f) return;
    setBusy(true);
    setImportMsg("");
    try {
      const fd = new FormData();
      fd.append("file", f);
      const r = await fetch("/api/import/netscape", { method: "POST", body: fd });
      const out = await r.json();
      if (!r.ok) throw new Error(out.error || `HTTP ${r.status}`);
      setImportMsg(`Imported ${out.imported} new, ${out.duplicates} duplicates skipped (of ${out.total} in file).`);
      setPage(1);
      await loadFacets();
      await loadBookmarks();
    } catch (err: any) {
      setImportMsg(`Import failed: ${err.message || err}`);
    } finally {
      setBusy(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  }

  const chip = "px-2 py-0.5 rounded-full bg-slate-800 border border-slate-700 text-[11px] text-slate-300";

  return (
    <div className="flex gap-6 items-start">
      <aside className="w-60 shrink-0 space-y-6">
        <div>
          <h3 className="text-xs font-bold uppercase tracking-widest text-slate-400 mb-2">Collections</h3>
          <ul className="space-y-1 text-sm">
            <li>
              <button onClick={() => { setCategory(""); setPage(1); }}
                className={`w-full text-left px-2 py-1 rounded ${category === "" ? "bg-cyan-500/15 text-cyan-300" : "text-slate-300 hover:bg-slate-800"}`}>
                All bookmarks <span className="float-right text-slate-500">{data.total}</span>
              </button>
            </li>
            {cats.map((c) => (
              <li key={c.name}>
                <button onClick={() => { setCategory(c.name); setPage(1); }}
                  className={`w-full text-left px-2 py-1 rounded ${category === c.name ? "bg-cyan-500/15 text-cyan-300" : "text-slate-300 hover:bg-slate-800"}`}>
                  {c.name} <span className="float-right text-slate-500">{c.value}</span>
                </button>
              </li>
            ))}
          </ul>
        </div>
        <div>
          <h3 className="text-xs font-bold uppercase tracking-widest text-slate-400 mb-2">Tags</h3>
          <div className="flex flex-wrap gap-1.5">
            {tags.slice(0, 30).map((t) => (
              <button key={t.name} className={chip} title={`${t.value} bookmarks`}
                onClick={() => { setQ(t.name); setPage(1); loadBookmarks(); }}>
                {t.name} · {t.value}
              </button>
            ))}
          </div>
        </div>
      </aside>

      <section className="flex-1 min-w-0">
        <div className="flex gap-2 mb-3">
          <input value={q} onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { setPage(1); loadBookmarks(); } }}
            placeholder="Search URLs, titles, descriptions, tags…"
            className="flex-1 px-3 py-2 rounded-lg bg-slate-900 border border-slate-700 text-slate-100 placeholder:text-slate-500" />
          <button onClick={() => { setPage(1); loadBookmarks(); }}
            className="px-4 py-2 rounded-lg bg-cyan-600 text-white text-sm font-bold hover:bg-cyan-500">Search</button>
          {category && (
            <button onClick={() => { setCategory(""); setPage(1); }}
              className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-300 text-sm">
              Collection: {category} ✕
            </button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2 mb-4 text-sm">
          <label className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200 cursor-pointer hover:bg-slate-700">
            {busy ? "Importing…" : "Import bookmarks (.html)"}
            <input ref={fileRef} type="file" accept=".html,.htm,text/html" className="hidden" onChange={onImportFile} disabled={busy} />
          </label>
          <a href="/api/export/netscape" className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200 hover:bg-slate-700">Export (.html)</a>
          <a href="/api/export/json" className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200 hover:bg-slate-700">Export (.json)</a>
          {importMsg && <span className="text-slate-400">{importMsg}</span>}
        </div>

        <ul className="divide-y divide-slate-800">
          {data.bookmarks.map((b) => (
            <li key={b.id} className="py-3">
              <a href={b.url} target="_blank" rel="noreferrer" className="text-cyan-300 font-semibold hover:underline">
                {b.page_title || b.title || b.url}
              </a>
              <div className="text-xs text-slate-500 truncate">{b.url}</div>
              {b.short_description && b.short_description !== (b.page_title || b.title) && (
                <p className="text-sm text-slate-400 mt-1">{b.short_description}</p>
              )}
              <div className="flex flex-wrap gap-1.5 mt-1.5">
                {splitCSV(b.category).slice(0, 1).map((c) => (
                  <button key={c} className={chip} onClick={() => { setCategory(c); setPage(1); }}>{c}</button>
                ))}
                {splitCSV(b.tags).slice(0, 6).map((t) => (
                  <span key={t} className={chip}>{t}</span>
                ))}
              </div>
            </li>
          ))}
          {data.bookmarks.length === 0 && <li className="py-8 text-slate-500">No bookmarks match. Import a browser bookmark file to get started.</li>}
        </ul>

        <div className="flex items-center gap-3 mt-4 text-sm text-slate-400">
          <button disabled={page <= 1} onClick={() => setPage(page - 1)} className="px-3 py-1.5 rounded bg-slate-800 border border-slate-700 disabled:opacity-40">← Prev</button>
          <span>Page {page} of {Math.max(1, data.pages)} · {data.total} bookmarks</span>
          <button disabled={page >= data.pages} onClick={() => setPage(page + 1)} className="px-3 py-1.5 rounded bg-slate-800 border border-slate-700 disabled:opacity-40">Next →</button>
        </div>
      </section>
    </div>
  );
}

// --- Inherited Borg intelligence panels (the Full view) ---------------------

function Section(props: { title: string; tip: string; children: React.ReactNode }) {
  return (
    <div className="card" title={props.tip}>
      <h2>{props.title}</h2>
      {props.children}
    </div>
  );
}

function IntelPanels() {
  const [summary, setSummary] = useState<any>(null);
  const [status, setStatus] = useState<any>(null);
  const [timeline, setTimeline] = useState<any[]>([]);
  const [cats, setCats] = useState<NameCount[]>([]);
  const [tags, setTags] = useState<NameCount[]>([]);
  const [feed, setFeed] = useState<any[]>([]);
  const [logs, setLogs] = useState<string[]>([]);
  const [q, setQ] = useState("");
  const [results, setResults] = useState<any[]>([]);

  async function load() {
    setSummary(await get("/api/analytics/summary"));
    setStatus(await get("/api/research/status"));
    setTimeline(await get("/api/analytics/timeline"));
    setCats(await get("/api/analytics/categories"));
    setTags(await get("/api/analytics/tags"));
    setFeed(await get("/api/live-feed"));
    setLogs(await get("/api/system/logs"));
  }

  useEffect(() => { load(); }, []);

  async function post(p: string) {
    await fetch("/api/" + p, { method: "POST" });
    load();
  }

  async function search() {
    const r: any = await get("/api/bookmarks?q=" + encodeURIComponent(q) + "&per_page=10");
    setResults(r.bookmarks || []);
  }

  function bars(rows: any[], k: string, v: string) {
    const m = Math.max(...rows.map((x) => x[v]), 1);
    return rows.slice(0, 12).map((x, i) => (
      <div key={i} title={x[k] + ": " + x[v]}>
        {x[k]} ({x[v]})
        <div className="bar"><i style={{ width: (100 * x[v]) / m + "%" }} /></div>
      </div>
    ));
  }

  return (
    <div>
      <div title="Worker controls">
        <button className="btn" onClick={load} title="Reload every panel">Refresh</button>
        <button className="btn" onClick={() => post("research/start")} title="Resume research">Start Research</button>
        <button className="btn" onClick={() => post("research/stop")} title="Pause research">Stop Research</button>
        <button className="btn" onClick={() => post("bookmarks/deduplicate")} title="Run deduplication">Deduplicate</button>
        <button className="btn" onClick={() => post("categories/refresh")} title="Rebuild clusters">Refresh Categories</button>
        <span className="muted">{status ? "worker: " + status.worker_mode : "loading"}</span>
      </div>
      <div className="grid">
        <Section title="Battle cards" tip="Totals across the intel store">
          {summary ? <div>Total <b>{summary.total}</b> // Clusters <b>{summary.clusters}</b> // Pending <b>{summary.research.pending}</b> // Done <b>{summary.research.done}</b></div> : "loading"}
        </Section>
        <Section title="Timeline" tip="Harvest velocity, last 30 days">{bars(timeline, "day", "count")}</Section>
        <Section title="Categories" tip="Distribution across clusters">{bars(cats, "name", "value")}</Section>
        <Section title="Tags" tip="Top tags by count">{bars(tags, "name", "value")}</Section>
        <Section title="Live feed" tip="Newest bookmarks">
          <table><tbody>{feed.slice(0, 10).map((b: any) => <tr key={b.id}><td>{(b.page_title || b.url || "untitled").slice(0, 60)}</td></tr>)}</tbody></table>
        </Section>
        <Section title="System logs" tip="Backend lines"><pre>{logs.join("\n")}</pre></Section>
        <Section title="Search" tip="Matches URL and titles">
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="query" />
          <button className="btn" onClick={search}>Go</button>
          <table><tbody>{results.map((b: any) => <tr key={b.id}><td>{(b.url || "").slice(0, 70)}</td></tr>)}</tbody></table>
        </Section>
      </div>
    </div>
  );
}

function App() {
  const [full, setFull] = useState(false);
  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 p-6">
      <header className="flex items-baseline gap-4 mb-6">
        <h1 className="text-2xl font-black tracking-tight">bobmarks</h1>
        <span className="text-slate-500 text-sm">bookmarks manager — your library, organized</span>
        <div className="ml-auto flex rounded-lg overflow-hidden border border-slate-700 text-sm">
          <button onClick={() => setFull(false)} className={`px-3 py-1.5 ${!full ? "bg-cyan-600 text-white font-bold" : "bg-slate-900 text-slate-300"}`}>Standard</button>
          <button onClick={() => setFull(true)} className={`px-3 py-1.5 ${full ? "bg-cyan-600 text-white font-bold" : "bg-slate-900 text-slate-300"}`}>Full · Atlas intel</button>
        </div>
      </header>
      {full ? <IntelPanels /> : <Manager />}
    </div>
  );
}

createRoot(document.getElementById("root")!).render(<App />);
