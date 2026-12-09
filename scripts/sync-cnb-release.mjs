#!/usr/bin/env node
// Mirrors a published GitHub Release and all of its assets (full packages,
// multi-base *.patch delta files, latest.json, latest.json.sig, release-notes.md,
// SHA256SUMS, and THIRD-PARTY-NOTICES.txt) to CNB Releases
// (https://cnb.cool/caichangqing1120/markstack/-/releases).
//
// GitHub remains the source of record. Every asset is uploaded byte-for-byte
// unmodified so the embedded Ed25519 public key and SHA-256 checksums verify
// identically across both download hosts.
//
// Usage:
//   node scripts/sync-cnb-release.mjs --github-release release.json --assets-dir DIR [options]
//
// Options:
//   --github-release FILE   JSON output from `gh release view TAG --json tagName,name,body,targetCommitish,isPrerelease`
//   --assets-dir DIR        Directory populated by `gh release download TAG --dir DIR`
//   --repo OWNER/REPO       CNB repository slug (default: CNB_REPOSITORY or "caichangqing1120/markstack")
//   --make-latest           Set make_latest="true" on stable releases
//   --overwrite-existing    Re-upload and overwrite assets even if already present (used for rolling `beta` feed)
//
// Environment:
//   CNB_TOKEN               Required CNB access token with release write permissions
//   CNB_REPOSITORY          Optional repository override (default: "caichangqing1120/markstack")
//   CNB_API_BASE            Optional API host override (default: "https://api.cnb.cool")
//   CNB_UPLOAD_CONCURRENCY  Optional upload concurrency (default: "4")
//   CNB_UPLOAD_TIMEOUT_MS   Optional per-asset PUT total timeout in ms (default: "900000")
//   CNB_RETRY_DELAY_MS      Optional base retry backoff in ms (default: "5000")

import { createReadStream, lstatSync, readdirSync, readFileSync, statSync } from "node:fs";
import { request as httpRequest } from "node:http";
import { request as httpsRequest } from "node:https";
import { basename, join } from "node:path";
import { pathToFileURL } from "node:url";

export const DEFAULT_API_BASE = "https://api.cnb.cool";
export const DEFAULT_REPOSITORY = "caichangqing1120/markstack";
export const DEFAULT_CONCURRENCY = 4;
export const DEFAULT_UPLOAD_TIMEOUT_MS = 900_000;
export const DEFAULT_IDLE_TIMEOUT_MS = 120_000;
export const DEFAULT_API_TIMEOUT_MS = 60_000;
export const MAX_BUFFER_UPLOAD_BYTES = 64 * 1024 * 1024;
export const MAX_ATTEMPTS = 4;
export const DEFAULT_RETRY_DELAY_MS = 5000;

function formatError(error) {
	if (!error) return "unknown error";
	const parts = [error.message || String(error)];
	const cause = error.cause;
	if (cause && typeof cause === "object") {
		const detail = [cause.code, cause.message].filter(Boolean).join(": ");
		if (detail) parts.push(`(${detail})`);
	} else if (error.code) {
		parts.push(`(${error.code})`);
	}
	return parts.join(" ");
}

function putAssetViaNodeHttp(uploadUrl, filePath, size, { idleTimeoutMs, uploadTimeoutMs }) {
	return new Promise((resolve, reject) => {
		const isHttps = uploadUrl.protocol === "https:";
		const requester = isHttps ? httpsRequest : httpRequest;
		const options = {
			method: "PUT",
			headers: {
				"Content-Type": "application/octet-stream",
				"Content-Length": `${size}`,
			},
			signal: AbortSignal.timeout(uploadTimeoutMs),
		};
		if (!uploadUrl.hostname.includes(":")) {
			options.family = 4;
		}
		const req = requester(uploadUrl, options, (res) => {
			const chunks = [];
			res.on("data", (chunk) => chunks.push(chunk));
			res.on("end", () => {
				const bodyText = Buffer.concat(chunks).toString("utf8");
				resolve({
					ok: res.statusCode >= 200 && res.statusCode < 300,
					status: res.statusCode || 0,
					text: async () => bodyText,
				});
			});
			res.on("error", reject);
		});
		req.setTimeout(idleTimeoutMs, () => {
			req.destroy(new Error(`CNB upload socket idle timeout after ${Math.round(idleTimeoutMs / 1000)}s`));
		});
		req.on("error", reject);
		if (size <= MAX_BUFFER_UPLOAD_BYTES) {
			req.end(readFileSync(filePath));
		} else {
			const stream = createReadStream(filePath, { highWaterMark: 1024 * 1024 });
			stream.on("error", (err) => req.destroy(err));
			stream.pipe(req);
		}
	});
}

const REPO_SEGMENT_RE = /^[A-Za-z0-9_.-]+$/;

export function validateRepositorySlug(repository) {
	if (typeof repository !== "string" || !repository.includes("/")) {
		throw new Error(`invalid CNB repository slug: ${repository}`);
	}
	const segments = repository.split("/");
	if (segments.length < 2) {
		throw new Error(`invalid CNB repository slug: ${repository}`);
	}
	for (const seg of segments) {
		if (!seg || seg === "." || seg === ".." || !REPO_SEGMENT_RE.test(seg)) {
			throw new Error(`invalid CNB repository slug: ${repository}`);
		}
	}
	return repository;
}

export function validateTagName(tag) {
	if (typeof tag !== "string" || !tag.trim()) {
		throw new Error("the GitHub release JSON names no tagName");
	}
	if (tag === "." || tag === ".." || tag.includes("..") || /[\\/\s\0]/.test(tag)) {
		throw new Error(`unsafe release tagName: ${tag}`);
	}
	return tag;
}

export function parseArgs(argv, env = process.env) {
	const args = {
		token: env.CNB_TOKEN || "",
		apiBase: env.CNB_API_BASE || DEFAULT_API_BASE,
		repository: env.CNB_REPOSITORY || DEFAULT_REPOSITORY,
		concurrency: Number.parseInt(env.CNB_UPLOAD_CONCURRENCY || `${DEFAULT_CONCURRENCY}`, 10),
		uploadTimeoutMs: Number.parseInt(env.CNB_UPLOAD_TIMEOUT_MS || `${DEFAULT_UPLOAD_TIMEOUT_MS}`, 10),
		retryDelayMs: Number.parseInt(env.CNB_RETRY_DELAY_MS || `${DEFAULT_RETRY_DELAY_MS}`, 10),
		githubRelease: "",
		assetsDir: "",
		overwrite: false,
		makeLatest: false,
	};
	for (let index = 0; index < argv.length; index++) {
		const arg = argv[index];
		if (arg === "--github-release") args.githubRelease = argv[++index] || "";
		else if (arg === "--assets-dir") args.assetsDir = argv[++index] || "";
		else if (arg === "--repo") args.repository = argv[++index] || "";
		else if (arg === "--overwrite-existing") args.overwrite = true;
		else if (arg === "--make-latest") args.makeLatest = true;
		else throw new Error(`unknown argument: ${arg}`);
	}
	if (!args.token) throw new Error("CNB_TOKEN is required");
	if (!args.githubRelease || !args.assetsDir) {
		throw new Error(
			"usage: sync-cnb-release.mjs --github-release release.json --assets-dir DIR [--repo owner/repo] [--overwrite-existing] [--make-latest]",
		);
	}
	validateRepositorySlug(args.repository);
	if (!Number.isInteger(args.concurrency) || args.concurrency < 1) {
		throw new Error("CNB_UPLOAD_CONCURRENCY must be a positive integer");
	}
	if (!Number.isInteger(args.uploadTimeoutMs) || args.uploadTimeoutMs < 1000) {
		throw new Error("CNB_UPLOAD_TIMEOUT_MS must be an integer >= 1000");
	}
	if (!Number.isInteger(args.retryDelayMs) || args.retryDelayMs < 0) {
		throw new Error("CNB_RETRY_DELAY_MS must be a non-negative integer");
	}
	return args;
}

export class CnbClient {
	constructor({
		apiBase = DEFAULT_API_BASE,
		repository = DEFAULT_REPOSITORY,
		token,
		uploadTimeoutMs = DEFAULT_UPLOAD_TIMEOUT_MS,
		apiTimeoutMs = DEFAULT_API_TIMEOUT_MS,
		fetchImpl = globalThis.fetch,
	}) {
		if (!token) throw new Error("CNB_TOKEN is required");
		validateRepositorySlug(repository);
		const parsedBase = new URL(apiBase);
		if (parsedBase.protocol !== "https:" && parsedBase.protocol !== "http:") {
			throw new Error(`unsupported CNB_API_BASE protocol: ${parsedBase.protocol}`);
		}
		this.apiBase = apiBase.replace(/\/+$/, "");
		this.apiOrigin = parsedBase.origin;
		this.apiProtocol = parsedBase.protocol;
		this.repository = repository;
		this.token = token;
		this.uploadTimeoutMs = uploadTimeoutMs;
		this.apiTimeoutMs = apiTimeoutMs;
		this.fetchImpl = fetchImpl;
	}

	// ensureRelease creates the CNB release when absent and synchronizes its
	// title, body, prerelease flag, and optional make_latest pointer.
	async ensureRelease(tag, githubRelease, { makeLatest = false } = {}) {
		validateTagName(tag);
		const metadata = {
			name: githubRelease.name || tag,
			body: githubRelease.body || "",
			prerelease: Boolean(githubRelease.isPrerelease),
			...(makeLatest ? { make_latest: "true" } : {}),
		};
		const existing = await this.request(
			"GET",
			`/${this.repository}/-/releases/tags/${encodeURIComponent(tag)}`,
			null,
			true,
		);
		if (!existing) {
			return this.request("POST", `/${this.repository}/-/releases`, {
				tag_name: tag,
				target_commitish: githubRelease.targetCommitish || "",
				...metadata,
			});
		}
		const releaseId = String(existing.id ?? "");
		if (!releaseId || releaseId.includes("/") || releaseId.includes("..")) {
			throw new Error(`CNB returned invalid release id for ${tag}`);
		}
		await this.request("PATCH", `/${this.repository}/-/releases/${encodeURIComponent(releaseId)}`, metadata);
		return existing;
	}

	async uploadAsset(releaseId, filePath, overwrite = false) {
		const safeId = String(releaseId ?? "");
		if (!safeId || safeId.includes("/") || safeId.includes("..")) {
			throw new Error("invalid CNB release id");
		}
		const assetName = basename(filePath);
		if (!assetName || assetName === "." || assetName === ".." || /[\\/]/.test(assetName)) {
			throw new Error(`unsafe asset filename: ${assetName}`);
		}
		const size = statSync(filePath).size;
		const target = await this.request(
			"POST",
			`/${this.repository}/-/releases/${encodeURIComponent(safeId)}/asset-upload-url`,
			{
				asset_name: assetName,
				size,
				overwrite: Boolean(overwrite),
			},
		);
		if (!target || typeof target.upload_url !== "string" || typeof target.verify_url !== "string") {
			throw new Error(`CNB asset-upload-url response missing upload_url or verify_url for ${assetName}`);
		}

		const uploadUrl = new URL(target.upload_url, this.apiBase);
		if (uploadUrl.protocol !== "https:" && uploadUrl.protocol !== this.apiProtocol) {
			throw new Error(`refusing non-HTTPS CNB upload_url protocol: ${uploadUrl.protocol}`);
		}
		const startedAt = Date.now();
		let upload;
		if (this.fetchImpl === globalThis.fetch) {
			upload = await putAssetViaNodeHttp(uploadUrl, filePath, size, {
				idleTimeoutMs: DEFAULT_IDLE_TIMEOUT_MS,
				uploadTimeoutMs: this.uploadTimeoutMs,
			});
		} else {
			const putInit = {
				method: "PUT",
				headers: {
					"Content-Type": "application/octet-stream",
					"Content-Length": `${size}`,
				},
				signal: AbortSignal.timeout(this.uploadTimeoutMs),
			};
			if (size <= MAX_BUFFER_UPLOAD_BYTES) {
				putInit.body = readFileSync(filePath);
			} else {
				putInit.body = createReadStream(filePath, { highWaterMark: 4 * 1024 * 1024 });
				putInit.duplex = "half";
			}
			upload = await this.fetchImpl(uploadUrl.href, putInit);
		}
		if (!upload.ok) {
			throw new Error(`CNB object upload failed with ${upload.status}: ${await upload.text()}`);
		}

		// verify_url receives Authorization: Bearer <CNB_TOKEN>, so strictly enforce same-origin with apiBase.
		const verifyUrl = new URL(decodeURIComponent(target.verify_url), this.apiBase);
		if (verifyUrl.origin !== this.apiOrigin) {
			throw new Error(`refusing cross-origin CNB verify_url (${verifyUrl.origin} !== ${this.apiOrigin})`);
		}
		const verify = await this.fetchImpl(verifyUrl.href, {
			method: "POST",
			headers: this.headers(),
			signal: AbortSignal.timeout(this.apiTimeoutMs),
		});
		if (!verify.ok) {
			throw new Error(`CNB upload confirmation failed with ${verify.status}: ${await verify.text()}`);
		}
		return { size, elapsedMs: Math.max(1, Date.now() - startedAt) };
	}

	async request(method, path, body = null, allow404 = false) {
		const response = await this.fetchImpl(`${this.apiBase}${path}`, {
			method,
			headers: this.headers(body !== null),
			body: body === null ? undefined : JSON.stringify(body),
			signal: AbortSignal.timeout(this.apiTimeoutMs),
		});
		if (allow404 && response.status === 404) return null;
		if (!response.ok) {
			throw new Error(`CNB API ${method} ${path} failed with ${response.status}: ${await response.text()}`);
		}
		const text = await response.text();
		if (!text.trim()) return null;
		return JSON.parse(text);
	}

	headers(json = false) {
		return {
			Accept: "application/vnd.cnb.api+json",
			Authorization: `Bearer ${this.token}`,
			...(json ? { "Content-Type": "application/json" } : {}),
		};
	}
}

export async function uploadWithRetry(
	client,
	releaseId,
	filePath,
	overwrite = false,
	{ maxAttempts = MAX_ATTEMPTS, retryDelayMs = DEFAULT_RETRY_DELAY_MS, logger = console } = {},
) {
	const name = basename(filePath);
	for (let attempt = 1; attempt <= maxAttempts; attempt++) {
		try {
			logger.log(`${name}: uploading (attempt ${attempt}/${maxAttempts})`);
			const stats = await client.uploadAsset(releaseId, filePath, overwrite);
			if (stats && Number.isFinite(stats.size) && Number.isFinite(stats.elapsedMs)) {
				const mb = stats.size / (1024 * 1024);
				const sec = stats.elapsedMs / 1000;
				const rate = sec > 0 ? mb / sec : 0;
				logger.log(`${name}: uploaded ${mb.toFixed(2)} MiB in ${sec.toFixed(1)}s (${rate.toFixed(2)} MiB/s)`);
			} else {
				logger.log(`${name}: uploaded`);
			}
			return;
		} catch (error) {
			if (attempt === maxAttempts) throw error;
			const delay = 2 ** (attempt - 1) * retryDelayMs;
			logger.warn(`${name}: ${formatError(error)}; retrying in ${delay / 1000}s`);
			await new Promise((resolve) => setTimeout(resolve, delay));
		}
	}
}

// localAssets returns regular non-hidden files in dir sorted largest first so
// large installer archives begin uploading before small metadata/signature files.
export function localAssets(dir) {
	return readdirSync(dir)
		.filter((name) => !name.startsWith("."))
		.map((name) => join(dir, name))
		.filter((filePath) => {
			const lst = lstatSync(filePath);
			return !lst.isSymbolicLink() && lst.isFile();
		})
		.sort((left, right) => statSync(right).size - statSync(left).size || basename(left).localeCompare(basename(right)));
}

export async function mapWithConcurrency(items, concurrency, worker) {
	if (items.length === 0) return;
	let next = 0;
	async function run() {
		while (next < items.length) {
			const index = next++;
			await worker(items[index]);
		}
	}
	await Promise.all(Array.from({ length: Math.min(concurrency, items.length) }, run));
}

export async function syncCnbRelease({
	githubRelease,
	assetsDir,
	token,
	apiBase = DEFAULT_API_BASE,
	repository = DEFAULT_REPOSITORY,
	concurrency = DEFAULT_CONCURRENCY,
	uploadTimeoutMs = DEFAULT_UPLOAD_TIMEOUT_MS,
	overwrite = false,
	makeLatest = false,
	retryDelayMs = DEFAULT_RETRY_DELAY_MS,
	fetchImpl = globalThis.fetch,
	logger = console,
}) {
	const tag = validateTagName(githubRelease?.tagName);
	const client = new CnbClient({ apiBase, repository, token, uploadTimeoutMs, fetchImpl });
	const release = await client.ensureRelease(tag, githubRelease, { makeLatest });
	const mirrored = new Set((release?.assets || []).map((asset) => asset.name));
	const local = localAssets(assetsDir);
	const pending = overwrite ? local : local.filter((filePath) => !mirrored.has(basename(filePath)));
	const syncStartedAt = Date.now();
	logger.log(
		`CNB release ${tag} (node ${process.version}, concurrency=${concurrency}): ${mirrored.size} asset(s) already on mirror, ${pending.length} to upload${overwrite ? " (overwrite enabled)" : ""}.`,
	);
	await mapWithConcurrency(pending, concurrency, (filePath) =>
		uploadWithRetry(client, release.id, filePath, overwrite, { retryDelayMs, logger }),
	);
	logger.log(
		`CNB release ${tag}: finished ${pending.length} upload(s) in ${((Date.now() - syncStartedAt) / 1000).toFixed(1)}s.`,
	);
	return {
		releaseId: release.id,
		alreadyMirrored: mirrored.size,
		uploaded: pending.map((filePath) => basename(filePath)),
	};
}

export async function main(argv = process.argv.slice(2), env = process.env) {
	const args = parseArgs(argv, env);
	const githubRelease = JSON.parse(readFileSync(args.githubRelease, "utf8"));
	await syncCnbRelease({
		githubRelease,
		assetsDir: args.assetsDir,
		token: args.token,
		apiBase: args.apiBase,
		repository: args.repository,
		concurrency: args.concurrency,
		uploadTimeoutMs: args.uploadTimeoutMs,
		overwrite: args.overwrite,
		makeLatest: args.makeLatest,
		retryDelayMs: args.retryDelayMs,
	});
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
	main().catch((error) => {
		console.error(error.message || error);
		process.exitCode = 1;
	});
}
