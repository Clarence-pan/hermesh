import assert from "node:assert/strict";
import { test } from "node:test";
import {
  addOrFocusAnnotation,
  relativeSourcePath,
  snapshotLine,
  splitSourceAnnotations,
  withSourceAnnotations,
  type SourceAnnotPart,
} from "./sourceAnnotations.ts";

const part = (over: Partial<SourceAnnotPart> = {}): SourceAnnotPart => ({
  id: "a1",
  path: "src/lines.txt",
  line: 30,
  text: "line 30",
  comment: "把这行改短",
  ...over,
});

test("relative path stays inside the session folder and falls back outside it", () => {
  assert.equal(relativeSourcePath("src/lines.txt", "/tmp/proj"), "src/lines.txt");
  assert.equal(relativeSourcePath("/tmp/proj/src/lines.txt", "/tmp/proj"), "src/lines.txt");
  assert.equal(relativeSourcePath("/tmp/proj", "/tmp/proj"), ".");
  assert.equal(relativeSourcePath("/etc/hosts", "/tmp/proj"), "/etc/hosts");
  assert.equal(relativeSourcePath("C:\\proj\\src\\a.ts", "C:\\proj"), "src/a.ts");
});

test("line snapshot keeps short text and truncates a long line", () => {
  assert.equal(snapshotLine("const x = 1;"), "const x = 1;");
  const long = "x".repeat(300);
  assert.equal(snapshotLine(long).endsWith("…"), true);
  assert.equal(snapshotLine(long).length, 241);
});

test("clicking the same line focuses the existing annotation", () => {
  const first = addOrFocusAnnotation([], { path: "src/a.ts", line: 2, text: "b" }, "1");
  assert.equal(first.created, true);
  const again = addOrFocusAnnotation(first.list, { path: "src/a.ts", line: 2, text: "changed" }, "2");
  assert.equal(again.created, false);
  assert.equal(again.id, "1");
  assert.equal(again.list.length, 1);
  assert.equal(again.list[0]?.text, "b");
});

test("source annotation record round-trips and hides JSON from the transcript", () => {
  const message = withSourceAnnotations("please apply", [part(), part({ id: "a2", path: "docs/demo.js", line: 1, text: "document.title = 'demo.js 读到了';", comment: "改标题" })]);
  const split = splitSourceAnnotations(message);
  assert.equal(split.text, "please apply");
  assert.equal(split.record?.annotations.length, 2);
  assert.equal(split.record?.annotations[0]?.ref, "@src/lines.txt:30");
  assert.equal(split.record?.annotations[0]?.text, "line 30");
  assert.equal(split.record?.annotations[0]?.comment, "把这行改短");
  assert.equal(split.record?.annotations[1]?.path, "docs/demo.js");
  assert.equal(withSourceAnnotations("text", []), "text");
});

test("malformed source annotation records stay visible", () => {
  const cut = withSourceAnnotations("text", [part()]).slice(0, -4);
  assert.equal(splitSourceAnnotations(cut).text, cut);
  const invalid = withSourceAnnotations("text", [part()]).replace('"n":1', '"n":null');
  assert.equal(splitSourceAnnotations(invalid).text, invalid);
});

test("composer send payload keeps supplementary text and remaining annotations", () => {
  const kept = [part(), part({ id: "a3", line: 12, text: "line 12", comment: "删掉调试" })];
  const message = withSourceAnnotations("按标注改", kept);
  assert.match(message, /^按标注改/);
  assert.match(message, /\[Source annotations v1\]/);
  const rec = splitSourceAnnotations(message).record!;
  assert.deepEqual(rec.annotations.map((a) => a.line), [30, 12]);
  assert.equal(rec.annotations.some((a) => a.comment === "中间那条"), false);
});
