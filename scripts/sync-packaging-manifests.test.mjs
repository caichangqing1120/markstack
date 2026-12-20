import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
	MANIFEST_PATHS,
	normalizeVersion,
	parseChecksums,
	requiredAssetNames,
	syncPackagingManifests,
} from "./sync-packaging-manifests.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "..");
const scriptPath = path.join(__dirname, "sync-packaging-manifests.mjs");

function sha256Of(label) {
	return crypto.createHash("sha256").update(label).digest("hex");
}

function makeFixture(t, version = "1.2.21") {
	const tmpDir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "markstack-packaging-sync-")));
	t.after(() => fs.rmSync(tmpDir, { recursive: true, force: true }));

	const rootDir = path.join(tmpDir, "repo");
	for (const relPath of Object.values(MANIFEST_PATHS)) {
		const dst = path.join(rootDir, relPath);
		fs.mkdirSync(path.dirname(dst), { recursive: true });
		fs.copyFileSync(path.join(repoRoot, relPath), dst);
	}

	const assets = requiredAssetNames(version);
	const hashes = {
		darwinArm64Zip: sha256Of(`darwin-arm64-${version}`),
		darwinAmd64Zip: sha256Of(`darwin-amd64-${version}`),
		windowsAmd64Zip: sha256Of(`windows-amd64-zip-${version}`),
		windowsArm64Zip: sha256Of(`windows-arm64-zip-${version}`),
		windowsAmd64Setup: sha256Of(`windows-amd64-setup-${version}`),
		windowsArm64Setup: sha256Of(`windows-arm64-setup-${version}`),
	};

	const checksumsPath = path.join(tmpDir, "SHA256SUMS");
	const lines = [
		`${hashes.darwinArm64Zip}  ./${assets.darwinArm64Zip}`,
		`${hashes.darwinAmd64Zip}  ${assets.darwinAmd64Zip}`,
		`${hashes.windowsAmd64Zip.toUpperCase()}  ./${assets.windowsAmd64Zip}`,
		`${hashes.windowsArm64Zip}  ${assets.windowsArm64Zip}`,
		`${hashes.windowsAmd64Setup}  ./${assets.windowsAmd64Setup}`,
		`${hashes.windowsArm64Setup}  *${assets.windowsArm64Setup}`,
		`${sha256Of("latest-json")}  latest.json`,
		`${sha256Of("linux-deb")}  ./markstack_${version}_amd64.deb`,
	];
	fs.writeFileSync(checksumsPath, `${lines.join("\n")}\n`, "utf8");

	const snapshotManifests = () =>
		Object.fromEntries(
			Object.entries(MANIFEST_PATHS).map(([k, rel]) => [k, fs.readFileSync(path.join(rootDir, rel), "utf8")]),
		);

	return { tmpDir, rootDir, checksumsPath, assets, hashes, version, snapshotManifests };
}

test("write mode syncs Homebrew, Scoop, and Winget manifests and --check passes afterward", (t) => {
	const f = makeFixture(t, "1.2.21");

	// Initial placeholders must fail --check without modifying files.
	const before = f.snapshotManifests();
	const checkBefore = spawnSync(
		process.execPath,
		[scriptPath, "--version", "v1.2.21", "--checksums", f.checksumsPath, "--check", "--root", f.rootDir],
		{ encoding: "utf8" },
	);
	assert.notEqual(checkBefore.status, 0);
	assert.match(checkBefore.stderr, /out of sync/);
	assert.deepEqual(f.snapshotManifests(), before);

	// Sync in write mode (also verifies leading "v" is stripped).
	const writeRun = spawnSync(
		process.execPath,
		[scriptPath, "--version", "v1.2.21", "--checksums", f.checksumsPath, "--root", f.rootDir],
		{ encoding: "utf8" },
	);
	assert.equal(writeRun.status, 0, writeRun.stderr);
	assert.match(writeRun.stdout, /Updated packaging manifests for v1\.2\.21/);

	const after = f.snapshotManifests();

	// Verify Homebrew cask.
	assert.match(after.homebrew, /version "1\.2\.21"/);
	assert.match(after.homebrew, new RegExp(`sha256 arm:\\s+"${f.hashes.darwinArm64Zip}",`));
	assert.match(after.homebrew, new RegExp(`intel:\\s+"${f.hashes.darwinAmd64Zip}"`));
	assert.doesNotMatch(after.homebrew, /REPLACE_WITH_/);

	// Verify Scoop JSON manifest.
	const scoop = JSON.parse(after.scoop);
	assert.equal(scoop.version, "1.2.21");
	assert.equal(
		scoop.architecture["64bit"].url,
		"https://github.com/caichangqing1120/markstack/releases/download/v1.2.21/markstack-1.2.21-windows-amd64.zip",
	);
	assert.equal(scoop.architecture["64bit"].hash, f.hashes.windowsAmd64Zip);
	assert.equal(
		scoop.architecture.arm64.url,
		"https://github.com/caichangqing1120/markstack/releases/download/v1.2.21/markstack-1.2.21-windows-arm64.zip",
	);
	assert.equal(scoop.architecture.arm64.hash, f.hashes.windowsArm64Zip);

	// Verify Winget YAML manifest (uppercase 64-hex per Winget schema).
	assert.match(after.winget, /^PackageVersion: 1\.2\.21$/m);
	assert.match(
		after.winget,
		/Architecture: x64\n\s+InstallerType: nullsoft\n\s+InstallerUrl: https:\/\/github\.com\/caichangqing1120\/markstack\/releases\/download\/v1\.2\.21\/markstack-1\.2\.21-windows-amd64-setup\.exe\n\s+InstallerSha256: ([0-9A-F]{64})/,
	);
	assert.ok(after.winget.includes(`InstallerSha256: ${f.hashes.windowsAmd64Setup.toUpperCase()}`));
	assert.ok(after.winget.includes(`InstallerSha256: ${f.hashes.windowsArm64Setup.toUpperCase()}`));
	assert.doesNotMatch(after.winget, /REPLACE_WITH_/);

	// --check must now succeed.
	const checkAfter = spawnSync(
		process.execPath,
		[scriptPath, "--version", "1.2.21", "--checksums", f.checksumsPath, "--check", "--root", f.rootDir],
		{ encoding: "utf8" },
	);
	assert.equal(checkAfter.status, 0, checkAfter.stderr);
	assert.match(checkAfter.stdout, /verified for v1\.2\.21/);

	// Second write run is idempotent.
	const secondWrite = syncPackagingManifests({
		rootDir: f.rootDir,
		version: "1.2.21",
		checksumsPath: f.checksumsPath,
		check: false,
	});
	assert.deepEqual(secondWrite.updated, []);
});

test("--check detects drift including Winget lowercase hash or altered URL without modifying files", (t) => {
	const f = makeFixture(t, "1.3.0");
	syncPackagingManifests({ rootDir: f.rootDir, version: "1.3.0", checksumsPath: f.checksumsPath });

	// Mutate Winget InstallerSha256 to lowercase.
	const wingetFile = path.join(f.rootDir, MANIFEST_PATHS.winget);
	const mutatedWinget = fs
		.readFileSync(wingetFile, "utf8")
		.replace(f.hashes.windowsAmd64Setup.toUpperCase(), f.hashes.windowsAmd64Setup.toLowerCase());
	fs.writeFileSync(wingetFile, mutatedWinget, "utf8");

	const before = f.snapshotManifests();
	assert.throws(
		() => syncPackagingManifests({ rootDir: f.rootDir, version: "1.3.0", checksumsPath: f.checksumsPath, check: true }),
		(err) => {
			assert.match(err.message, /out of sync/);
			assert.deepEqual(err.drifted, [MANIFEST_PATHS.winget]);
			return true;
		},
	);
	assert.deepEqual(f.snapshotManifests(), before);
});

test("rejects missing required asset without modifying any manifest", (t) => {
	const f = makeFixture(t, "1.2.21");
	const before = f.snapshotManifests();

	const filtered = fs
		.readFileSync(f.checksumsPath, "utf8")
		.split("\n")
		.filter((line) => !line.includes(f.assets.windowsArm64Setup))
		.join("\n");
	fs.writeFileSync(f.checksumsPath, filtered, "utf8");

	const res = spawnSync(
		process.execPath,
		[scriptPath, "--version", "1.2.21", "--checksums", f.checksumsPath, "--root", f.rootDir],
		{ encoding: "utf8" },
	);
	assert.notEqual(res.status, 0);
	assert.match(res.stderr, /missing required release asset.*windows-arm64-setup\.exe/);
	assert.deepEqual(f.snapshotManifests(), before);
});

test("rejects invalid hex length, placeholder digests, and all-zero hashes without modifying files", (t) => {
	const cases = [
		{
			name: "short hex",
			mutate: (txt, f) => txt.replace(f.hashes.darwinArm64Zip, f.hashes.darwinArm64Zip.slice(0, 63)),
			pattern: /malformed checksum entry/,
		},
		{
			name: "non-hex placeholder",
			mutate: (txt, f) => txt.replace(f.hashes.darwinAmd64Zip, "REPLACE_WITH_DARWIN_AMD64_ZIP_SHA256"),
			pattern: /malformed checksum entry/,
		},
		{
			name: "all-zero hash",
			mutate: (txt, f) => txt.replace(f.hashes.windowsAmd64Zip.toUpperCase(), "0".repeat(64)),
			pattern: /all-zero placeholder/,
		},
		{
			name: "conflicting duplicate digest",
			mutate: (txt, f) => `${txt}${sha256Of("conflict")}  ${f.assets.darwinArm64Zip}\n`,
			pattern: /conflicting digests/,
		},
	];

	for (const tc of cases) {
		const f = makeFixture(t, "1.2.21");
		const before = f.snapshotManifests();
		const bad = tc.mutate(fs.readFileSync(f.checksumsPath, "utf8"), f);
		fs.writeFileSync(f.checksumsPath, bad, "utf8");

		const res = spawnSync(
			process.execPath,
			[scriptPath, "--version", "1.2.21", "--checksums", f.checksumsPath, "--root", f.rootDir],
			{ encoding: "utf8" },
		);
		assert.notEqual(res.status, 0, `${tc.name} should fail`);
		assert.match(res.stderr, tc.pattern, `${tc.name} stderr mismatch`);
		assert.deepEqual(f.snapshotManifests(), before, `${tc.name} must not modify manifests`);
	}
});

test("path traversal and symlink escapes are strictly rejected", (t) => {
	// 1. Version traversal strings.
	for (const badVersion of ["../1.2.3", "1.2.3/..", "1.2.3-..", "1.2.3\\foo", "v1.2"]) {
		assert.throws(() => normalizeVersion(badVersion));
	}

	// 2. Checksums filename traversal / nested path injection.
	const digest = sha256Of("payload");
	for (const badName of [
		"../markstack-1.2.21-darwin-arm64.zip",
		"./../markstack-1.2.21-darwin-arm64.zip",
		"subdir/markstack-1.2.21-darwin-arm64.zip",
		"subdir\\markstack-1.2.21-darwin-arm64.zip",
		"/etc/passwd",
	]) {
		assert.throws(() => parseChecksums(`${digest}  ${badName}\n`), /unsafe filename/);
	}

	// 3. Symlinked manifest file pointing outside rootDir.
	const f = makeFixture(t, "1.2.21");
	const outsideFile = path.join(f.tmpDir, "outside.rb");
	const originalOutside = fs.readFileSync(path.join(f.rootDir, MANIFEST_PATHS.homebrew), "utf8");
	fs.writeFileSync(outsideFile, originalOutside, "utf8");
	const homebrewPath = path.join(f.rootDir, MANIFEST_PATHS.homebrew);
	fs.unlinkSync(homebrewPath);
	fs.symlinkSync(outsideFile, homebrewPath);

	assert.throws(
		() => syncPackagingManifests({ rootDir: f.rootDir, version: "1.2.21", checksumsPath: f.checksumsPath }),
		/refusing symlink/,
	);
	assert.equal(fs.readFileSync(outsideFile, "utf8"), originalOutside);

	// 4. Symlinked packaging directory pointing outside rootDir.
	const fDir = makeFixture(t, "1.2.21");
	const outsidePkg = path.join(fDir.tmpDir, "outside-packaging");
	fs.renameSync(path.join(fDir.rootDir, "packaging"), outsidePkg);
	fs.symlinkSync(outsidePkg, path.join(fDir.rootDir, "packaging"));
	assert.throws(
		() => syncPackagingManifests({ rootDir: fDir.rootDir, version: "1.2.21", checksumsPath: fDir.checksumsPath }),
		/refusing symlink/,
	);

	// 5. Symlinked checksums file.
	const f2 = makeFixture(t, "1.2.21");
	const linkedSums = path.join(f2.tmpDir, "SHA256SUMS.link");
	fs.symlinkSync(f2.checksumsPath, linkedSums);
	assert.throws(
		() => syncPackagingManifests({ rootDir: f2.rootDir, version: "1.2.21", checksumsPath: linkedSums }),
		/must be a regular file/,
	);
});

test("CLI rejects unknown flags and missing required options", () => {
	const unknownFlag = spawnSync(process.execPath, [scriptPath, "--bogus"], { encoding: "utf8" });
	assert.notEqual(unknownFlag.status, 0);
	assert.match(unknownFlag.stderr, /unknown argument/);

	const missingArgs = spawnSync(process.execPath, [scriptPath, "--version", "1.2.21"], { encoding: "utf8" });
	assert.notEqual(missingArgs.status, 0);
	assert.match(missingArgs.stderr, /--checksums is required/);
});
