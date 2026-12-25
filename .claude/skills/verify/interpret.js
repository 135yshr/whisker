// Run one .wsk file in the playground's WebAssembly, the interpreter, and print
// what it prints. Build it first with scripts/build-wasm.sh.
//
//   node .claude/skills/verify/interpret.js try.wsk
"use strict";

const fs = require("fs");
const path = require("path");

const playground = path.join(__dirname, "..", "..", "..", "static", "playground");

globalThis.require = require;
globalThis.fs = fs;
require(path.join(playground, "wasm_exec.js"));

async function main() {
  const go = new Go();
  const bytes = fs.readFileSync(path.join(playground, "whisker.wasm"));
  const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
  go.run(instance);
  // Let main() register its functions.
  await new Promise((resolve) => setTimeout(resolve, 50));
  const result = JSON.parse(runWhisker(fs.readFileSync(process.argv[2], "utf8")));
  process.stdout.write(result.output + (result.error ? "ERROR: " + result.error + "\n" : ""));
  process.exit(result.error ? 1 : 0);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
