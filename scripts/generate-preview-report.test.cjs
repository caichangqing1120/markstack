'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const { generatePreviewReport, MIN_BYTES } = require('./generate-preview-report.cjs');

function writeSyntheticPng(filePath, width, height, totalBytes) {
	const buf = Buffer.alloc(totalBytes, 0xaa);
	Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]).copy(buf, 0);
	buf.writeUInt32BE(13, 8);
	buf.write('IHDR', 12, 'ascii');
	buf.writeUInt32BE(width, 16);
	buf.writeUInt32BE(height, 20);
	fs.writeFileSync(filePath, buf);
}

test('generatePreviewReport accepts valid PNGs and writes gallery + step summary', () => {
	const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'ms-preview-ok-'));
	const inDir = path.join(tmp, 'in');
	const outDir = path.join(tmp, 'out');
	const summaryFile = path.join(tmp, 'summary.md');
	fs.mkdirSync(inDir);

	writeSyntheticPng(path.join(inDir, 'a-general.png'), 2240, 1480, MIN_BYTES + 1024);
	writeSyntheticPng(path.join(inDir, 'b-sync.png'), 2240, 1480, MIN_BYTES + 2048);

	const res = generatePreviewReport(inDir, outDir, { minCount: 2, summaryPath: summaryFile });
	assert.equal(res.count, 2);
	assert.ok(fs.existsSync(path.join(outDir, 'images', 'a-general.png')));
	const html = fs.readFileSync(res.htmlPath, 'utf8');
	assert.match(html, /2240×1480/);
	const md = fs.readFileSync(summaryFile, 'utf8');
	assert.match(md, /a-general\.png.*PASS/);
});

test('generatePreviewReport rejects small or low-res PNG and enforces min-count', () => {
	const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'ms-preview-bad-'));
	const inDir = path.join(tmp, 'in');
	const outDir = path.join(tmp, 'out');
	fs.mkdirSync(inDir);

	writeSyntheticPng(path.join(inDir, 'lowres.png'), 300, 200, MIN_BYTES + 512);
	assert.throws(() => generatePreviewReport(inDir, outDir, { minCount: 1 }), /300x200/);

	writeSyntheticPng(path.join(inDir, 'lowres.png'), 1600, 900, MIN_BYTES + 512);
	assert.throws(() => generatePreviewReport(inDir, outDir, { minCount: 3 }), /--min-count=3/);
});
