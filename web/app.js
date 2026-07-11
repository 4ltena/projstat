const STAGES = ["planning", "coding", "done"];
const STATUS_LABEL = {
  blocked: "許可待ち",
  failed: "APIエラー",
  waiting: "こちらの番",
  running: "応答中",
  idle: "待機",
  unknown: "不明",
};

let state = { projects: [], sessions: [], unmappedDirs: [] };
let lastPayload = "";
let view = "sessions";
let frame = null;

function apply(next) {
  // 同じ内容の再描画は捨てる。全再構築のたびに選択やホバーが飛ぶのを防ぐ。
  const payload = JSON.stringify(next);
  if (payload === lastPayload) return;
  lastPayload = payload;
  state = next;
  if (frame) return;
  frame = requestAnimationFrame(() => {
    frame = null;
    render();
  });
}

function connect() {
  const es = new EventSource("/api/stream");
  const conn = document.getElementById("conn");
  es.onopen = () => { conn.textContent = "●"; conn.className = "conn ok"; };
  es.onerror = () => { conn.textContent = "●"; conn.className = "conn bad"; };
  es.onmessage = (e) => {
    try { apply(JSON.parse(e.data)); } catch (err) { console.error("bad frame:", err); }
  };
}

async function load() {
  const [projects, sessions, meta] = await Promise.all([
    fetch("/api/projects").then(r => r.json()),
    fetch("/api/sessions").then(r => r.json()),
    fetch("/api/meta").then(r => r.json()),
  ]);
  apply({ projects, sessions, unmappedDirs: state.unmappedDirs, unmappedCount: meta.unmapped });
}

function render() {
  document.getElementById("sessions-view").hidden = view !== "sessions";
  document.getElementById("projects-view").hidden = view !== "projects";
  if (view === "sessions") renderSessions(); else renderProjects();
}

function renderSessions() {
  const q = document.getElementById("filter").value.toLowerCase();
  const host = document.getElementById("session-rows");
  host.innerHTML = "";

  const rows = collapse(state.sessions)
    .filter(s => !q || (s.name + " " + (s.category || "")).toLowerCase().includes(q));

  const dirs = state.unmappedDirs || [];
  document.getElementById("no-hook").hidden = state.sessions.length > 0 || dirs.length > 0;

  // projects.toml に載っていないディレクトリのセッションは盤に出せない。黙って
  // 消すと「なぜ出ないのか」が分からなくなるので、どのパスが落ちたかを示す。
  const warn = document.getElementById("unmapped");
  warn.hidden = dirs.length === 0;
  if (dirs.length > 0) {
    warn.innerHTML =
      `projects.toml に無いディレクトリのセッションが ${dirs.length} 件あります。` +
      `盤に出すには projects.toml に追加してください。<br>` +
      dirs.map(d => `<code>${esc(d)}</code>`).join("<br>");
  }

  for (const s of rows) {
    const tr = document.createElement("tr");
    tr.className = `srow ${esc(s.status)}`;
    const label = STATUS_LABEL[s.status] || s.status;
    const proj = s.category ? `${s.category}/${s.name}` : s.name;
    tr.innerHTML = `
      <td><span class="sbadge ${esc(s.status)}">${esc(label)}</span>${s.count > 1 ? `<span class="cnt">×${s.count}</span>` : ""}</td>
      <td class="pname">${esc(proj)}</td>
      <td class="br">${s.branch ? esc(s.branch) : ""}</td>
      <td class="ago">${esc(since(s.since))}</td>
      <td class="turn">${s.turnSeconds ? esc(dur(s.turnSeconds)) : ""}</td>`;
    host.appendChild(tr);
  }
}

// 同一プロジェクトのセッションは、全部が静止・待機のときだけ1行に畳む。
// blocked や running を含むときに畳むと、まさに判別したい場面で識別子が消える。
function collapse(sessions) {
  const groups = new Map();
  for (const s of sessions) {
    const g = groups.get(s.project) || [];
    g.push(s);
    groups.set(s.project, g);
  }
  const out = [];
  for (const [, g] of groups) {
    const quiet = g.every(s => s.status === "idle" || s.status === "waiting");
    if (quiet && g.length > 1) {
      const head = { ...g[0], count: g.length };
      out.push(head);
    } else {
      for (const s of g) out.push({ ...s, count: 1 });
    }
  }
  return out;
}

function renderProjects() {
  const q = document.getElementById("filter").value.toLowerCase();
  const showLow = document.getElementById("lowconf").checked;
  for (const stage of STAGES) {
    const host = document.querySelector(`#projects-view .col[data-stage="${stage}"] .cards`);
    host.innerHTML = "";
    const items = state.projects
      .filter(p => p.stage === stage)
      .filter(p => showLow || p.confidence !== "low")
      .filter(p => !q || (p.name + " " + (p.category || "")).toLowerCase().includes(q))
      .sort((a, b) => ((b.signals || {}).lastActivityUnix || 0) - ((a.signals || {}).lastActivityUnix || 0));
    for (const p of items) host.appendChild(card(p));
  }
}

function card(p) {
  const el = document.createElement("div");
  el.className = "card";
  const s = p.signals || {};
  const pct = s.tasksTotal ? Math.round((s.tasksComplete / s.tasksTotal) * 100) : 0;
  const bits = [];
  if (s.lastCommitUnix) bits.push(`最終コミット ${ago(s.lastCommitUnix)}`);
  if (s.branch) bits.push(`branch ${esc(s.branch)}`);
  if (s.specCount) bits.push(`spec×${s.specCount}`);
  if (s.planCount) bits.push(`plan×${s.planCount}`);
  el.innerHTML = `
    <div class="top">
      <span class="name">${esc(p.name)}</span>
      ${p.category ? `<span class="cat">${esc(p.category)}</span>` : ""}
      ${p.live ? `<span class="live">LIVE</span>` : ""}
      <span class="badge ${esc(p.stage)}">${esc(p.subStage)}</span>
    </div>
    ${s.hasProgress ? `<div class="bar"><i style="width:${pct}%"></i></div>
      <div class="sig">${s.tasksComplete}/${s.tasksTotal} タスク完了</div>` : ""}
    <div class="sig">${bits.join(" / ")}</div>
    <div class="conf ${esc(p.confidence)}">確信度: ${esc(p.confidence)}</div>`;
  return el;
}

function since(unix) {
  const sec = Math.max(0, Math.floor(Date.now() / 1000 - unix));
  return dur(sec) + "前";
}
function dur(sec) {
  if (sec < 60) return `${sec}秒`;
  const m = Math.floor(sec / 60);
  if (m < 60) return `${m}分`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}時間${m % 60}分`;
  return `${Math.floor(h / 24)}日`;
}
function ago(unix) {
  const d = Math.floor((Date.now() / 1000 - unix) / 86400);
  if (d <= 0) return "今日";
  if (d === 1) return "1日前";
  return `${d}日前`;
}
function esc(s) { return String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c])); }

for (const btn of document.querySelectorAll(".tab")) {
  btn.addEventListener("click", () => {
    view = btn.dataset.view;
    for (const b of document.querySelectorAll(".tab")) b.classList.toggle("active", b === btn);
    document.body.classList.toggle("view-projects", view === "projects");
    render();
  });
}
document.getElementById("rescan").addEventListener("click", load);
document.getElementById("filter").addEventListener("input", render);
document.getElementById("lowconf").addEventListener("change", render);

// 経過時間は1秒ごとに動かす。イベントが来なくても「5分前」が古びないように。
setInterval(() => { if (view === "sessions") renderSessions(); }, 1000);

async function loadMeta() {
  try {
    const m = await (await fetch("/api/meta")).json();
    const v = m.version && m.version !== "dev" ? `v${m.version}` : "";
    const el = document.getElementById("meta");
    if (el && v) el.textContent = `projstat ${esc(v)}`;
  } catch (err) {
    console.error("meta load failed:", err);
  }
}

loadMeta();
load();
connect();
