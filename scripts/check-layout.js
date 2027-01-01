#!/usr/bin/env node
// Checks that no page of the built site is cut off or scrolls sideways on a
// phone: every element ends within the screen, unless a box around it scrolls.
//
//   hugo && node scripts/check-layout.js
//
// It needs the playwright or playwright-core package and a Chromium. The
// browser is Playwright's own, or the one named by CHROME_CHANNEL ("chrome").
const fs = require('fs');
const http = require('http');
const path = require('path');

let playwright;
try {
  playwright = require('playwright');
} catch {
  playwright = require('playwright-core');
}

const root = path.resolve(process.argv[2] || 'public');
const widths = [320, 390];
const types = { '.html': 'text/html', '.css': 'text/css', '.js': 'text/javascript', '.svg': 'image/svg+xml', '.wasm': 'application/wasm' };

function pages(dir) {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) return pages(full);
    return entry.name === 'index.html' ? ['/' + path.relative(root, dir).split(path.sep).join('/')] : [];
  });
}

const server = http.createServer((req, res) => {
  let file = path.join(root, path.normalize(decodeURIComponent(new URL(req.url, 'http://x').pathname)));
  if (fs.existsSync(file) && fs.statSync(file).isDirectory()) file = path.join(file, 'index.html');
  if (!fs.existsSync(file)) {
    res.writeHead(404).end();
    return;
  }
  res.writeHead(200, { 'Content-Type': types[path.extname(file)] || 'application/octet-stream' });
  fs.createReadStream(file).pipe(res);
});

// Runs in the page. Returns the elements that reach past the right edge.
function tooWide() {
  const width = document.documentElement.clientWidth;
  const scrolls = (e) => {
    for (let a = e.parentElement; a && a !== document.body; a = a.parentElement) {
      if (['auto', 'scroll'].includes(getComputedStyle(a).overflowX)) return true;
    }
    return false;
  };
  return [...document.querySelectorAll('body *')]
    .filter((e) => {
      const box = e.getBoundingClientRect();
      return box.width > 0 && box.right > width + 1 && !scrolls(e);
    })
    .slice(0, 5)
    .map((e) => `${e.tagName.toLowerCase()}.${e.className} ends at ${Math.round(e.getBoundingClientRect().right)}px: ${e.textContent.trim().slice(0, 60)}`);
}

async function main() {
  const all = pages(root);
  if (all.length === 0) throw new Error(`no pages under ${root}; run hugo first`);
  await new Promise((done) => server.listen(0, '127.0.0.1', done));
  const base = `http://127.0.0.1:${server.address().port}`;
  const browser = await playwright.chromium.launch({ channel: process.env.CHROME_CHANNEL || undefined });
  let failed = 0;
  for (const width of widths) {
    const context = await browser.newContext({ viewport: { width, height: 800 }, isMobile: true });
    // Only the build is checked; nothing is fetched from elsewhere.
    await context.route((url) => url.hostname !== '127.0.0.1', (route) => route.abort());
    const page = await context.newPage();
    for (const name of all) {
      await page.goto(base + (name === '/' ? '/' : name + '/'), { waitUntil: 'load' });
      const found = await page.evaluate(tooWide);
      if (found.length > 0) {
        failed++;
        console.error(`${name} at ${width}px:\n  ${found.join('\n  ')}`);
      }
    }
    await context.close();
  }
  await browser.close();
  server.close();
  console.log(`checked ${all.length} pages at ${widths.join(' and ')}px: ${failed} too wide`);
  process.exitCode = failed > 0 ? 1 : 0;
}

main().catch((error) => {
  console.error(error.message);
  process.exit(1);
});
