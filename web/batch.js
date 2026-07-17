(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.ProjstatBatch = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  const MAX_INPUT_BYTES = 16 << 10;

  function uniqueSorted(values) {
    return [...new Set((values || []).map(String).filter(Boolean))].sort();
  }

  function visibleProjectKeys(projects, query) {
    const q = String(query || "").toLowerCase();
    return (projects || [])
      .filter(project => !q || `${project.name || ""} ${project.category || ""}`.toLowerCase().includes(q))
      .map(project => project.path)
      .filter(Boolean)
      .sort();
  }

  function mergeVisibleSelection(selected, visible, checked) {
    const next = new Set(uniqueSorted(selected));
    for (const key of uniqueSorted(visible)) {
      if (checked) next.add(key);
      else next.delete(key);
    }
    return [...next].sort();
  }

  function buildOpenRequest(selected) {
    const projects = uniqueSorted(selected);
    if (projects.length === 0) throw new Error("no projects selected");
    return { projects };
  }

  function utf8Base64(value) {
    const text = String(value);
    if (typeof Buffer !== "undefined") return Buffer.from(text, "utf8").toString("base64");
    const bytes = new TextEncoder().encode(text);
    let binary = "";
    for (const byte of bytes) binary += String.fromCharCode(byte);
    return btoa(binary);
  }

  function utf8ByteLength(value) {
    const text = String(value);
    if (typeof Buffer !== "undefined") return Buffer.byteLength(text, "utf8");
    return new TextEncoder().encode(text).length;
  }

  function buildInputRequest(terminalIDs, text, appendEnter) {
    const ids = uniqueSorted(terminalIDs);
    if (ids.length === 0) throw new Error("no terminals selected");
    const input = String(text || "") + (appendEnter ? "\n" : "");
    if (input.length === 0) throw new Error("input is empty");
    if (utf8ByteLength(input) > MAX_INPUT_BYTES) throw new Error("input is too large");
    return { terminalIds: ids, data: utf8Base64(input) };
  }

  function summarizeResults(results) {
    const counts = {};
    for (const result of results || []) {
      const status = String(result.status || "unknown");
      counts[status] = (counts[status] || 0) + 1;
    }
    return counts;
  }

  return {
    buildInputRequest,
    buildOpenRequest,
    MAX_INPUT_BYTES,
    mergeVisibleSelection,
    summarizeResults,
    uniqueSorted,
    utf8Base64,
    utf8ByteLength,
    visibleProjectKeys,
  };
});
