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

type HL = { id: number; bookmark_id: number; text: string; note: string; created_at: string };

function HighlightPanel({ bookmarkId }: { bookmarkId: number }) {
  const [items, setItems] = useState<HL[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [text, setText] = useState("");
  const [note, setNote] = useState("");

  async function load() {
    const r: any = await get(`/api/bookmarks/${bookmarkId}/highlights`);
    setItems(r.highlights || []);
    setLoaded(true);
  }
  useEffect(() => { load(); }, []);

  async function add() {
    if (!text.trim()) return;
    await fetch(`/api/bookmarks/${bookmarkId}/highlights`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ text: text.trim(), note: note.trim() }),
    });
    setText(""); setNote("");
    load();
  }

  async function del(id: number) {
    await fetch(`/api/highlights/${id}`, { method: "DELETE" });
    load();
  }

  if (!loaded) return <div className="text-xs text-slate-500 mt-2">Loading highlights…</div>;
  return (
    <div className="mt-2 ml-1 space-y-2">
      {items.map((h) => (
        <div key={h.id} className="border-l-2 border-amber-500/60 pl-3 py-0.5">
          <span className="text-sm text-slate-200">{h.text}</span>
          {h.note && <span className="text-xs text-slate-500"> — {h.note}</span>}
          <button onClick={() => del(h.id)} className="ml-2 text-xs text-slate-500 hover:text-red-400" title="Delete highlight">✕</button>
        </div>
      ))}
      <div className="flex gap-2">
        <input value={text} onChange={(e) => setText(e.target.value)} placeholder="Add a highlight…"
          className="flex-1 px-2 py-1 rounded bg-slate-900 border border-slate-700 text-sm text-slate-100 placeholder:text-slate-500" />
        <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="Note (optional)"
          className="w-36 px-2 py-1 rounded bg-slate-900 border border-slate-700 text-sm text-slate-100 placeholder:text-slate-500" />
        <button onClick={add} className="px-3 py-1 rounded bg-amber-600/80 text-white text-sm font-bold hover:bg-amber-500">Add</button>
      </div>
    </div>
  );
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
  const [captureUrl, setCaptureUrl] = useState("");
  const [captureMsg, setCaptureMsg] = useState("");
  const [expandedId, setExpandedId] = useState<number | null>(null);
  const [manage, setManage] = useState(false);
  const [selCol, setSelCol] = useState("");
  const [colNew, setColNew] = useState("");
  const [colMerge, setColMerge] = useState("");
  const [selTag, setSelTag] = useState("");
  const [tagNew, setTagNew] = useState("");
  const [tagMerge, setTagMerge] = useState("");
  const [manageMsg, setManageMsg] = useState("");
  const [smartLists, setSmartLists] = useState<{ id: number; name: string; query: string; category: string }[]>([]);
  const [smartListName, setSmartListName] = useState("");
  const [smartListMsg, setSmartListMsg] = useState("");
  const [similarSeed, setSimilarSeed] = useState<BM | null>(null);
  const [similarRows, setSimilarRows] = useState<{ bookmarks: BM[]; scores: number[] }>({ bookmarks: [], scores: [] });
  const [similarMsg, setSimilarMsg] = useState("");
  const [lc, setLc] = useState<any>(null);
  const [deadMode, setDeadMode] = useState(false);
  const [deadRows, setDeadRows] = useState<any[]>([]);
  const syncFileRef = useRef<HTMLInputElement>(null);
  const [syncFile, setSyncFile] = useState<File | null>(null);
  const [syncPreview, setSyncPreview] = useState<any>(null);
  const [syncArchive, setSyncArchive] = useState(false);
  const [syncMsg, setSyncMsg] = useState("");

  async function runSync(dryRun: boolean) {
    if (!syncFile) return;
    const fd = new FormData();
    fd.append("file", syncFile);
    if (dryRun) fd.append("dry_run", "1");
    if (!dryRun && syncArchive) fd.append("on_missing", "archive");
    setSyncMsg("");
    try {
      const r = await fetch("/api/sync/netscape", { method: "POST", body: fd });
      const out = await r.json();
      if (!r.ok) throw new Error(out.error || `HTTP ${r.status}`);
      if (dryRun) {
        setSyncPreview(out);
      } else {
        setSyncPreview(null);
        setSyncMsg(`Sync applied: ${out.added} added · ${out.revived} revived · ${out.present} already present · ${out.missing_archived} archived as missing.`);
        setPage(1);
        await loadFacets();
        await loadBookmarks();
      }
    } catch (e: any) {
      setSyncMsg(`Sync failed: ${e.message || e}`);
    }
  }

  async function pollLinkCheck() {
    for (;;) {
      const st: any = await get("/api/linkcheck/status");
      setLc(st);
      if (!st.run?.running) break;
      await new Promise((r) => setTimeout(r, 2000));
    }
  }

  async function startLinkCheck() {
    const r = await fetch("/api/linkcheck/start", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ limit: 500, timeout_ms: 6000, concurrency: 12 }),
    });
    if (r.status === 409) { pollLinkCheck(); return; }
    if (!r.ok) { setLc({ error: `start failed: HTTP ${r.status}` }); return; }
    pollLinkCheck();
  }

  async function showDead() {
    const out: any = await get("/api/linkcheck/dead?limit=200");
    setDeadRows(out.dead || []);
    setDeadMode(true);
  }

  async function orgPost(path: string, payload: any) {
    const r = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) });
    const out = await r.json();
    if (!r.ok) throw new Error(out.error || `HTTP ${r.status}`);
    return out;
  }

  async function applyOrg(kind: "collections" | "tags", op: "rename" | "merge", from: string, to: string) {
    if (!from || !to) return;
    try {
      const out = await orgPost(`/api/${kind}/${op}`, op === "rename" ? { from, to } : { from, into: to });
      setManageMsg(`${op === "rename" ? "Renamed" : "Merged"} ${from} → ${to}: ${out.bookmarks_updated} bookmarks updated.`);
      setCategory(""); setPage(1);
      await loadFacets();
      await loadBookmarks();
    } catch (e: any) {
      setManageMsg(`Failed: ${e.message || e}`);
    }
  }

  async function onCapture() {
    const url = captureUrl.trim();
    if (!url) return;
    setCaptureMsg("");
    try {
      const r = await fetch("/api/capture", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url, channel: "page", collection: category || undefined }),
      });
      const out = await r.json();
      if (!r.ok) throw new Error(out.error || `HTTP ${r.status}`);
      setCaptureMsg(out.status === "created"
        ? `Saved${out.metadata_fetch ? " (title & description fetched)" : ""}.`
        : "Already in your library.");
      if (out.status === "created") {
        setCaptureUrl("");
        setPage(1);
        await loadFacets();
        await loadBookmarks();
      }
    } catch (e: any) {
      setCaptureMsg(`Capture failed: ${e.message || e}`);
    }
  }

  async function loadFacets() {
    setCats(await get<NameCount[]>("/api/analytics/categories"));
    setTags(await get<NameCount[]>("/api/analytics/tags"));
  }

  async function loadBookmarks(overrides?: { q?: string; category?: string; page?: number }) {
    const qq = overrides?.q ?? q;
    const cat = overrides?.category ?? category;
    const pg = overrides?.page ?? page;
    const params = new URLSearchParams({ page: String(pg), per_page: "25" });
    if (qq.trim()) params.set("q", qq.trim());
    if (cat) params.set("category", cat);
    setData(await get(`/api/bookmarks?${params.toString()}`));
  }

  async function loadSmartLists() {
    try {
      setSmartLists(await get<{ id: number; name: string; query: string; category: string }[]>("/api/smart-lists"));
    } catch {
      setSmartLists([]);
    }
  }

  async function saveSmartList() {
    const name = smartListName.trim();
    if (!name) { setSmartListMsg("Name the list first."); return; }
    setSmartListMsg("");
    try {
      const r = await fetch("/api/smart-lists", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name, query: q, category }),
      });
      const out = await r.json();
      if (!r.ok) throw new Error(out.error || `HTTP ${r.status}`);
      setSmartListName("");
      setSmartListMsg(`Saved “${name}”.`);
      await loadSmartLists();
    } catch (e: any) {
      setSmartListMsg(`Save failed: ${e.message || e}`);
    }
  }

  function applySmartList(sl: { query: string; category: string }) {
    setQ(sl.query);
    setCategory(sl.category);
    setPage(1);
    // Pass overrides — setState is async and loadBookmarks closes over state.
    loadBookmarks({ q: sl.query, category: sl.category, page: 1 });
  }

  async function deleteSmartList(id: number) {
    setSmartListMsg("");
    try {
      const r = await fetch(`/api/smart-lists/${id}`, { method: "DELETE" });
      const out = await r.json();
      if (!r.ok) throw new Error(out.error || `HTTP ${r.status}`);
      await loadSmartLists();
    } catch (e: any) {
      setSmartListMsg(`Delete failed: ${e.message || e}`);
    }
  }

  useEffect(() => { loadSmartLists(); }, []);

  async function showSimilar(b: BM) {
    setSimilarMsg("");
    setSimilarSeed(b);
    setSimilarRows({ bookmarks: [], scores: [] });
    try {
      const r = await fetch(`/api/bookmarks/${b.id}/similar`);
      const out = await r.json();
      if (!r.ok) {
        setSimilarMsg(out.code === "no_embedding"
          ? "This bookmark has no embedding yet — similar search needs one."
          : (out.error || `HTTP ${r.status}`));
        return;
      }
      setSimilarRows({ bookmarks: out.bookmarks || [], scores: out.scores || [] });
    } catch (e: any) {
      setSimilarMsg(`Similar failed: ${e.message || e}`);
    }
  }

  function clearSimilar() {
    setSimilarSeed(null);
    setSimilarRows({ bookmarks: [], scores: [] });
    setSimilarMsg("");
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
          <h3 className="text-xs font-bold uppercase tracking-widest text-slate-400 mb-2">
            Collections
            <button onClick={() => setManage(!manage)} className="ml-2 normal-case tracking-normal text-cyan-400 hover:underline">
              {manage ? "done" : "manage"}
            </button>
          </h3>
          <ul className="space-y-1 text-sm">
            <li>
              <button onClick={() => { setCategory(""); setPage(1); }}
                className={`w-full text-left px-2 py-1 rounded ${category === "" ? "bg-cyan-500/15 text-cyan-300" : "text-slate-300 hover:bg-slate-800"}`}>
                All bookmarks <span className="float-right text-slate-500">{data.total}</span>
              </button>
            </li>
            {cats.map((c) => (
              <li key={c.name}>
                <button onClick={() => { if (manage) { setSelCol(c.name); setColNew(c.name); } else { setCategory(c.name); setPage(1); } }}
                  className={`w-full text-left px-2 py-1 rounded ${(manage ? selCol === c.name : category === c.name) ? "bg-cyan-500/15 text-cyan-300" : "text-slate-300 hover:bg-slate-800"}`}>
                  {c.name} <span className="float-right text-slate-500">{c.value}</span>
                </button>
              </li>
            ))}
          </ul>
          {manage && selCol && (
            <div className="mt-3 space-y-2 text-sm bg-slate-900 border border-slate-800 rounded-lg p-3">
              <div className="text-slate-400">Collection <b className="text-slate-200">{selCol}</b></div>
              <div className="flex gap-1.5">
                <input value={colNew} onChange={(e) => setColNew(e.target.value)} placeholder="New name"
                  className="flex-1 min-w-0 px-2 py-1 rounded bg-slate-950 border border-slate-700 text-slate-100" />
                <button onClick={() => applyOrg("collections", "rename", selCol, colNew.trim())}
                  className="px-2 py-1 rounded bg-cyan-600 text-white font-bold">Rename</button>
              </div>
              <div className="flex gap-1.5">
                <select value={colMerge} onChange={(e) => setColMerge(e.target.value)}
                  className="flex-1 min-w-0 px-2 py-1 rounded bg-slate-950 border border-slate-700 text-slate-100">
                  <option value="">Merge into…</option>
                  {cats.filter((c) => c.name !== selCol).map((c) => <option key={c.name} value={c.name}>{c.name}</option>)}
                </select>
                <button onClick={() => applyOrg("collections", "merge", selCol, colMerge)}
                  className="px-2 py-1 rounded bg-slate-700 text-white font-bold">Merge</button>
              </div>
            </div>
          )}
        </div>
        <div>
          <h3 className="text-xs font-bold uppercase tracking-widest text-slate-400 mb-2">Tags</h3>
          <div className="flex flex-wrap gap-1.5">
            {tags.slice(0, 30).map((t) => (
              <button key={t.name} className={chip} title={`${t.value} bookmarks`}
                onClick={() => { if (manage) { setSelTag(t.name); setTagNew(t.name); } else { setQ(t.name); setPage(1); loadBookmarks(); } }}>
                {t.name} · {t.value}
              </button>
            ))}
          </div>
          {manage && selTag && (
            <div className="mt-3 space-y-2 text-sm bg-slate-900 border border-slate-800 rounded-lg p-3">
              <div className="text-slate-400">Tag <b className="text-slate-200">{selTag}</b></div>
              <div className="flex gap-1.5">
                <input value={tagNew} onChange={(e) => setTagNew(e.target.value)} placeholder="New name"
                  className="flex-1 min-w-0 px-2 py-1 rounded bg-slate-950 border border-slate-700 text-slate-100" />
                <button onClick={() => applyOrg("tags", "rename", selTag, tagNew.trim())}
                  className="px-2 py-1 rounded bg-cyan-600 text-white font-bold">Rename</button>
              </div>
              <div className="flex gap-1.5">
                <select value={tagMerge} onChange={(e) => setTagMerge(e.target.value)}
                  className="flex-1 min-w-0 px-2 py-1 rounded bg-slate-950 border border-slate-700 text-slate-100">
                  <option value="">Merge into…</option>
                  {tags.filter((t) => t.name !== selTag).map((t) => <option key={t.name} value={t.name}>{t.name}</option>)}
                </select>
                <button onClick={() => applyOrg("tags", "merge", selTag, tagMerge)}
                  className="px-2 py-1 rounded bg-slate-700 text-white font-bold">Merge</button>
              </div>
            </div>
          )}
          {manage && manageMsg && <div className="mt-3 text-xs text-slate-400">{manageMsg}</div>}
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

        <div className="flex flex-wrap items-center gap-2 mb-3 text-sm">
          <span className="text-slate-400">Smart lists</span>
          {smartLists.length === 0 && <span className="text-slate-600">none yet — search above, then save</span>}
          {smartLists.map((sl) => (
            <span key={sl.id} className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-slate-800 border border-slate-700 text-slate-200"
              title={`query: ${sl.query || "(any)"} · collection: ${sl.category || "(all)"}`}>
              <button onClick={() => applySmartList(sl)} className="hover:text-cyan-300">{sl.name}</button>
              <button onClick={() => deleteSmartList(sl.id)} className="text-slate-500 hover:text-red-400" title={`Delete smart list “${sl.name}”`}>✕</button>
            </span>
          ))}
          <input value={smartListName} onChange={(e) => setSmartListName(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") saveSmartList(); }}
            placeholder="Name this search…"
            className="px-2 py-1 rounded bg-slate-900 border border-slate-700 text-slate-100 placeholder:text-slate-500 w-40" />
          <button onClick={saveSmartList} title="Save the current search text and collection as a named list"
            className="px-3 py-1 rounded bg-slate-800 border border-slate-700 text-slate-200 hover:bg-slate-700">Save search</button>
          {smartListMsg && <span className="text-slate-400">{smartListMsg}</span>}
        </div>

        <div className="flex gap-2 mb-3">
          <input value={captureUrl} onChange={(e) => setCaptureUrl(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") onCapture(); }}
            placeholder="Save a page: paste a URL and press Enter (title & description are fetched for you)"
            className="flex-1 px-3 py-2 rounded-lg bg-slate-900 border border-cyan-900 text-slate-100 placeholder:text-slate-500" />
          <button onClick={onCapture} className="px-4 py-2 rounded-lg bg-cyan-600 text-white text-sm font-bold hover:bg-cyan-500">Save</button>
          {captureMsg && <span className="self-center text-sm text-slate-400">{captureMsg}</span>}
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

        <div className="flex flex-wrap items-center gap-2 mb-4 text-sm">
          <label className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200 cursor-pointer hover:bg-slate-700">
            {syncFile ? `Sync file: ${syncFile.name}` : "Choose browser export to sync…"}
            <input ref={syncFileRef} type="file" accept=".html,.htm" className="hidden"
              onChange={(e) => { setSyncFile(e.target.files?.[0] || null); setSyncPreview(null); }} />
          </label>
          <button onClick={() => runSync(true)} disabled={!syncFile}
            className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200 hover:bg-slate-700 disabled:opacity-40">
            Preview sync
          </button>
          {syncPreview && (
            <>
              <span className="text-slate-300">
                Would add {syncPreview.added} · revive {syncPreview.revived} · {syncPreview.present} present · {syncPreview.missing} in your library but not in this file
              </span>
              <label className="flex items-center gap-1.5 text-slate-300">
                <input type="checkbox" checked={syncArchive} onChange={(e) => setSyncArchive(e.target.checked)} />
                Archive the missing ones
              </label>
              <button onClick={() => runSync(false)} className="px-3 py-2 rounded-lg bg-cyan-600 text-white font-bold hover:bg-cyan-500">
                Apply sync
              </button>
            </>
          )}
          {syncMsg && <span className="text-slate-400">{syncMsg}</span>}
        </div>

        <div className="flex flex-wrap items-center gap-2 mb-4 text-sm">
          <button onClick={startLinkCheck} disabled={lc?.run?.running}
            className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200 hover:bg-slate-700 disabled:opacity-50">
            {lc?.run?.running ? `Checking… ${lc.run.checked}/${lc.run.total}` : "Check links (first 500)"}
          </button>
          <button onClick={showDead} className="px-3 py-2 rounded-lg bg-slate-800 border border-slate-700 text-slate-200 hover:bg-slate-700">
            Show dead links{lc?.stored?.dead ? ` (${lc.stored.dead})` : ""}
          </button>
          {deadMode && (
            <button onClick={() => setDeadMode(false)} className="px-3 py-2 rounded-lg bg-cyan-600 text-white font-bold">← Back to library</button>
          )}
          {lc && !lc.run?.running && lc.run?.checked > 0 && (
            <span className="text-slate-400">Last run: {lc.run.alive} alive · {lc.run.dead} dead · {lc.run.errors} unreachable/other</span>
          )}
          {lc?.error && <span className="text-red-400">{lc.error}</span>}
        </div>

        {deadMode ? (
          <ul className="divide-y divide-slate-800">
            {deadRows.map((d) => (
              <li key={d.id} className="py-3">
                <a href={d.url} target="_blank" rel="noreferrer" className="text-red-300 font-semibold hover:underline">{d.title || d.url}</a>
                <span className="ml-2 text-xs px-2 py-0.5 rounded-full bg-red-950 border border-red-800 text-red-300">HTTP {d.http_code}</span>
                <div className="text-xs text-slate-500 truncate">{d.url}</div>
                <div className="text-xs text-slate-600">confirmed dead · checked {d.checked_at}</div>
              </li>
            ))}
            {deadRows.length === 0 && <li className="py-8 text-slate-500">No confirmed-dead links yet. Run a check first — only 404/410 count as dead; unreachable sites are reported separately.</li>}
          </ul>
        ) : (
        <>
        {similarSeed && (
          <div className="flex items-center justify-between px-1 py-2 mb-2 rounded-lg bg-cyan-500/10 border border-cyan-700/40 text-sm">
            <span className="text-slate-200">
              More like this — <b>{similarSeed.page_title || similarSeed.title || similarSeed.url}</b>
              {similarRows.bookmarks.length > 0 && <span className="text-slate-400"> · {similarRows.bookmarks.length} neighbors (cosine)</span>}
            </span>
            <button onClick={clearSimilar} className="px-2 py-0.5 rounded bg-slate-800 border border-slate-700 text-slate-300 hover:bg-slate-700">Clear</button>
          </div>
        )}
        {similarMsg && <div className="mb-2 text-sm text-amber-300">{similarMsg}</div>}
        <ul className="divide-y divide-slate-800">
          {(similarSeed ? similarRows.bookmarks : data.bookmarks).map((b, i) => (
            <li key={b.id} className="py-3">
              <a href={b.url} target="_blank" rel="noreferrer" className="text-cyan-300 font-semibold hover:underline">
                {b.page_title || b.title || b.url}
              </a>
              <div className="text-xs text-slate-500 truncate">{b.url}</div>
              {b.short_description && b.short_description !== (b.page_title || b.title) && (
                <p className="text-sm text-slate-400 mt-1">{b.short_description}</p>
              )}
              <div className="flex flex-wrap gap-1.5 mt-1.5 items-center">
                {similarSeed && typeof similarRows.scores[i] === "number" && (
                  <span className={chip} title="cosine similarity to the seed bookmark">cos {similarRows.scores[i].toFixed(3)}</span>
                )}
                {splitCSV(b.category).slice(0, 1).map((c) => (
                  <button key={c} className={chip} onClick={() => { setCategory(c); setPage(1); }}>{c}</button>
                ))}
                {splitCSV(b.tags).slice(0, 6).map((t) => (
                  <span key={t} className={chip}>{t}</span>
                ))}
                <button onClick={() => setExpandedId(expandedId === b.id ? null : b.id)}
                  className="text-[11px] text-amber-400/90 hover:underline ml-1">
                  {expandedId === b.id ? "▾ Highlights" : "▸ Highlights"}
                </button>
                <button onClick={() => showSimilar(b)} title="Find bookmarks with a similar embedding"
                  className="text-[11px] text-cyan-400/90 hover:underline ml-1">
                  More like this
                </button>
              </div>
              {expandedId === b.id && <HighlightPanel bookmarkId={b.id} />}
            </li>
          ))}
          {(similarSeed ? similarRows.bookmarks : data.bookmarks).length === 0 && (
            <li className="py-8 text-slate-500">
              {similarSeed
                ? (similarMsg ? "No neighbors to show." : "No similar bookmarks found.")
                : "No bookmarks match. Import a browser bookmark file to get started."}
            </li>
          )}
        </ul>

        {!similarSeed && (
        <div className="flex items-center gap-3 mt-4 text-sm text-slate-400">
          <button disabled={page <= 1} onClick={() => setPage(page - 1)} className="px-3 py-1.5 rounded bg-slate-800 border border-slate-700 disabled:opacity-40">← Prev</button>
          <span>Page {page} of {Math.max(1, data.pages)} · {data.total} bookmarks</span>
          <button disabled={page >= data.pages} onClick={() => setPage(page + 1)} className="px-3 py-1.5 rounded bg-slate-800 border border-slate-700 disabled:opacity-40">Next →</button>
        </div>
        )}
        </>
        )}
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

  async function post(p: string, label: string) {
    const r = await fetch("/api/" + p, { method: "POST" });
    if (!r.ok) {
      const body = await r.json().catch(() => ({}));
      alert(label + ": " + (body.error || body.status || ("HTTP " + r.status)));
      return;
    }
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
        <button className="btn" onClick={() => post("research/start", "Start Research")} title="Not implemented in this build — reports why instead of silently no-oping">Start Research</button>
        <button className="btn" onClick={() => post("research/stop", "Stop Research")} title="Not implemented in this build — reports why instead of silently no-oping">Stop Research</button>
        <button className="btn" onClick={() => post("bookmarks/deduplicate", "Deduplicate")} title="Mark later rows whose normalized URL already exists (earliest row wins)">Deduplicate</button>
        <button className="btn" onClick={() => post("categories/refresh", "Refresh Categories")} title="Not implemented in this build — reports why instead of silently no-oping">Refresh Categories</button>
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
