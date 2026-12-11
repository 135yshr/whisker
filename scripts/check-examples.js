// Run every examples/*.wsk in the playground's WebAssembly and compare what
// it prints with the .out file beside it. The site shows these programs and
// their output, so they must keep working as the compiler changes.
//
//   node scripts/check-examples.js
"use strict";

const fs = require("fs");
const path = require("path");

const root = path.join(__dirname, "..");
const playground = path.join(root, "static", "playground");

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
  if (typeof runWhisker !== "function") {
    throw new Error("whisker.wasm does not export runWhisker; run scripts/build-wasm.sh first");
  }

  const dir = path.join(root, "examples");
  const files = fs.readdirSync(dir).filter((f) => f.endsWith(".wsk")).sort();
  let failed = 0;
  for (const file of files) {
    const want = fs.readFileSync(path.join(dir, file.replace(/\.wsk$/, ".out")), "utf8");
    const result = JSON.parse(runWhisker(fs.readFileSync(path.join(dir, file), "utf8")));
    const got = result.output + (result.error ? "ERROR: " + result.error + "\n" : "");
    if (got === want) {
      console.log("ok   " + file);
    } else {
      failed++;
      console.log("FAIL " + file + "\n--- want\n" + want + "--- got\n" + got);
    }
  }
  console.log(`${files.length - failed}/${files.length} examples print what they should`);
  process.exit(failed ? 1 : 0);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
