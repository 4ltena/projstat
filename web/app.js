// projstat places the terminal token in the URL of the tab it opens. Move it
// into per-tab storage immediately, then remove it from the address bar.
function token() {
  const u = new URL(location.href);
  const t = u.searchParams.get("t");
  if (t) {
    sessionStorage.setItem("projstat_token", t);
    u.searchParams.delete("t");
    history.replaceState(null, "", u.pathname + u.search + u.hash);
  }
  return sessionStorage.getItem("projstat_token") || "";
}

const TOKEN = token();
const BatchTools = window.ProjstatBatch;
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
let pane = { project: null, sessions: [], handoff: null, generation: 0 };
let termUI = null;
let liveTermInfos = [];
let terminalGeneration = 0;
let terminalEnabled = false;
let serverPlatform = "";
let terminalBatches = [];
let activeBatchID = "";
let batchSelectionID = "";
let batchSelectedProjects = new Set();
let batchSelectedTerminals = new Set();
let batchBusy = false;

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
  for (const stage of STAGES) {
    const host = document.querySelector(`#projects-view .col[data-stage="${stage}"] .cards`);
    host.innerHTML = "";
    const items = state.projects
      .filter(p => p.stage === stage)
      .filter(p => !q || (p.name + " " + (p.category || "")).toLowerCase().includes(q))
      .sort((a, b) => ((b.signals || {}).lastActivityUnix || 0) - ((a.signals || {}).lastActivityUnix || 0));
    for (const p of items) host.appendChild(card(p));
  }
  renderBatchControls();
  renderBatchPanel();
}

function card(p) {
  const el = document.createElement("div");
  el.className = pane.project === p.path ? "card selected" : "card";
  el.dataset.project = p.path;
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
      ${liveTermInfos.some(t => t.project === p.path) ? `<span class="term-on">端末</span>` : ""}
      <span class="badge ${esc(p.stage)}">${esc(p.subStage)}</span>
    </div>
    ${s.hasProgress ? `<div class="bar"><i style="width:${pct}%"></i></div>
      <div class="sig">${s.tasksComplete}/${s.tasksTotal} タスク完了</div>` : ""}
    <div class="sig">${bits.join(" / ")}</div>`;
  const picker = document.createElement("label");
  picker.className = "batch-pick";
  picker.title = "一括シェルの対象に追加";
  const checkbox = document.createElement("input");
  checkbox.type = "checkbox";
  checkbox.checked = batchSelectedProjects.has(p.path);
  checkbox.setAttribute("aria-label", `${p.name}を一括シェルの対象にする`);
  checkbox.addEventListener("click", event => event.stopPropagation());
  checkbox.addEventListener("change", event => {
    event.stopPropagation();
    if (checkbox.checked) batchSelectedProjects.add(p.path);
    else batchSelectedProjects.delete(p.path);
    renderBatchControls();
  });
  picker.addEventListener("click", event => event.stopPropagation());
  picker.appendChild(checkbox);
  el.querySelector(".top").prepend(picker);
  el.addEventListener("click", event => {
    if (event.target instanceof Element && event.target.closest(".batch-pick")) return;
    openPane(p.path);
  });
  return el;
}

async function openPane(key, terminalID = "") {
  const project = state.projects.find(p => p.path === key);
  if (!project) return;

  const generation = ++pane.generation;
  terminalGeneration++;
  disposeTerm();
  pane.project = key;
  pane.sessions = [];
  pane.handoff = null;

  document.getElementById("pane").hidden = false;
  document.getElementById("pane-resizer").hidden = false;
  document.getElementById("pane-name").textContent = project.name;
  const badge = document.getElementById("pane-badge");
  badge.textContent = project.subStage;
  badge.className = `badge ${project.stage}`;
  document.getElementById("pane-path").textContent = project.path;
  const signals = project.signals || {};
  document.getElementById("pane-context").textContent = [
    signals.branch ? `branch ${signals.branch}` : "",
    signals.dirty ? "未コミットあり" : "",
  ].filter(Boolean).join(" / ");
  const handoffEl = document.getElementById("pane-handoff-text");
  handoffEl.className = "handoff empty";
  handoffEl.textContent = "読み込み中…";
  markSelected(key);

  const getJSON = async (url, fallback) => {
    try {
      const response = await fetch(url);
      return response.ok ? await response.json() : fallback;
    } catch (err) {
      console.error(`load failed: ${url}`, err);
      return fallback;
    }
  };
  const [sessions, handoff] = await Promise.all([
    getJSON(`/api/transcripts?project=${encodeURIComponent(key)}`, []),
    getJSON(`/api/handoff?project=${encodeURIComponent(key)}`, { found: false }),
    metaPromise,
    refreshTerms(),
  ]);

  // A different card may have been selected while the requests were running.
  if (pane.project !== key || pane.generation !== generation) return;
  pane.sessions = sessions;
  pane.handoff = handoff;
  renderHandoff();
  renderSessionSelect();
  if (terminalID) attach(terminalID, key);
  else autoOpenTerminal();
}

function closePane() {
  pane.project = null;
  pane.generation++;
  terminalGeneration++;
  disposeTerm();
  document.getElementById("pane").hidden = true;
  document.getElementById("pane-resizer").hidden = true;
  markSelected(null);
}

function markSelected(key) {
  for (const el of document.querySelectorAll(".card")) {
    el.classList.toggle("selected", el.dataset.project === key);
  }
}

// HANDOFF is treated as plain text. Only heading lines receive a local style;
// no Markdown parser is introduced into the dashboard.
function renderHandoff() {
  const el = document.getElementById("pane-handoff-text");
  const handoff = pane.handoff;
  if (!handoff || !handoff.found) {
    el.className = "handoff empty";
    el.textContent = "HANDOFF がまだありません。";
    return;
  }
  el.className = "handoff";
  el.innerHTML = handoff.text.split("\n").map(line =>
    line.startsWith("#") ? `<span class="h">${esc(line)}</span>` : esc(line)
  ).join("\n");
}

function renderSessionSelect() {
  const select = document.getElementById("pane-session");
  select.innerHTML = "";
  for (const session of pane.sessions) {
    const option = document.createElement("option");
    option.value = `${session.engine}:${session.id}`;
    const when = new Date(session.updatedAt).toLocaleString("ja-JP", {
      month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit",
    });
    option.textContent = `${session.engine} ${when} ${session.title || "(無題)"}`;
    select.appendChild(option);
  }
  for (const [value, label] of [
    ["claude:", "＋ 新しい claude"],
    ["codex:", "＋ 新しい codex"],
    ["shell:", "zsh"],
  ]) {
    const option = document.createElement("option");
    option.value = value;
    option.textContent = label;
    select.appendChild(option);
  }
}

function disposeTerm() {
  if (!termUI) return;
  window.removeEventListener("resize", termUI.onResize);
  if (termUI.ws) {
    try { termUI.ws.close(); } catch (err) { console.debug("terminal websocket already closed", err); }
  }
  termUI.xterm.dispose();
  termUI = null;
  document.getElementById("pane-term").innerHTML = "";
}

function termUnsupported(message) {
  const host = document.getElementById("pane-term");
  host.innerHTML = "";
  const note = document.createElement("div");
  note.className = "unsupported";
  note.textContent = message;
  host.appendChild(note);
}

function shellQuote(value) {
  return `'${String(value).replace(/'/g, `'"'"'`)}'`;
}

function powershellQuote(value) {
  return `'${String(value).replace(/'/g, "''")}'`;
}

function manualCommand(project, engine, sessionId) {
  if (serverPlatform === "windows") {
    const cd = `Set-Location -LiteralPath ${powershellQuote(project)}`;
    if (engine === "claude") {
      return sessionId ? `${cd}; claude --resume ${powershellQuote(sessionId)}` : `${cd}; claude`;
    }
    if (engine === "codex") {
      return sessionId ? `${cd}; codex resume ${powershellQuote(sessionId)}` : `${cd}; codex`;
    }
    return `${cd}; & $env:COMSPEC`;
  }
  const cd = `cd -- ${shellQuote(project)}`;
  if (engine === "claude") {
    return sessionId ? `${cd} && claude --resume ${shellQuote(sessionId)}` : `${cd} && claude`;
  }
  if (engine === "codex") {
    return sessionId ? `${cd} && codex resume ${shellQuote(sessionId)}` : `${cd} && codex`;
  }
  return `${cd} && exec "\${SHELL:-/bin/zsh}" -l`;
}

function termFallback(engine, sessionId) {
  const host = document.getElementById("pane-term");
  host.innerHTML = "";
  const wrap = document.createElement("div");
  wrap.className = "unsupported";
  const note = document.createElement("p");
  const shellName = serverPlatform === "windows" ? "PowerShell" : "シェル";
  note.textContent = `埋め込み端末は利用できません。スキャンルートの ${shellName} から次を実行してください。`;
  const command = manualCommand(pane.project, engine, sessionId);
  const code = document.createElement("code");
  code.className = "manual-command";
  code.textContent = command;
  const copy = document.createElement("button");
  copy.type = "button";
  copy.textContent = "コピー";
  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(command);
      copy.textContent = "コピー済み";
    } catch (err) {
      copy.textContent = "選択してコピー";
    }
  });
  wrap.append(note, code, copy);
  host.appendChild(wrap);
}

async function discardTerminal(id, cleanupLease) {
  try {
    const response = await fetch(`/api/term/${encodeURIComponent(id)}?lease=${encodeURIComponent(cleanupLease)}`, {
      method: "DELETE",
      headers: { "Authorization": `Bearer ${TOKEN}` },
    });
    if (response.status === 204 || response.status === 404) {
      liveTermInfos = liveTermInfos.filter(term => term.id !== id);
    }
  } catch (err) {
    console.debug("stale terminal cleanup failed", err);
  }
}

async function openTerminal(engine, sessionId) {
  if (!pane.project) return;
  const requestedProject = pane.project;
  await metaPromise;
  if (pane.project !== requestedProject) return;
  if (!TOKEN || !terminalEnabled) {
    termFallback(engine, sessionId);
    return;
  }
  if (typeof window.Terminal !== "function" || !window.FitAddon) {
    termUnsupported("端末の表示資産を読み込めませんでした。");
    return;
  }

  const project = pane.project;
  const existing = liveTermInfos
    .filter(term => !term.batchId && term.project === project && term.engine === engine && term.sessionId === (sessionId || ""))
    .sort((a, b) => new Date(b.startedAt) - new Date(a.startedAt))[0];
  if (existing) {
    attach(existing.id, project);
    return;
  }

  const generation = ++terminalGeneration;
  disposeTerm();

  let response;
  try {
    response = await fetch("/api/term", {
      method: "POST",
      headers: { "Content-Type": "application/json", "Authorization": `Bearer ${TOKEN}` },
      body: JSON.stringify({ project, engine, sessionId: sessionId || "" }),
    });
  } catch (err) {
    if (generation === terminalGeneration) termUnsupported("端末 API に接続できませんでした。");
    return;
  }
  const stale = () => generation !== terminalGeneration || pane.project !== project;
  if (response.ok) {
    let opened;
    try {
      opened = await response.json();
    } catch (err) {
      if (!stale()) termUnsupported("端末 API の応答を読み取れませんでした。");
      return;
    }
    if (stale()) {
      if (opened.cleanupLease) await discardTerminal(opened.id, opened.cleanupLease);
      return;
    }
    liveTermInfos = liveTermInfos.filter(term => term.id !== opened.id);
    liveTermInfos.push({
      id: opened.id, project, engine, sessionId: sessionId || "", startedAt: new Date().toISOString(),
    });
    attach(opened.id, project, generation);
    if (view === "projects") renderProjects();
    return;
  }
  if (stale()) return;
  if (response.status === 429) {
    termUnsupported("端末が上限に達しています。使っていない端末が回収されるまで待ってください。");
    return;
  }
  if (response.status === 501) {
    termUnsupported("この OS では埋め込み端末を利用できません。");
    return;
  }
  if (!response.ok) {
    termUnsupported(`端末を開けませんでした (${response.status})`);
    return;
  }
}

function attach(id, project, generation = ++terminalGeneration) {
  if (generation !== terminalGeneration || pane.project !== project) return;
  if (typeof window.Terminal !== "function" || !window.FitAddon) {
    termUnsupported("端末の表示資産を読み込めませんでした。");
    return;
  }
  disposeTerm();

  const host = document.getElementById("pane-term");
  host.innerHTML = "";
  const xterm = new window.Terminal({
    fontSize: 12,
    fontFamily: 'ui-monospace, SFMono-Regular, "SF Mono", Menlo, monospace',
    theme: { background: "#0b0e14" },
    scrollback: 5000,
  });
  const fit = new window.FitAddon.FitAddon();
  xterm.loadAddon(fit);
  xterm.open(host);
  fit.fit();

  const scheme = location.protocol === "https:" ? "wss" : "ws";
  const ws = new WebSocket(`${scheme}://${location.host}/api/term/${encodeURIComponent(id)}/ws?t=${encodeURIComponent(TOKEN)}`);
  ws.onopen = () => {
    ws.send(JSON.stringify({ t: "resize", cols: xterm.cols, rows: xterm.rows }));
    xterm.focus();
  };
  ws.onmessage = event => {
    let frame;
    try { frame = JSON.parse(event.data); } catch (err) { return; }
    if (frame.t === "out") {
      const binary = atob(frame.d);
      const bytes = new Uint8Array(binary.length);
      for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
      xterm.write(bytes);
    } else if (frame.t === "exit") {
      xterm.write(`\r\n\x1b[2m[終了: ${frame.code}]\x1b[0m\r\n`);
    }
  };

  xterm.onData(data => {
    if (ws.readyState !== WebSocket.OPEN) return;
    const bytes = new TextEncoder().encode(data);
    let binary = "";
    for (const byte of bytes) binary += String.fromCharCode(byte);
    ws.send(JSON.stringify({ t: "in", d: btoa(binary) }));
  });

  const onResize = () => {
    if (!termUI || termUI.id !== id) return;
    fit.fit();
    if (ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ t: "resize", cols: xterm.cols, rows: xterm.rows }));
    }
  };
  window.addEventListener("resize", onResize);
  termUI = { id, xterm, fit, ws, project, onResize };
}

function autoOpenTerminal() {
  const select = document.getElementById("pane-session");
  const latestClaude = pane.sessions.find(session => session.engine === "claude");
  if (latestClaude) select.value = `claude:${latestClaude.id}`;
  else select.value = "claude:";
  openTerminal("claude", latestClaude ? latestClaude.id : "");
}

async function refreshTerms() {
  if (!TOKEN) return;
  try {
    const response = await fetch("/api/term", { headers: { "Authorization": `Bearer ${TOKEN}` } });
    if (!response.ok) return;
    liveTermInfos = await response.json();
  } catch (err) {
    console.debug("terminal list unavailable", err);
  }
}

function visibleProjectKeys() {
  return BatchTools.visibleProjectKeys(state.projects, document.getElementById("filter").value);
}

function renderBatchControls() {
  const count = batchSelectedProjects.size;
  document.getElementById("batch-selected-count").textContent = `${count}件選択`;
  document.getElementById("batch-start").disabled = batchBusy || count === 0 || !TOKEN || !terminalEnabled;
  document.getElementById("batch-select-visible").disabled = batchBusy || !TOKEN || !terminalEnabled;
  document.getElementById("batch-clear-projects").disabled = batchBusy || count === 0;
}

function activeBatch() {
  return terminalBatches.find(batch => batch.id === activeBatchID) || null;
}

function activateBatch(id) {
  activeBatchID = id || "";
  batchSelectionID = activeBatchID;
  const batch = activeBatch();
  batchSelectedTerminals = new Set(
    batch ? batch.terminals.filter(term => term.state === "running").map(term => term.id) : [],
  );
  document.getElementById("batch-results").innerHTML = "";
}

function renderBatchPanel() {
  const panel = document.getElementById("batch-panel");
  let batch = activeBatch();
  if (!batch && terminalBatches.length > 0) {
    activateBatch(terminalBatches[0].id);
    batch = activeBatch();
  }
  panel.hidden = !batch;
  if (!batch) return;

  const picker = document.getElementById("batch-picker");
  picker.innerHTML = "";
  for (const candidate of terminalBatches) {
    const option = document.createElement("option");
    option.value = candidate.id;
    option.textContent = `${new Date(candidate.createdAt).toLocaleTimeString("ja-JP", { hour: "2-digit", minute: "2-digit" })} · ${candidate.terminals.length}端末`;
    option.selected = candidate.id === batch.id;
    picker.appendChild(option);
  }

  const allowed = new Set(batch.terminals.filter(term => term.state === "running").map(term => term.id));
  if (batchSelectionID !== batch.id) activateBatch(batch.id);
  else batchSelectedTerminals = new Set([...batchSelectedTerminals].filter(id => allowed.has(id)));

  const host = document.getElementById("batch-terms");
  host.innerHTML = "";
  for (const terminal of batch.terminals) {
    const row = document.createElement("div");
    row.className = "batch-term";

    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    checkbox.checked = batchSelectedTerminals.has(terminal.id);
    checkbox.disabled = batchBusy || terminal.state !== "running";
    checkbox.setAttribute("aria-label", `${terminal.project}を一括入力の対象にする`);
    checkbox.addEventListener("change", () => {
      if (checkbox.checked) batchSelectedTerminals.add(terminal.id);
      else batchSelectedTerminals.delete(terminal.id);
      updateBatchActionButtons();
    });

    const project = document.createElement("span");
    project.className = "project";
    project.textContent = terminal.project;
    const stateEl = document.createElement("span");
    stateEl.className = `state ${terminal.state}`;
    stateEl.textContent = terminal.state === "running" ? "稼働中" : "終了";
    const show = document.createElement("button");
    show.type = "button";
    show.textContent = "表示";
    show.disabled = batchBusy || terminal.state !== "running";
    show.addEventListener("click", () => openPane(terminal.project, terminal.id));
    row.append(checkbox, project, stateEl, show);
    host.appendChild(row);
  }
  document.getElementById("batch-stop").disabled = batchBusy;
  updateBatchActionButtons();
}

function updateBatchActionButtons() {
  const input = document.getElementById("batch-input").value;
  document.getElementById("batch-send").disabled = batchBusy || batchSelectedTerminals.size === 0 || input.length === 0;
}

function setBatchStatus(message, error = false) {
  const el = document.getElementById("batch-status");
  el.textContent = message;
  el.className = error ? "batch-status error" : "batch-status";
  const toolbar = document.getElementById("batch-toolbar-status");
  toolbar.textContent = message;
  toolbar.className = error ? "batch-toolbar-status error" : "batch-toolbar-status";
}

function renderBatchResults(results) {
  const host = document.getElementById("batch-results");
  host.innerHTML = "";
  for (const result of results || []) {
    const item = document.createElement("li");
    item.className = result.status || "unknown";
    item.textContent = `${result.project}: ${result.status || "unknown"}`;
    host.appendChild(item);
  }
}

function setBatchBusy(value) {
  batchBusy = value;
  renderBatchControls();
  renderBatchPanel();
}

async function refreshBatches() {
  if (!TOKEN) return;
  try {
    const response = await fetch("/api/term/batches", { headers: { "Authorization": `Bearer ${TOKEN}` } });
    if (!response.ok) return;
    terminalBatches = await response.json();
    if (!terminalBatches.some(batch => batch.id === activeBatchID)) {
      activateBatch(terminalBatches[0]?.id || "");
    }
    if (view === "projects") renderProjects();
  } catch (err) {
    console.debug("terminal batch list unavailable", err);
  }
}

async function startTerminalBatch() {
  await metaPromise;
  if (!TOKEN || !terminalEnabled || batchBusy) return;

  let request;
  try {
    request = BatchTools.buildOpenRequest([...batchSelectedProjects]);
  } catch (err) {
    setBatchStatus("プロジェクトを選択してください。", true);
    return;
  }
  const names = request.projects.join("\n");
  if (!window.confirm(`${request.projects.length}件のプロジェクトで専用シェルを起動します。\n\n${names}`)) return;

  setBatchBusy(true);
  setBatchStatus("一括シェルを起動しています…");
  try {
    const response = await fetch("/api/term/batches", {
      method: "POST",
      headers: { "Content-Type": "application/json", "Authorization": `Bearer ${TOKEN}` },
      body: JSON.stringify(request),
    });
    if (response.status === 429) {
      const capacity = await response.json();
      setBatchStatus(`端末上限 ${capacity.limit} に対して空きは ${capacity.available} 件です。対象を減らすか設定を変更してください。`, true);
      return;
    }
    if (!response.ok) {
      setBatchStatus(`一括シェルを起動できませんでした (${response.status})`, true);
      return;
    }
    const batch = await response.json();
    terminalBatches = terminalBatches.filter(existing => existing.id !== batch.id);
    terminalBatches.push(batch);
    activateBatch(batch.id);
    batchSelectedProjects.clear();
    await refreshTerms();
    renderProjects();
    setBatchStatus(`${batch.terminals.length}件の専用シェルを起動しました。`);
  } catch (err) {
    setBatchStatus("起動結果を確認できません。自動再試行はしていません。", true);
  } finally {
    setBatchBusy(false);
  }
}

async function sendBatchInput() {
  const batch = activeBatch();
  if (!batch || batchBusy) return;
  let request;
  try {
    request = BatchTools.buildInputRequest(
      [...batchSelectedTerminals],
      document.getElementById("batch-input").value,
      document.getElementById("batch-append-enter").checked,
    );
  } catch (err) {
    setBatchStatus(
      err.message === "input is too large" ? "入力はUTF-8で16 KiB以下にしてください。" : "入力と送信先を確認してください。",
      true,
    );
    return;
  }

  const projects = batch.terminals
    .filter(terminal => batchSelectedTerminals.has(terminal.id))
    .map(terminal => terminal.project);
  const suffix = document.getElementById("batch-append-enter").checked ? "\n[末尾にEnterを追加]" : "";
  const input = document.getElementById("batch-input").value;
  if (!window.confirm(`${projects.length}件の端末へ次の入力を送ります。自動再送はしません。\n\n${projects.join("\n")}\n\n--- 入力 ---\n${input}${suffix}`)) return;

  setBatchBusy(true);
  setBatchStatus("入力を送信しています…");
  try {
    const response = await fetch(`/api/term/batches/${encodeURIComponent(batch.id)}/input`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Authorization": `Bearer ${TOKEN}` },
      body: JSON.stringify(request),
    });
    if (!response.ok) {
      setBatchStatus(`入力を送信できませんでした (${response.status})。自動再送はしていません。`, true);
      return;
    }
    const body = await response.json();
    renderBatchResults(body.results);
    const counts = BatchTools.summarizeResults(body.results);
    setBatchStatus(`送信済み ${counts.written || 0}件、終了済み ${counts.exited || 0}件、失敗 ${counts.failed || 0}件。`);
  } catch (err) {
    setBatchStatus("送信結果は不明です。重複実行を避けるため自動再送はしていません。", true);
  } finally {
    setBatchBusy(false);
  }
}

async function stopTerminalBatch() {
  const batch = activeBatch();
  if (!batch || batchBusy) return;
  if (!window.confirm(`${batch.terminals.length}件のバッチ専用シェルを停止します。個別端末には影響しません。`)) return;

  setBatchBusy(true);
  setBatchStatus("バッチ専用シェルを停止しています…");
  try {
    const response = await fetch(`/api/term/batches/${encodeURIComponent(batch.id)}`, {
      method: "DELETE",
      headers: { "Authorization": `Bearer ${TOKEN}` },
    });
    if (!response.ok) {
      setBatchStatus(`停止できませんでした (${response.status})`, true);
      return;
    }
    const body = await response.json();
    for (const terminal of batch.terminals) terminal.state = "exited";
    batchSelectedTerminals.clear();
    renderBatchPanel();
    renderBatchResults(body.results);
    const counts = BatchTools.summarizeResults(body.results);
    setBatchStatus(`停止 ${counts.stopped || 0}件、すでに終了 ${counts.exited || 0}件。`);
    await refreshTerms();
    if (view === "projects") renderProjects();
  } catch (err) {
    setBatchStatus("停止結果を確認できません。端末一覧を再読み込みしてください。", true);
  } finally {
    setBatchBusy(false);
  }
}

function clampPaneWidth(width) {
  return Math.min(Math.max(width, 320), Math.max(320, window.innerWidth * 0.5));
}

function setPaneWidth(width) {
  const clamped = clampPaneWidth(width);
  document.documentElement.style.setProperty("--pane-w", `${clamped}px`);
  const handle = document.getElementById("pane-resizer");
  handle.setAttribute("aria-valuenow", String(Math.round(clamped)));
  handle.setAttribute("aria-valuemax", String(Math.round(Math.max(320, window.innerWidth * 0.5))));
  return clamped;
}

function restorePaneWidth() {
  try {
    const saved = Number(localStorage.getItem("projstat_pane_width"));
    setPaneWidth(Number.isFinite(saved) && saved > 0 ? saved : 520);
  } catch (err) {
    console.debug("pane width storage unavailable", err);
    setPaneWidth(520);
  }
}

function enablePaneResize() {
  const handle = document.getElementById("pane-resizer");
  const paneEl = document.getElementById("pane");
  let drag = null;

  handle.addEventListener("pointerdown", event => {
    if (window.innerWidth <= 900) return;
    drag = { x: event.clientX, width: paneEl.getBoundingClientRect().width };
    handle.setPointerCapture(event.pointerId);
    document.body.classList.add("resizing-pane");
  });
  handle.addEventListener("pointermove", event => {
    if (!drag) return;
    setPaneWidth(drag.width + drag.x - event.clientX);
    if (termUI) termUI.fit.fit();
  });
  const finish = event => {
    if (!drag) return;
    drag = null;
    document.body.classList.remove("resizing-pane");
    if (handle.hasPointerCapture(event.pointerId)) handle.releasePointerCapture(event.pointerId);
    try {
      localStorage.setItem("projstat_pane_width", String(paneEl.getBoundingClientRect().width));
    } catch (err) {
      console.debug("pane width storage unavailable", err);
    }
  };
  handle.addEventListener("pointerup", finish);
  handle.addEventListener("pointercancel", finish);
  handle.addEventListener("keydown", event => {
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
    event.preventDefault();
    const delta = event.key === "ArrowLeft" ? 40 : -40;
    const width = setPaneWidth(paneEl.getBoundingClientRect().width + delta);
    try {
      localStorage.setItem("projstat_pane_width", String(width));
    } catch (err) {
      console.debug("pane width storage unavailable", err);
    }
    if (termUI) termUI.fit.fit();
  });
}

function editableTarget(target) {
  return target instanceof Element && (target.matches("input, select, textarea") || target.isContentEditable);
}

document.addEventListener("keydown", event => {
  const target = event.target instanceof Element ? event.target : null;
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
    event.preventDefault();
    document.getElementById("filter").focus();
    return;
  }
  if (event.key === "/" && !event.metaKey && !event.ctrlKey && !event.altKey && !editableTarget(target) && !target?.closest(".xterm")) {
    event.preventDefault();
    document.getElementById("filter").focus();
    return;
  }
  if (event.key === "Escape" && pane.project && target?.closest("#pane-head")) {
    event.preventDefault();
    closePane();
  }
});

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
    if (view !== "projects" && pane.project) closePane();
    for (const b of document.querySelectorAll(".tab")) b.classList.toggle("active", b === btn);
    document.body.classList.toggle("view-projects", view === "projects");
    render();
  });
}
document.getElementById("rescan").addEventListener("click", load);
document.getElementById("filter").addEventListener("input", render);
document.getElementById("pane-close").addEventListener("click", closePane);
document.getElementById("pane-open").addEventListener("click", () => {
  const value = document.getElementById("pane-session").value;
  const separator = value.indexOf(":");
  openTerminal(value.slice(0, separator), value.slice(separator + 1));
});
document.getElementById("pane-session").addEventListener("change", () => {
  document.getElementById("pane-open").click();
});
document.getElementById("batch-select-visible").addEventListener("click", () => {
  batchSelectedProjects = new Set(BatchTools.mergeVisibleSelection(
    [...batchSelectedProjects], visibleProjectKeys(), true,
  ));
  renderProjects();
});
document.getElementById("batch-clear-projects").addEventListener("click", () => {
  batchSelectedProjects.clear();
  renderProjects();
});
document.getElementById("batch-start").addEventListener("click", startTerminalBatch);
document.getElementById("batch-picker").addEventListener("change", event => {
  activateBatch(event.target.value);
  renderBatchPanel();
});
document.getElementById("batch-input").addEventListener("input", updateBatchActionButtons);
document.getElementById("batch-send").addEventListener("click", sendBatchInput);
document.getElementById("batch-stop").addEventListener("click", stopTerminalBatch);

// 経過時間は1秒ごとに動かす。イベントが来なくても「5分前」が古びないように。
setInterval(() => { if (view === "sessions") renderSessions(); }, 1000);
setInterval(async () => {
  await Promise.all([refreshTerms(), refreshBatches()]);
  if (view === "projects") renderProjects();
}, 5000);

async function loadMeta() {
  try {
    const m = await (await fetch("/api/meta")).json();
    terminalEnabled = Boolean(m.terminalEnabled);
    serverPlatform = m.platform || "";
    if (terminalEnabled) await refreshBatches();
    const v = m.version && m.version !== "dev" ? `v${m.version}` : "";
    const el = document.getElementById("meta");
    if (el && v) el.textContent = `projstat ${esc(v)}`;
  } catch (err) {
    console.error("meta load failed:", err);
  }
}

const metaPromise = loadMeta();
load();
connect();
refreshTerms();
refreshBatches();
restorePaneWidth();
enablePaneResize();
