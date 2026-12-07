import { test } from "node:test";
import assert from "node:assert/strict";
import { formatCopyText, normalizeTag, isValidTag, charCount, localDayBound } from "./format.ts";

test("normalizeTag matches server rules", () => {
  assert.equal(normalizeTag("  #GoLang "), "golang");
  assert.equal(normalizeTag("##Self Hosted"), "selfhosted");
  assert.equal(normalizeTag("#"), "");
  assert.ok(isValidTag("été_2026"));
  assert.ok(!isValidTag("c++"));
});

test("formatCopyText mirrors server formatting", () => {
  assert.equal(formatCopyText("Hello", []), "Hello");
  assert.equal(formatCopyText("Hello  \n", ["a", "b"]), "Hello\n\n#a #b");
  assert.equal(formatCopyText("Loving #Go", ["go", "sqlite"]), "Loving #Go\n\n#sqlite");
  assert.equal(formatCopyText("All here #a #b", ["a", "b"]), "All here #a #b");
});

test("charCount counts graphemes", () => {
  assert.equal(charCount("héllo"), 5);
  assert.equal(charCount("👍🏽"), 1);
});

test("localDayBound spans the local day", () => {
  const from = new Date(localDayBound("2026-03-01", false)!);
  const to = new Date(localDayBound("2026-03-01", true)!);
  assert.equal(from.getDate(), 1);
  assert.equal(to.getDate(), 1);
  assert.equal(to.getTime() - from.getTime(), 86_400_000 - 1);
  assert.equal(localDayBound("nope", false), undefined);
});
