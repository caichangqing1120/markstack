#!/usr/bin/env node
// Verifies that README.md and README.zh-CN.md keep identical heading-level structure.
const fs = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
function extractHeadings(file) {
  const lines = fs.readFileSync(file, 'utf8').replace(/\r\n/g, '\n').split('\n');
  let inFence = false;
  const levels = [];
  for (const line of lines) {
    const trimmed = line.trim();
    if (trimmed.startsWith('```') || trimmed.startsWith('~~~')) {
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;
    const m = /^(#{1,6})\s+(.+)$/.exec(trimmed);
    if (m) levels.push({ level: m[1].length, text: m[2] });
  }
  return levels;
}

const en = extractHeadings(path.join(root, 'README.md'));
const zh = extractHeadings(path.join(root, 'README.zh-CN.md'));

if (en.length !== zh.length) {
  console.error(`README heading count mismatch: README.md has ${en.length}, README.zh-CN.md has ${zh.length}`);
  console.error('EN:', en.map(h => `H${h.level} ${h.text}`));
  console.error('ZH:', zh.map(h => `H${h.level} ${h.text}`));
  process.exit(1);
}
for (let i = 0; i < en.length; i++) {
  if (en[i].level !== zh[i].level) {
    console.error(`README heading #${i + 1} level mismatch: EN H${en[i].level} (${en[i].text}) vs ZH H${zh[i].level} (${zh[i].text})`);
    process.exit(1);
  }
}
console.log(`README parity OK (${en.length} matching headings).`);
