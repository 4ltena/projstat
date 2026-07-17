const test = require("node:test");
const assert = require("node:assert/strict");

const batch = require("./batch.js");

test("visibleProjectKeys applies the current name and category filter", () => {
  const projects = [
    { path: "tools/projstat", name: "projstat", category: "tools" },
    { path: "apps/example", name: "Example", category: "apps" },
    { path: "tools/other", name: "Other", category: "tools" },
  ];
  assert.deepEqual(batch.visibleProjectKeys(projects, "proj"), ["tools/projstat"]);
  assert.deepEqual(batch.visibleProjectKeys(projects, "tools"), ["tools/other", "tools/projstat"]);
});

test("mergeVisibleSelection changes only currently visible projects", () => {
  assert.deepEqual(
    batch.mergeVisibleSelection(["hidden", "visible-a"], ["visible-a", "visible-b"], true),
    ["hidden", "visible-a", "visible-b"],
  );
  assert.deepEqual(
    batch.mergeVisibleSelection(["hidden", "visible-a", "visible-b"], ["visible-a", "visible-b"], false),
    ["hidden"],
  );
});

test("buildOpenRequest deduplicates and sorts project keys", () => {
  assert.deepEqual(batch.buildOpenRequest(["b", "a", "b"]), { projects: ["a", "b"] });
  assert.throws(() => batch.buildOpenRequest([]), /no projects selected/);
});

test("buildInputRequest preserves UTF-8 and appends Enter only when selected", () => {
  const withoutEnter = batch.buildInputRequest(["term-b", "term-a"], "printf '日本語'", false);
  assert.deepEqual(withoutEnter.terminalIds, ["term-a", "term-b"]);
  assert.equal(Buffer.from(withoutEnter.data, "base64").toString("utf8"), "printf '日本語'");

  const withEnter = batch.buildInputRequest(["term-a"], "pwd", true);
  assert.equal(Buffer.from(withEnter.data, "base64").toString("utf8"), "pwd\n");
  assert.throws(() => batch.buildInputRequest([], "pwd", true), /no terminals selected/);
  assert.throws(() => batch.buildInputRequest(["term-a"], "", false), /input is empty/);
  assert.throws(
    () => batch.buildInputRequest(["term-a"], "日".repeat(batch.MAX_INPUT_BYTES), false),
    /input is too large/,
  );
});

test("summarizeResults keeps per-status counts", () => {
  assert.deepEqual(batch.summarizeResults([
    { status: "written" },
    { status: "written" },
    { status: "exited" },
    {},
  ]), { written: 2, exited: 1, unknown: 1 });
});
