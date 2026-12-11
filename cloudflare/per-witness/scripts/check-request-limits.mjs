import { readFile } from "node:fs/promises";

const source = await readFile(new URL("../src/index.ts", import.meta.url), "utf8");
const patterns = [...source.matchAll(/declaredLength !== null && \(!\/(.*?)\/\.test\(declaredLength\)/g)];
if (patterns.length !== 2) {
  throw new Error(`expected two bounded Content-Length checks, found ${patterns.length}`);
}
for (const [index, match] of patterns.entries()) {
  const expression = new RegExp(match[1]);
  if (!expression.test("16384") || !expression.test("0") ||
      expression.test("16x") || expression.test("-1")) {
    throw new Error(`Content-Length check ${index + 1} does not accept decimal lengths and reject malformed values`);
  }
}
console.log("Both Worker Content-Length guards accept decimal lengths and reject malformed values.");
