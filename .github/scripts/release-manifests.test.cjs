const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const crypto = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const repoRoot = path.resolve(__dirname, "..", "..");
const wingetManifestName = "caichangqing1120.MarkStack.yaml";

function requiredAssetNames(version) {
	const bare = version.startsWith("v") ? version.slice(1) : version;
	return {
		darwinArm64Zip: `markstack-${bare}-darwin-arm64.zip`,
		darwinAmd64Zip: `markstack-${bare}-darwin-amd64.zip`,
		windowsAmd64Zip: `markstack-${bare}-windows-amd64.zip`,
		windowsArm64Zip: `markstack-${bare}-windows-arm64.zip`,
		windowsAmd64Setup: `markstack-${bare}-windows-amd64-setup.exe`,
		windowsArm64Setup: `markstack-${bare}-windows-arm64-setup.exe`,
	};
}
const releaseWorkflowPath = path.join(repoRoot, ".github", "workflows", "release.yml");
const ciWorkflowPath = path.join(repoRoot, ".github", "workflows", "ci.yml");

function extractPackagingStepScript(workflow, name = "Generate and verify packaging manifests") {
	const marker = "      - name: " + name + "\n";
	const start = workflow.indexOf(marker);
	assert.ok(start >= 0, name + " step not found in release.yml");
	const after = workflow.slice(start + marker.length);
	const runMarker = "        run: |\n";
	const runStart = after.indexOf(runMarker);
	assert.ok(runStart >= 0, name + " step has no run script");
	const rest = after.slice(runStart + runMarker.length).split("\n");
	const lines = [];
	for (const line of rest) {
		if (line.trim() === "") {
			lines.push("");
			continue;
		}
		if (!line.startsWith("          ")) {
			break;
		}
		lines.push(line.slice(10));
	}
	return lines.join("\n").trimEnd() + "\n";
}

function makeFixture(t, tag = "v1.3.0") {
	const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "markstack-release-manifests-")));
	t.after(() => fs.rmSync(root, { recursive: true, force: true }));
	for (const rel of [
		"scripts/release-tag.sh",
		"scripts/sync-packaging-manifests.mjs",
		"packaging/homebrew/markstack.rb",
		"packaging/scoop/markstack.json",
		`packaging/winget/${wingetManifestName}`,
	]) {
		const dst = path.join(root, rel);
		fs.mkdirSync(path.dirname(dst), { recursive: true });
		fs.copyFileSync(path.join(repoRoot, rel), dst);
	}
	const version = tag.replace(/^beta-v/, "").replace(/^v/, "");
	const assets = requiredAssetNames(version);
	const checksumLines = [];
	for (const name of Object.values(assets)) {
		const content = `asset ${name} for ${version}\n`;
		fs.mkdirSync(path.join(root, "dist"), { recursive: true });
		fs.writeFileSync(path.join(root, "dist", name), content, "utf8");
		const digest = crypto.createHash("sha256").update(content).digest("hex");
		checksumLines.push(`${digest}  ./${name}`);
	}
	fs.writeFileSync(path.join(root, "dist", "SHA256SUMS"), `${checksumLines.join("\n")}\n`, "utf8");
	return { root, version };
}

function runStepScript(t, root, tag, script) {
	const env = { ...process.env };
	delete env.MARKSTACK_RELEASE_VERSION;
	delete env.MARKSTACK_RELEASE_CHANNEL;
	env.RELEASE_TAG = tag;
	env.RUNNER_TEMP = path.join(root, "runner-temp");
	fs.mkdirSync(env.RUNNER_TEMP, { recursive: true });
	return spawnSync("bash", ["-c", script], { cwd: root, env, encoding: "utf8" });
}

test("release workflow wires self-contained stable packaging manifests and ci fetches full history", () => {
	const release = fs.readFileSync(releaseWorkflowPath, "utf8");
	const ci = fs.readFileSync(ciWorkflowPath, "utf8");
	for (const expected of [
		"- uses: actions/setup-node@8fccf151e3ba8038c300f83b40c8fd1e94f9c5ce",
		'if: "!startsWith(github.ref_name, \'beta-v\')"',
		"source scripts/release-tag.sh",
		'markstack_parse_release_tag "$RELEASE_TAG"',
		'[[ "$MARKSTACK_RELEASE_CHANNEL" == "stable" && -n "${MARKSTACK_RELEASE_VERSION:-}" ]]',
		"node scripts/sync-packaging-manifests.mjs --version \"$MARKSTACK_RELEASE_VERSION\" --checksums dist/SHA256SUMS --root \"$stage\"",
		"node scripts/sync-packaging-manifests.mjs --version \"$MARKSTACK_RELEASE_VERSION\" --checksums dist/SHA256SUMS --root \"$stage\" --check",
		"shasum -a 256 -c SHA256SUMS",
		"name: packaging-manifests",
		`packaging/winget/${wingetManifestName}`,
		`dist/${wingetManifestName}`,
		`./${wingetManifestName}`,
	]) {
		assert.ok(release.includes(expected), `release.yml missing: ${expected}`);
	}
	const signIndex = release.indexOf("Sign and verify the update feed");
	const generateIndex = release.indexOf("Generate and verify packaging manifests");
	const publishIndex = release.indexOf("Publish verified assets on the existing tag");
	assert.ok(signIndex >= 0 && generateIndex > signIndex && publishIndex > generateIndex, "packaging step must sit between signing and publishing");

	const qualityStart = ci.indexOf("  quality:\n");
	const nextJob = ci.indexOf("  linux-internal-and-cross:\n", qualityStart);
	assert.ok(qualityStart >= 0 && nextJob > qualityStart);
	const quality = ci.slice(qualityStart, nextJob);
	assert.match(quality, /fetch-depth: 0/);
	assert.ok(quality.includes("scripts/sync-packaging-manifests.test.mjs"));
});

test("extracted packaging step script resolves version self-containedly and verifies SHA256SUMS", (t) => {
	const release = fs.readFileSync(releaseWorkflowPath, "utf8");
	const script = extractPackagingStepScript(release);
	const f = makeFixture(t, "v1.3.0");
	const result = runStepScript(t, f.root, "v1.3.0", script);
	assert.equal(result.status, 0, `${result.stdout}\n${result.stderr}`);
	const homebrew = fs.readFileSync(path.join(f.root, "dist", "markstack.rb"), "utf8");
	assert.match(homebrew, /version "1\.3\.0"/);
	assert.doesNotMatch(homebrew, /REPLACE_WITH_/);
	const sums = fs.readFileSync(path.join(f.root, "dist", "SHA256SUMS"), "utf8");
	assert.match(sums, /markstack\.rb/);
	assert.match(sums, /markstack\.json/);
	const wingetEscaped = wingetManifestName.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
	assert.match(sums, new RegExp(`\\./${wingetEscaped}`));
	const wingetPath = path.join(f.root, "dist", wingetManifestName);
	assert.ok(fs.existsSync(wingetPath), `dist/${wingetManifestName} must be published`);
	const wingetDigest = crypto.createHash("sha256").update(fs.readFileSync(wingetPath)).digest("hex");
	assert.ok(
		sums.split("\n").includes(`${wingetDigest}  ./${wingetManifestName}`),
		`SHA256SUMS must contain the digest line for ${wingetManifestName}`,
	);
	const verify = spawnSync("shasum", ["-a", "256", "-c", "SHA256SUMS"], { cwd: path.join(f.root, "dist"), encoding: "utf8" });
	assert.equal(verify.status, 0, `${verify.stdout}\n${verify.stderr}`);
});

test("packaging step rejects beta tags and missing manifests", (t) => {
	const release = fs.readFileSync(releaseWorkflowPath, "utf8");
	const script = extractPackagingStepScript(release);
	const beta = makeFixture(t, "beta-v1.3.0");
	const betaResult = runStepScript(t, beta.root, "beta-v1.3.0", script);
	assert.notEqual(betaResult.status, 0, "beta tag must not pass the stable assertion");

	const missing = makeFixture(t, "v1.3.0");
	fs.rmSync(path.join(missing.root, "packaging", "homebrew", "markstack.rb"));
	const missingResult = runStepScript(t, missing.root, "v1.3.0", script);
	assert.notEqual(missingResult.status, 0, "missing manifest must fail the step");
});

test("repository packaging placeholders and release tags stay untouched", () => {
	const homebrew = fs.readFileSync(path.join(repoRoot, "packaging", "homebrew", "markstack.rb"), "utf8");
	assert.match(homebrew, /version "1\.2\.0"/);
	assert.match(homebrew, /REPLACE_WITH_DARWIN_ARM64_ZIP_SHA256/);
	assert.match(homebrew, /REPLACE_WITH_DARWIN_AMD64_ZIP_SHA256/);
	const scoop = fs.readFileSync(path.join(repoRoot, "packaging", "scoop", "markstack.json"), "utf8");
	assert.match(scoop, /"version": "1\.2\.0"/);
	assert.match(scoop, /REPLACE_WITH_WINDOWS_AMD64_ZIP_SHA256/);
	assert.match(scoop, /REPLACE_WITH_WINDOWS_ARM64_ZIP_SHA256/);
	const winget = fs.readFileSync(path.join(repoRoot, "packaging", "winget", wingetManifestName), "utf8");
	assert.match(winget, /PackageVersion: 1\.2\.0/);
	assert.match(winget, /REPLACE_WITH_WINDOWS_AMD64_NSIS_SHA256/);
	assert.match(winget, /REPLACE_WITH_WINDOWS_ARM64_NSIS_SHA256/);
	const tags = spawnSync("git", ["-C", repoRoot, "tag", "-l", "v1.3.0", "beta-v1.3.0"], { encoding: "utf8" });
	assert.equal(tags.status, 0);
	assert.equal(tags.stdout.trim(), "", "test fixture tags must not exist in the repository");
});

test("release retries use the tagged code and reject changed source or an untrusted ref", (t) => {
	const workflow = fs.readFileSync(releaseWorkflowPath, "utf8");
	const pin = extractPackagingStepScript(workflow, "Pin release source");
	assert.doesNotMatch(workflow, /macos-14\b|\$\{?GITHUB_REF_NAME\b/);
	assert.equal(workflow.split("ref: ${{ needs.source.outputs.commit }}").length - 1, 4);
	assert.match(workflow, /needs: \[source, packages, native-tests\]/);
	const { root } = makeFixture(t);
	function git(...args) {
		const r = spawnSync("git", args, { cwd: root, encoding: "utf8" });
		assert.equal(r.status, 0, r.stderr);
		return r.stdout.trim();
	}
	git("init", "-q", "-b", "main");
	git("config", "user.name", "test");
	git("config", "user.email", "test@example.com");
	git("add", "scripts");
	git("commit", "-qm", "initial");
	const sha = git("rev-parse", "HEAD");
	git("tag", "-a", "v1.3.0", "-m", "stable");
	git("tag", "beta-v1.3.0");
	const output = path.join(root, "output");
	function resolve(tag, ref = "refs/heads/main", event = "workflow_dispatch") {
		fs.writeFileSync(output, "");
		const r = spawnSync("bash", ["-e", "-c", pin], {
			cwd: root, encoding: "utf8",
			env: { ...process.env, RELEASE_TAG: tag, GITHUB_REF: ref, GITHUB_EVENT_NAME: event,
				GITHUB_SHA: git("rev-parse", "HEAD"), GITHUB_OUTPUT: output },
		});
		assert.notEqual(r.status, null, String(r.error));
		if (r.status !== 0) assert.equal(fs.readFileSync(output, "utf8"), "");
		return r.status;
	}
	assert.equal(resolve("v1.3.0", "refs/tags/v1.3.0", "push"), 0);
	assert.equal(resolve("beta-v1.3.0", "refs/tags/beta-v1.3.0", "push"), 0);
	fs.mkdirSync(path.join(root, ".github/workflows"), { recursive: true });
	fs.writeFileSync(path.join(root, ".github/workflows/release.yml"), workflow);
	git("add", ".github");
	git("commit", "-qm", "repair workflow");
	assert.equal(resolve("v1.3.0"), 0);
	assert.equal(fs.readFileSync(output, "utf8").trim(), "commit=" + sha);
	for (const tag of ["", "main", "beta-v1.3.0", "v1.3.0^{}", "v1.3.1"]) assert.notEqual(resolve(tag), 0);
	assert.notEqual(resolve("v1.3.0", "refs/heads/topic"), 0);
	assert.notEqual(resolve("v1.3.0", "refs/tags/v1.3.0", "push"), 0);
	git("checkout", "-qb", "side");
	git("commit", "--allow-empty", "-qm", "outside main");
	git("tag", "v1.3.2");
	git("checkout", "-q", "main");
	assert.notEqual(resolve("v1.3.2"), 0);
	fs.writeFileSync(path.join(root, "app.go"), "package main\n");
	git("add", "app.go");
	git("commit", "-qm", "different application");
	assert.notEqual(resolve("v1.3.0"), 0);
});
