const STAGES = ["planning", "coding", "done"];
let cache = [];

async function load() {
  try {
    const res = await fetch("/api/projects");
    cache = await res.json();
    render();
  } catch (err) {
    console.error("load failed:", err);
  }
}

function render() {
  const q = document.getElementById("filter").value.toLowerCase();
  const showLow = document.getElementById("lowconf").checked;
  for (const stage of STAGES) {
    const host = document.querySelector(`.col[data-stage="${stage}"] .cards`);
    host.innerHTML = "";
    const items = cache
      .filter(p => p.stage === stage)
      .filter(p => showLow || p.confidence !== "low")
      .filter(p => !q || (p.name + " " + (p.category || "")).toLowerCase().includes(q))
      .sort((a, b) => ((b.signals||{}).lastActivityUnix || 0) - ((a.signals||{}).lastActivityUnix || 0));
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
      <span class="badge ${esc(p.stage)}">${esc(p.subStage)}</span>
    </div>
    ${s.hasProgress ? `<div class="bar"><i style="width:${pct}%"></i></div>
      <div class="sig">${s.tasksComplete}/${s.tasksTotal} タスク完了</div>` : ""}
    ${p.summary ? `<div class="summary">今: ${esc(p.summary)}</div>` : ""}
    <div class="sig">${bits.join(" / ")}</div>
    <div class="conf ${esc(p.confidence)}">確信度: ${esc(p.confidence)}</div>`;
  return el;
}

function ago(unix) {
  const d = Math.floor((Date.now() / 1000 - unix) / 86400);
  if (d <= 0) return "今日";
  if (d === 1) return "1日前";
  return `${d}日前`;
}
function esc(s) { return String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c])); }

document.getElementById("rescan").addEventListener("click", load);
document.getElementById("filter").addEventListener("input", render);
document.getElementById("lowconf").addEventListener("change", render);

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
