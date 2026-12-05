#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');

const PNG_MAGIC = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
const MIN_WIDTH = 800;
const MIN_HEIGHT = 400;
const MIN_BYTES = 5120;

function validatePngFile(filePath) {
	const stat = fs.statSync(filePath);
	if (stat.size < MIN_BYTES) {
		return { ok: false, error: `size ${stat.size} < ${MIN_BYTES} bytes` };
	}
	const fd = fs.openSync(filePath, 'r');
	try {
		const header = Buffer.alloc(24);
		const read = fs.readSync(fd, header, 0, 24, 0);
		if (read < 24) {
			return { ok: false, error: `truncated header (${read} bytes)` };
		}
		if (!header.subarray(0, 8).equals(PNG_MAGIC)) {
			return { ok: false, error: 'invalid PNG signature' };
		}
		if (header.subarray(12, 16).toString('ascii') !== 'IHDR') {
			return { ok: false, error: 'missing IHDR chunk' };
		}
		const width = header.readUInt32BE(16);
		const height = header.readUInt32BE(20);
		if (width < MIN_WIDTH || height < MIN_HEIGHT) {
			return { ok: false, error: `dimensions ${width}x${height} below ${MIN_WIDTH}x${MIN_HEIGHT}` };
		}
		return { ok: true, width, height, bytes: stat.size };
	} finally {
		fs.closeSync(fd);
	}
}

function escapeHtml(str) {
	return String(str)
		.replace(/&/g, '&amp;')
		.replace(/</g, '&lt;')
		.replace(/>/g, '&gt;')
		.replace(/"/g, '&quot;');
}

function buildHtml(entries) {
	const cards = entries
		.map(
			(item) => `
      <figure class="card" data-src="images/${escapeHtml(item.name)}" data-title="${escapeHtml(item.name)}">
        <div class="thumb-wrap"><img src="images/${escapeHtml(item.name)}" alt="${escapeHtml(item.name)}" loading="lazy"></div>
        <figcaption>
          <span class="name">${escapeHtml(item.name)}</span>
          <span class="meta">${item.width}×${item.height} · ${(item.bytes / 1024).toFixed(1)} KB</span>
        </figcaption>
      </figure>`
		)
		.join('\n');

	return `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>MarkStack UI Preview Gallery</title>
  <style>
    :root { --bg:#f6f7f9; --card:#ffffff; --border:#e1e5ea; --ink:#1f252b; --muted:#636e77; --accent:#2367c4; }
    @media (prefers-color-scheme:dark) {
      :root { --bg:#111417; --card:#191e23; --border:#2b333b; --ink:#e6edf3; --muted:#95a1ad; --accent:#58a6ff; }
    }
    * { box-sizing:border-box; }
    body { margin:0; padding:28px 32px; font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif; background:var(--bg); color:var(--ink); }
    header { max-width:1440px; margin:0 auto 24px; display:flex; flex-wrap:wrap; align-items:baseline; justify-content:space-between; gap:12px; }
    h1 { margin:0; font-size:20px; font-weight:600; }
    .summary { color:var(--muted); font-size:13px; }
    .grid { max-width:1440px; margin:0 auto; display:grid; grid-template-columns:repeat(auto-fill,minmax(320px,1fr)); gap:18px; }
    .card { margin:0; background:var(--card); border:1px solid var(--border); border-radius:10px; overflow:hidden; cursor:zoom-in; transition:transform .12s ease,border-color .12s ease; }
    .card:hover { transform:translateY(-2px); border-color:var(--accent); }
    .thumb-wrap { aspect-ratio:16/10; background:var(--bg); overflow:hidden; display:flex; align-items:center; justify-content:center; }
    .thumb-wrap img { width:100%; height:100%; object-fit:contain; }
    figcaption { padding:10px 12px; display:flex; justify-content:space-between; gap:8px; align-items:center; border-top:1px solid var(--border); font-size:12px; }
    .name { font-weight:600; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
    .meta { color:var(--muted); white-space:nowrap; font-variant-numeric:tabular-nums; }
    dialog { border:none; border-radius:12px; padding:12px; max-width:94vw; max-height:92vh; background:var(--card); color:var(--ink); box-shadow:0 24px 60px rgba(0,0,0,.45); }
    dialog::backdrop { background:rgba(0,0,0,.72); }
    dialog img { max-width:90vw; max-height:82vh; display:block; border-radius:6px; }
    .dialog-bar { display:flex; justify-content:space-between; align-items:center; padding-top:8px; font-size:13px; }
    .close-btn { border:1px solid var(--border); background:transparent; color:var(--ink); border-radius:6px; padding:4px 10px; cursor:pointer; }
  </style>
</head>
<body>
  <header>
    <h1>MarkStack Headless UI Preview Gallery</h1>
    <div class="summary">${entries.length} screenshots verified (min ${MIN_WIDTH}×${MIN_HEIGHT}, ≥ ${(MIN_BYTES / 1024).toFixed(0)} KB)</div>
  </header>
  <main class="grid">${cards}
  </main>
  <dialog id="lightbox">
    <img id="lb-img" src="" alt="">
    <div class="dialog-bar"><span id="lb-title"></span><button class="close-btn" id="lb-close">Close</button></div>
  </dialog>
  <script>
    const dlg = document.getElementById('lightbox');
    const img = document.getElementById('lb-img');
    const title = document.getElementById('lb-title');
    document.querySelectorAll('.card').forEach((card) => {
      card.addEventListener('click', () => {
        img.src = card.dataset.src;
        img.alt = card.dataset.title;
        title.textContent = card.dataset.title;
        dlg.showModal();
      });
    });
    document.getElementById('lb-close').addEventListener('click', () => dlg.close());
    dlg.addEventListener('click', (e) => { if (e.target === dlg) dlg.close(); });
  </script>
</body>
</html>
`;
}

function generatePreviewReport(inputDir, outputDir, options = {}) {
	const minCount = Number.isInteger(options.minCount) ? options.minCount : 1;
	if (!fs.existsSync(inputDir)) {
		throw new Error(`Input directory does not exist: ${inputDir}`);
	}
	const files = fs
		.readdirSync(inputDir)
		.filter((f) => f.toLowerCase().endsWith('.png'))
		.sort();

	if (files.length < minCount) {
		throw new Error(`Found ${files.length} PNG screenshot(s), fewer than --min-count=${minCount}`);
	}

	const imagesOut = path.join(outputDir, 'images');
	fs.mkdirSync(imagesOut, { recursive: true });

	const verified = [];
	const failures = [];
	for (const name of files) {
		const srcPath = path.join(inputDir, name);
		const check = validatePngFile(srcPath);
		if (!check.ok) {
			failures.push(`${name}: ${check.error}`);
			continue;
		}
		fs.copyFileSync(srcPath, path.join(imagesOut, name));
		verified.push({ name, width: check.width, height: check.height, bytes: check.bytes });
	}
	if (failures.length > 0) {
		throw new Error(`PNG verification failed:\n${failures.join('\n')}`);
	}

	const htmlPath = path.join(outputDir, 'index.html');
	fs.writeFileSync(htmlPath, buildHtml(verified), 'utf8');

	const summaryPath = options.summaryPath ?? process.env.GITHUB_STEP_SUMMARY;
	if (summaryPath) {
		const rows = verified
			.map((v) => `| \`${v.name}\` | ${v.width}×${v.height} | ${(v.bytes / 1024).toFixed(1)} KB | PASS |`)
			.join('\n');
		const md = `\n### Headless UI Preview Verification (${verified.length} screenshots)\n\n| Screenshot | Resolution | Size | Status |\n| --- | --- | --- | --- |\n${rows}\n`;
		fs.appendFileSync(summaryPath, md, 'utf8');
	}

	return { count: verified.length, htmlPath, verified };
}

function parseCliArgs(argv) {
	const positional = [];
	let minCount = 1;
	for (const arg of argv) {
		if (arg.startsWith('--min-count=')) {
			minCount = Number.parseInt(arg.slice('--min-count='.length), 10);
			if (Number.isNaN(minCount) || minCount < 0) {
				throw new Error(`Invalid --min-count value: ${arg}`);
			}
		} else {
			positional.push(arg);
		}
	}
	if (positional.length < 2) {
		throw new Error('Usage: generate-preview-report.cjs <input-dir> <output-dir> [--min-count=N]');
	}
	return { inputDir: positional[0], outputDir: positional[1], minCount };
}

if (require.main === module) {
	try {
		const { inputDir, outputDir, minCount } = parseCliArgs(process.argv.slice(2));
		const result = generatePreviewReport(inputDir, outputDir, { minCount });
		console.log(`Verified ${result.count} PNG screenshot(s) -> ${result.htmlPath}`);
	} catch (err) {
		console.error(err.message);
		process.exit(1);
	}
}

module.exports = { generatePreviewReport, validatePngFile, MIN_WIDTH, MIN_HEIGHT, MIN_BYTES };
