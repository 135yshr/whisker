#!/usr/bin/env node
// Checks that no page of the built site is cut off or scrolls sideways on a
// phone: the page is no wider than the screen, and every element ends within
// it, unless a box around it scrolls.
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
    if (!entry.name.endsWith('.html')) return [];
    const name = '/' + path.relative(root, full).split(path.sep).join('/');
    return [name.replace(/index\.html$/, '')];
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

// Runs in the page. Returns what reaches past the right edge: the page itself,
// as when a long word in plain text sticks out of its box, and the elements,
// as when a box that hides its overflow cuts them off.
function tooWide() {
  const width = document.documentElement.clientWidth;
  const scrolls = (e) => {
    for (let a = e.parentElement; a && a !== document.body; a = a.parentElement) {
      if (['auto', 'scroll'].includes(getComputedStyle(a).overflowX)) return true;
    }
    return false;
  };
  const pageWidth = document.documentElement.scrollWidth;
  const found = pageWidth > width ? [`the page is ${pageWidth}px wide`] : [];
  return found.concat([...document.querySelectorAll('body *')]
    .filter((e) => {
      const box = e.getBoundingClientRect();
      return box.width > 0 && box.right > width + 1 && !scrolls(e);
    })
    .slice(0, 5)
    .map((e) => `${e.tagName.toLowerCase()}.${e.className} ends at ${Math.round(e.getBoundingClientRect().right)}px: ${e.textContent.trim().slice(0, 60)}`));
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
    // Without its stylesheet a page mostly fits, so a missing one fails.
    let missing = [];
    page.on('response', (response) => {
      if (response.status() >= 400 && response.request().resourceType() === 'stylesheet') missing.push(response.url());
    });
    // A stylesheet from elsewhere is aborted, so it gets no response.
    page.on('requestfailed', (request) => {
      if (request.resourceType() === 'stylesheet') missing.push(request.url());
    });
    for (const name of all) {
      missing = [];
      await page.goto(base + name, { waitUntil: 'load' });
      if ((await page.evaluate(() => document.styleSheets.length)) === 0) missing.push('no stylesheet');
      const found = missing.map((url) => `stylesheet not loaded: ${url}`).concat(await page.evaluate(tooWide));
      if (found.length > 0) {
        failed++;
        console.error(`${name} at ${width}px:\n  ${found.join('\n  ')}`);
      }
    }
    await context.close();
  }
  await browser.close();
  server.close();
  console.log(`checked ${all.length} pages at ${widths.join(' and ')}px: ${failed} failed`);
  process.exitCode = failed > 0 ? 1 : 0;
}

main().catch((error) => {
  console.error(error.message);
  process.exit(1);
});
