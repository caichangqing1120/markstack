#!/usr/bin/env node
// Synchronizes and validates Homebrew, Scoop, and Winget packaging manifests
// from a verified release SHA256SUMS file.
//
// Usage:
//   node scripts/sync-packaging-manifests.mjs --version <semver> --checksums <SHA256SUMS> [--check] [--root <dir>]
//
// Refuses missing artifacts, malformed checksum lines, non-64-hex digests,
// all-zero hashes, placeholder hashes, and path-traversal or symlink escapes
// without modifying any manifest file.

import { lstatSync, readFileSync, realpathSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

export const DEFAULT_REPO_SLUG = "caichangqing1120/markstack";

export const MANIFEST_PATHS = Object.freeze({
	homebrew: "packaging/homebrew/markstack.rb",
	scoop: "packaging/scoop/markstack.json",
	winget: "packaging/winget/caichangqing1120.MarkStack.yaml",
});

const SEMVER_RE = /^\d+\.\d+\.\d+(?:[-.][0-9A-Za-z]+(?:\.[0-9A-Za-z]+)*)?$/;
const HEX64_RE = /^[0-9a-fA-F]{64}$/;
const ALL_ZERO_HASH_RE = /^0{64}$/;
const SAFE_ASSET_NAME_RE = /^[A-Za-z0-9._-]+$/;

export function normalizeVersion(raw) {
	if (typeof raw !== "string" || raw.trim() === "") {
		throw new Error("--version is required");
	}
	const trimmed = raw.trim();
	if (trimmed.includes("\0") || trimmed.includes("/") || trimmed.includes("\\") || trimmed.includes("..")) {
		throw new Error(`invalid --version value: ${JSON.stringify(raw)}`);
	}
	const bare = trimmed.startsWith("v") ? trimmed.slice(1) : trimmed;
	if (!SEMVER_RE.test(bare)) {
		throw new Error(`--version must be valid semver (got ${JSON.stringify(raw)})`);
	}
	return bare;
}

export function requiredAssetNames(version) {
	const bare = normalizeVersion(version);
	return Object.freeze({
		darwinArm64Zip: `markstack-${bare}-darwin-arm64.zip`,
		darwinAmd64Zip: `markstack-${bare}-darwin-amd64.zip`,
		windowsAmd64Zip: `markstack-${bare}-windows-amd64.zip`,
		windowsArm64Zip: `markstack-${bare}-windows-arm64.zip`,
		windowsAmd64Setup: `markstack-${bare}-windows-amd64-setup.exe`,
		windowsArm64Setup: `markstack-${bare}-windows-arm64-setup.exe`,
	});
}

function validateDigest(digest, context) {
	if (typeof digest !== "string" || !HEX64_RE.test(digest)) {
		throw new Error(`${context}: expected 64-character hex SHA-256 digest`);
	}
	if (ALL_ZERO_HASH_RE.test(digest)) {
		throw new Error(`${context}: refusing all-zero placeholder SHA-256 digest`);
	}
	return digest.toLowerCase();
}

function sanitizeChecksumFilename(rawPrefix, rawName, lineNo) {
	const prefix = rawPrefix || "";
	if (prefix !== "" && prefix !== "*" && prefix !== "./" && prefix !== "*./") {
		throw new Error(`SHA256SUMS line ${lineNo}: invalid filename prefix ${JSON.stringify(prefix + rawName)}`);
	}
	const trimmed = rawName.trim();
	if (trimmed === "") {
		throw new Error(`SHA256SUMS line ${lineNo}: missing filename`);
	}
	// Reject any path traversal, subdirectories, Windows separators, or control characters.
	if (
		trimmed.includes("..") ||
		trimmed.includes("/") ||
		trimmed.includes("\\") ||
		trimmed.includes("\0") ||
		!SAFE_ASSET_NAME_RE.test(trimmed)
	) {
		throw new Error(`SHA256SUMS line ${lineNo}: unsafe filename ${JSON.stringify(prefix + rawName)}`);
	}
	return trimmed;
}

export function parseChecksums(text) {
	if (typeof text !== "string") {
		throw new Error("checksums content must be a string");
	}
	const map = new Map();
	const lines = text.replace(/\r\n/g, "\n").split("\n");
	for (let i = 0; i < lines.length; i += 1) {
		const rawLine = lines[i];
		if (rawLine.trim() === "") continue;
		const lineNo = i + 1;
		// Standard shasum/sha256sum format: <64-hex><space><space|*>[./]<filename>
		const match = /^([0-9a-fA-F]{64})[ \t]+(\*(?:\.\/)?|\.\/)?([^\r\n]+)$/.exec(rawLine);
		if (!match) {
			throw new Error(`SHA256SUMS line ${lineNo}: malformed checksum entry`);
		}
		const digest = validateDigest(match[1], `SHA256SUMS line ${lineNo}`);
		const filename = sanitizeChecksumFilename(match[2], match[3], lineNo);
		const existing = map.get(filename);
		if (existing && existing !== digest) {
			throw new Error(`SHA256SUMS line ${lineNo}: conflicting digests for ${filename}`);
		}
		map.set(filename, digest);
	}
	return map;
}

export function extractRequiredHashes(checksumMap, version) {
	const assets = requiredAssetNames(version);
	const missing = [];
	const hashes = {};
	for (const [key, filename] of Object.entries(assets)) {
		const digest = checksumMap.get(filename);
		if (!digest) {
			missing.push(filename);
		} else {
			hashes[key] = validateDigest(digest, filename);
		}
	}
	if (missing.length > 0) {
		throw new Error(`SHA256SUMS missing required release asset(s): ${missing.join(", ")}`);
	}
	return { assets, hashes };
}

function assertSafePathWithinRoot(rootReal, relPath) {
	if (typeof relPath !== "string" || relPath.includes("\0") || relPath.includes("..") || relPath.startsWith("/") || relPath.startsWith("\\")) {
		throw new Error(`refusing unsafe manifest path: ${JSON.stringify(relPath)}`);
	}
	const fullPath = resolve(rootReal, relPath);
	const rel = relative(rootReal, fullPath);
	if (rel === "" || rel.startsWith("..") || rel.includes(`..${process.platform === "win32" ? "\\" : "/"}`)) {
		throw new Error(`manifest path escapes repository root: ${relPath}`);
	}
	// Walk every path segment under rootReal and refuse symlinks.
	const parts = relPath.split("/");
	let cursor = rootReal;
	for (const part of parts) {
		cursor = join(cursor, part);
		const st = lstatSync(cursor);
		if (st.isSymbolicLink()) {
			throw new Error(`refusing symlink in manifest path: ${cursor}`);
		}
	}
	const finalReal = realpathSync(fullPath);
	const realRel = relative(rootReal, finalReal);
	if (realRel === "" || realRel.startsWith("..")) {
		throw new Error(`manifest realpath escapes repository root: ${relPath}`);
	}
	return fullPath;
}

function replaceExactlyOnce(source, regex, replacementFn, label) {
	const flags = regex.flags.includes("g") ? regex.flags : `${regex.flags}g`;
	const globalRe = new RegExp(regex.source, flags);
	let count = 0;
	const updated = source.replace(globalRe, (...args) => {
		count += 1;
		return replacementFn(...args);
	});
	if (count !== 1) {
		throw new Error(`${label}: expected exactly 1 match, found ${count}`);
	}
	return updated;
}

export function renderHomebrewManifest(source, version, hashes) {
	let content = source.replace(/\r\n/g, "\n");
	content = replaceExactlyOnce(
		content,
		/^([ \t]*version[ \t]+)"[^"]*"/m,
		(_, prefix) => `${prefix}"${version}"`,
		"homebrew version",
	);
	content = replaceExactlyOnce(
		content,
		/^([ \t]*sha256[ \t]+arm:[ \t]*)"[^"]*"(,?)$/m,
		(_, prefix, comma) => `${prefix}"${hashes.darwinArm64Zip}"${comma}`,
		"homebrew arm sha256",
	);
	content = replaceExactlyOnce(
		content,
		/^([ \t]*intel:[ \t]*)"[^"]*"$/m,
		(_, prefix) => `${prefix}"${hashes.darwinAmd64Zip}"`,
		"homebrew intel sha256",
	);
	if (!content.includes(`https://github.com/${DEFAULT_REPO_SLUG}/releases/download/v#{version}/markstack-#{version}-darwin-#{arch}.zip`)) {
		throw new Error("homebrew url template mismatch");
	}
	return content;
}

export function renderScoopManifest(source, version, hashes) {
	let parsed;
	try {
		parsed = JSON.parse(source);
	} catch (err) {
		throw new Error(`scoop manifest is invalid JSON: ${err.message}`);
	}
	if (!parsed || typeof parsed !== "object" || !parsed.architecture || !parsed.architecture["64bit"] || !parsed.architecture.arm64) {
		throw new Error("scoop manifest missing architecture.64bit or architecture.arm64");
	}
	const base = `https://github.com/${DEFAULT_REPO_SLUG}/releases/download/v${version}`;
	parsed.version = version;
	parsed.architecture["64bit"].url = `${base}/markstack-${version}-windows-amd64.zip`;
	parsed.architecture["64bit"].hash = hashes.windowsAmd64Zip;
	parsed.architecture.arm64.url = `${base}/markstack-${version}-windows-arm64.zip`;
	parsed.architecture.arm64.hash = hashes.windowsArm64Zip;
	return `${JSON.stringify(parsed, null, 4)}\n`;
}

export function renderWingetManifest(source, version, hashes) {
	let content = source.replace(/\r\n/g, "\n");
	content = replaceExactlyOnce(
		content,
		/^(PackageVersion:[ \t]*)[^\n]+$/m,
		(_, prefix) => `${prefix}${version}`,
		"winget PackageVersion",
	);

	const base = `https://github.com/${DEFAULT_REPO_SLUG}/releases/download/v${version}`;
	const targets = {
		x64: {
			url: `${base}/markstack-${version}-windows-amd64-setup.exe`,
			sha256: hashes.windowsAmd64Setup.toUpperCase(),
			seenUrl: 0,
			seenSha: 0,
		},
		arm64: {
			url: `${base}/markstack-${version}-windows-arm64-setup.exe`,
			sha256: hashes.windowsArm64Setup.toUpperCase(),
			seenUrl: 0,
			seenSha: 0,
		},
	};

	const lines = content.split("\n");
	let inInstallers = false;
	let currentArch = null;
	for (let i = 0; i < lines.length; i += 1) {
		const line = lines[i];
		if (/^Installers:[ \t]*$/.test(line)) {
			inInstallers = true;
			currentArch = null;
			continue;
		}
		if (inInstallers && /^[^\s#]/.test(line)) {
			inInstallers = false;
			currentArch = null;
			continue;
		}
		if (!inInstallers) continue;

		const archMatch = /^[ \t]*-[ \t]*Architecture:[ \t]*(\S+)[ \t]*$/.exec(line);
		if (archMatch) {
			currentArch = archMatch[1];
			continue;
		}
		if (!currentArch || !targets[currentArch]) continue;

		const urlMatch = /^([ \t]*InstallerUrl:[ \t]*).+$/.exec(line);
		if (urlMatch) {
			lines[i] = `${urlMatch[1]}${targets[currentArch].url}`;
			targets[currentArch].seenUrl += 1;
			continue;
		}
		const shaMatch = /^([ \t]*InstallerSha256:[ \t]*).+$/.exec(line);
		if (shaMatch) {
			lines[i] = `${shaMatch[1]}${targets[currentArch].sha256}`;
			targets[currentArch].seenSha += 1;
		}
	}

	for (const [arch, state] of Object.entries(targets)) {
		if (state.seenUrl !== 1 || state.seenSha !== 1) {
			throw new Error(`winget installer ${arch}: expected 1 InstallerUrl and 1 InstallerSha256, found url=${state.seenUrl} sha=${state.seenSha}`);
		}
	}

	return lines.join("\n");
}

function atomicWriteFile(filePath, content) {
	const tempPath = join(dirname(filePath), `.${process.pid}.${Date.now()}.tmp`);
	try {
		writeFileSync(tempPath, content, { encoding: "utf8", mode: 0o644 });
		renameSync(tempPath, filePath);
	} catch (err) {
		rmSync(tempPath, { force: true });
		throw err;
	}
}

export function syncPackagingManifests({ rootDir, version, checksumsPath, check = false }) {
	const bareVersion = normalizeVersion(version);
	if (typeof checksumsPath !== "string" || checksumsPath.trim() === "") {
		throw new Error("--checksums is required");
	}
	if (checksumsPath.includes("\0")) {
		throw new Error("invalid --checksums path");
	}
	const resolvedRoot = realpathSync(resolve(rootDir));
	if (!lstatSync(resolvedRoot).isDirectory()) {
		throw new Error(`--root must be a directory: ${rootDir}`);
	}
	const resolvedChecksums = resolve(checksumsPath);
	const checksumStat = lstatSync(resolvedChecksums);
	if (checksumStat.isSymbolicLink() || !checksumStat.isFile()) {
		throw new Error(`--checksums must be a regular file: ${checksumsPath}`);
	}

	const checksumMap = parseChecksums(readFileSync(resolvedChecksums, "utf8"));
	const { hashes } = extractRequiredHashes(checksumMap, bareVersion);

	const entries = [
		{
			key: "homebrew",
			relPath: MANIFEST_PATHS.homebrew,
			render: (src) => renderHomebrewManifest(src, bareVersion, hashes),
		},
		{
			key: "scoop",
			relPath: MANIFEST_PATHS.scoop,
			render: (src) => renderScoopManifest(src, bareVersion, hashes),
		},
		{
			key: "winget",
			relPath: MANIFEST_PATHS.winget,
			render: (src) => renderWingetManifest(src, bareVersion, hashes),
		},
	];

	// Phase 1: Validate all manifest paths and compute all rendered outputs in memory before any write.
	const plan = entries.map((entry) => {
		const fullPath = assertSafePathWithinRoot(resolvedRoot, entry.relPath);
		const current = readFileSync(fullPath, "utf8").replace(/\r\n/g, "\n");
		const expected = entry.render(current);
		return {
			...entry,
			fullPath,
			changed: current !== expected,
			expected,
		};
	});

	if (check) {
		const drifted = plan.filter((item) => item.changed).map((item) => item.relPath);
		if (drifted.length > 0) {
			const error = new Error(`packaging manifests out of sync for v${bareVersion}: ${drifted.join(", ")}`);
			error.drifted = drifted;
			throw error;
		}
		return { version: bareVersion, check: true, updated: [] };
	}

	// Phase 2: All validations passed; write updated manifests atomically.
	const updated = [];
	for (const item of plan) {
		if (item.changed) {
			atomicWriteFile(item.fullPath, item.expected);
			updated.push(item.relPath);
		}
	}
	return { version: bareVersion, check: false, updated };
}

export function parseArgs(argv) {
	const options = {
		version: "",
		checksums: "",
		check: false,
		rootDir: resolve(dirname(fileURLToPath(import.meta.url)), ".."),
	};
	for (let i = 0; i < argv.length; i += 1) {
		const arg = argv[i];
		if (arg === "--check") {
			options.check = true;
		} else if (arg === "--version") {
			if (i + 1 >= argv.length) throw new Error("--version requires a value");
			options.version = argv[++i];
		} else if (arg.startsWith("--version=")) {
			options.version = arg.slice("--version=".length);
		} else if (arg === "--checksums") {
			if (i + 1 >= argv.length) throw new Error("--checksums requires a value");
			options.checksums = argv[++i];
		} else if (arg.startsWith("--checksums=")) {
			options.checksums = arg.slice("--checksums=".length);
		} else if (arg === "--root") {
			if (i + 1 >= argv.length) throw new Error("--root requires a value");
			options.rootDir = argv[++i];
		} else if (arg.startsWith("--root=")) {
			options.rootDir = arg.slice("--root=".length);
		} else if (arg === "-h" || arg === "--help") {
			options.help = true;
		} else {
			throw new Error(`unknown argument: ${arg}`);
		}
	}
	return options;
}

export function main(argv = process.argv.slice(2)) {
	const options = parseArgs(argv);
	if (options.help) {
		console.log("Usage: node scripts/sync-packaging-manifests.mjs --version <semver> --checksums <SHA256SUMS> [--check] [--root <dir>]");
		return 0;
	}
	const result = syncPackagingManifests({
		rootDir: options.rootDir,
		version: options.version,
		checksumsPath: options.checksums,
		check: options.check,
	});
	if (result.check) {
		console.log(`Packaging manifests verified for v${result.version}.`);
	} else if (result.updated.length === 0) {
		console.log(`Packaging manifests already up to date for v${result.version}.`);
	} else {
		console.log(`Updated packaging manifests for v${result.version}: ${result.updated.join(", ")}`);
	}
	return 0;
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
	try {
		process.exitCode = main(process.argv.slice(2));
	} catch (err) {
		console.error(`error: ${err.message}`);
		process.exitCode = 1;
	}
}
