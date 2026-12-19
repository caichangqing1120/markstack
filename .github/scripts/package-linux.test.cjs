const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const test = require('node:test');

const repository = path.resolve(__dirname, '../..');
const noticeFiles = ['internal/bundledfont/font/OFL.txt', 'assets/fonts/OFL.txt', 'assets/fonts/OpenSans-OFL.txt', 'assets/lucide/LICENSE', 'assets/markverse-icons/LICENSE', 'internal/i18n/LICENSE.markverse',
  'assets/third-party/LICENSE.oksvg', 'assets/third-party/LICENSE.rasterx', 'assets/third-party/LICENSE.x-image', 'assets/third-party/LICENSE.math-outlines', 'assets/third-party/NOTICE'];
const packageName = 'markstack_0.1.0_arm64.deb';
const archiveName = 'markstack-0.1.0-linux-arm64.tar.gz';
const program = Buffer.from('test program\n');
const control = 'Package: markstack\nVersion: 0.1.0\nArchitecture: arm64\nMaintainer: MarkStack\nInstalled-Size: 1\nDepends: libxcb1\nDescription: test fixture\n';
const checksum = bytes => crypto.createHash('md5').update(bytes).digest('hex');

function writeDeb(directory) {
  const members = ['debian-binary', 'control.tar.gz', 'data.tar.gz'].flatMap(name => {
    const data = fs.readFileSync(path.join(directory, name));
    const fields = [[name, 16], ['1700000000', 12], ['0', 6], ['0', 6], ['100644', 8], [String(data.length), 10]];
    return [Buffer.from(fields.map(([value, width]) => value.padEnd(width)).join('') + '`\n'), data,
      ...(data.length % 2 ? [Buffer.from('\n')] : [])];
  });
  fs.writeFileSync(path.join(directory, packageName), Buffer.concat([Buffer.from('!<arch>\n'), ...members]));
}

function command(tool, args, options = {}) {
  const result = spawnSync(tool, args, { encoding: 'utf8', ...options });
  assert.equal(result.status, 0, `${tool} ${args.join(' ')}\n${result.stderr}`);
  return result;
}

function fixture(context) {
  const temporary = fs.mkdtempSync(path.join(os.tmpdir(), 'markstack-linux-package-'));
  context.after(() => fs.rmSync(temporary, { recursive: true, force: true }));
  const root = path.join(temporary, 'source with spaces');
  const stock = path.join(temporary, 'stock');
  const bin = path.join(temporary, 'bin');
  for (const directory of [root, stock, bin]) fs.mkdirSync(directory, { recursive: true });
  for (const file of [...noticeFiles, 'THIRD-PARTY-NOTICES.txt', 'viva.toml', 'assets/markstack-icon.png', 'internal/documenticon/markdown.svg', 'scripts/package-linux.sh', 'scripts/package-appimage.sh',
    'scripts/build-release-package.sh', 'scripts/release-tag.sh', 'scripts/patch-linux-package.go']) {
    if (!fs.existsSync(path.join(repository, file))) continue;
    fs.mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    fs.copyFileSync(path.join(repository, file), path.join(root, file));
  }
  const desktop = '[Desktop Entry]\nName=MarkStack\nExec=markstack\nType=Application\n';
  const data = path.join(temporary, 'payload');
  const metadata = path.join(temporary, 'metadata');
  for (const directory of ['usr/bin', 'usr/share/applications']) fs.mkdirSync(path.join(data, directory), { recursive: true });
  fs.mkdirSync(metadata);
  fs.writeFileSync(path.join(data, 'usr/bin/markstack'), program, { mode: 0o755 });
  fs.symlinkSync('markstack', path.join(data, 'usr/bin/editor-link'));
  fs.writeFileSync(path.join(data, 'usr/share/applications/app.markstack.desktop'), desktop);
  fs.writeFileSync(path.join(metadata, 'control'), control);
  fs.writeFileSync(path.join(metadata, 'md5sums'), `${checksum(program)}  usr/bin/markstack\n${checksum(desktop)}  usr/share/applications/app.markstack.desktop\n`);
  fs.writeFileSync(path.join(stock, 'debian-binary'), '2.0\n');
  command('tar', ['--format=ustar', '-czf', path.join(stock, 'control.tar.gz'), '-C', metadata, '.']);
  command('tar', ['--format=ustar', '-czf', path.join(stock, 'data.tar.gz'), '-C', data, '.']);
  writeDeb(stock);
  const archiveRoot = path.join(temporary, 'tarball', archiveName.slice(0, -7));
  fs.mkdirSync(archiveRoot, { recursive: true });
  fs.writeFileSync(path.join(archiveRoot, 'markstack'), program, { mode: 0o755 });
  fs.writeFileSync(path.join(archiveRoot, 'install.sh'), '#!/bin/sh\nexit 0\n', { mode: 0o755 });
  fs.writeFileSync(path.join(archiveRoot, 'markstack.desktop'), desktop);
  command('tar', ['--format=ustar', '-czf', path.join(stock, archiveName), '-C', path.dirname(archiveRoot), path.basename(archiveRoot)]);
  const realGo = command('which', ['go']).stdout.trim();
  fs.writeFileSync(path.join(bin, 'git'), '#!/bin/sh\nprintf "%040d\\n" 1\n', { mode: 0o700 });
  fs.writeFileSync(path.join(bin, 'go'), `#!/bin/bash
set -euo pipefail
if [[ $1 == run ]]; then exec "$REAL_GO" "$@"; fi
if [[ $1 == build ]]; then
  shift
  while [[ $# -gt 0 ]]; do
    if [[ $1 == -o ]]; then cp "$STOCK_PROGRAM" "$2"; exit 0; fi
    shift
  done
fi
[[ "$1 $2 $3" == 'tool viva package' ]] || exit 81
[[ "$FAIL_PACKAGE" != 1 ]] || exit 27
output= formats=
while [[ $# -gt 0 ]]; do
  case $1 in --out) output=$2; shift;; --format) formats=$2; shift;; esac
  shift
done
mkdir -p "$output"
[[ $formats == *deb* ]] && cp "$STOCK_DIRECTORY/${packageName}" "$output/"
if [[ $formats == *tar.gz* ]]; then cp "$STOCK_DIRECTORY/${archiveName}" "$output/"; fi
`, { mode: 0o700 });
  const env = { ...process.env, PATH: `${bin}${path.delimiter}${process.env.PATH}`, REAL_GO: realGo,
    STOCK_DIRECTORY: stock, STOCK_PROGRAM: path.join(data, 'usr/bin/markstack'), SOURCE_DATE_EPOCH: '1700000000', FAIL_PACKAGE: '0',
    MARKSTACK_UPDATE_PUBLIC_KEY: 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=',
    MARKSTACK_UPDATE_FEED_URL: 'https://github.com/owner/markstack/releases/latest/download/latest.json' };
  const run = (kind, extra = {}) => spawnSync('/bin/bash', kind === 'release'
    ? [path.join(root, 'scripts/build-release-package.sh'), 'linux', 'arm64', 'v0.1.0', path.join(root, 'release')]
    : [path.join(root, 'scripts/package-linux.sh'), '--no-sign', 'arm64'],
  { encoding: 'utf8', env: { ...env, ...extra }, cwd: repository });
  return { temporary, root, stock, env, run };
}

function verifyDeb(file, fixture) {
  const extracted = fs.mkdtempSync(path.join(fixture.temporary, 'read-deb-'));
  for (const member of ['control', 'data']) {
    const bytes = command('ar', ['p', file, `${member}.tar.gz`], { encoding: null }).stdout;
    if (member === 'data') {
      const entries = command('tar', ['-tzf', '-'], { input: bytes }).stdout.split('\n').map(name => name.replace(/^\.\//, ''));
      for (const file of ['usr/share/doc/markstack/copyright', 'usr/share/icons/hicolor/scalable/mimetypes/text-markdown.svg']) {
        const dir = path.posix.dirname(file) + '/';
        assert.ok(entries.includes(dir) && entries.indexOf(dir) < entries.indexOf(file), dir);
        assert.equal(entries.filter(name => name === dir).length, 1);
      }
    }
    const target = path.join(extracted, member);
    fs.mkdirSync(target);
    command('tar', ['-xzf', '-', '-C', target], { input: bytes });
  }
  const read = file => fs.readFileSync(path.join(extracted, 'data', file));
  assert.deepEqual(read('usr/bin/markstack'), program);
  assert.equal(fs.statSync(path.join(extracted, 'data/usr/bin/markstack')).mode & 0o777, 0o755);
  assert.equal(fs.readlinkSync(path.join(extracted, 'data/usr/bin/editor-link')), 'markstack');
  const icon = fs.readFileSync(path.join(fixture.root, 'internal/documenticon/markdown.svg'));
  for (const mime of ['text-markdown', 'text-x-markdown']) {
    assert.deepEqual(read('usr/share/icons/hicolor/scalable/mimetypes/' + mime + '.svg'), icon);
  }
  const notice = read('usr/share/doc/markstack/copyright');
  assert.ok(notice.includes(fs.readFileSync(path.join(fixture.root, 'THIRD-PARTY-NOTICES.txt'))));
  for (const source of noticeFiles) assert.ok(notice.includes(fs.readFileSync(path.join(fixture.root, source))), source);
  assert.equal(fs.readFileSync(path.join(extracted, 'control/control'), 'utf8'), control.replace('Installed-Size: 1', `Installed-Size: ${1 + Math.ceil(notice.length / 1024) + 2 * Math.ceil(icon.length / 1024)}`));
  const sums = fs.readFileSync(path.join(extracted, 'control/md5sums'), 'utf8').trim().split('\n');
  for (const line of sums) {
    const [sum, name] = line.split('  ');
    assert.equal(checksum(read(name)), sum, name);
  }
  assert.equal(sums.length, 5);
  const desktop = read('usr/share/applications/app.markstack.desktop').toString();
  assert.match(desktop, /^Exec=markstack %U$/m);
  assert.match(desktop, /^MimeType=text\/markdown;/m);
  assert.doesNotMatch(desktop, /^MimeType=.*inode\/directory;/m);
  if (spawnSync('dpkg-deb', ['--version']).status === 0) assert.equal(command('dpkg-deb', ['-f', file, 'Package']).stdout.trim(), 'markstack');
}

test('Linux formal tar.gz and deb each carry all licenses without changing executable metadata', context => {
  const f = fixture(context);
  const result = f.run('release');
  assert.equal(result.status, 0, result.stderr);
  const output = path.join(f.root, 'release');
  verifyDeb(path.join(output, packageName), f);
  const extracted = path.join(f.temporary, 'read-tar');
  const entries = command('tar', ['-tzf', path.join(output, archiveName)]).stdout.split('\n');
  assert.ok(entries.includes(archiveName.slice(0, -7) + '/share/icons/hicolor/scalable/mimetypes/'));
  fs.mkdirSync(extracted);
  command('tar', ['-xzf', path.join(output, archiveName), '-C', extracted]);
  const root = path.join(extracted, archiveName.slice(0, -7));
  assert.doesNotMatch(fs.readFileSync(path.join(root, 'markstack.desktop'), 'utf8'), /^MimeType=.*inode\/directory;/m);
  const notice = fs.readFileSync(path.join(root, 'THIRD-PARTY-NOTICES.txt'));
  assert.ok(notice.includes(fs.readFileSync(path.join(f.root, 'THIRD-PARTY-NOTICES.txt'))));
  for (const source of noticeFiles) assert.ok(notice.includes(fs.readFileSync(path.join(f.root, source))), source);
  assert.deepEqual(fs.readFileSync(path.join(root, 'markstack')), program);
  assert.equal(fs.statSync(path.join(root, 'markstack')).mode & 0o777, 0o755);
  assert.equal(fs.statSync(path.join(root, 'install.sh')).mode & 0o777, 0o755);
});

test('Linux developer deb is deterministic and a packaging failure preserves the previous output', context => {
  const f = fixture(context);
  const first = f.run('development');
  assert.equal(first.status, 0, first.stderr);
  const output = path.join(f.root, 'build', packageName);
  const previous = fs.readFileSync(output);
  assert.equal(f.run('development').status, 0);
  assert.deepEqual(fs.readFileSync(output), previous);
  const failed = f.run('development', { FAIL_PACKAGE: '1' });
  assert.equal(failed.status, 27, failed.stderr);
  assert.deepEqual(fs.readFileSync(output), previous);
  assert.deepEqual(fs.readdirSync(path.dirname(output)), [packageName]);
  verifyDeb(output, f);
});

test('a corrupt stock checksum fails before replacing any existing Linux output', context => {
  const f = fixture(context);
  assert.equal(f.run('release').status, 0);
  const output = path.join(f.root, 'release');
  const previous = [packageName, archiveName].map(name => fs.readFileSync(path.join(output, name)));
  const metadata = path.join(f.temporary, 'metadata');
  fs.writeFileSync(path.join(metadata, 'md5sums'), '00000000000000000000000000000000  usr/bin/markstack\n');
  command('tar', ['--format=ustar', '-czf', path.join(f.stock, 'control.tar.gz'), '-C', metadata, '.']);
  writeDeb(f.stock);
  const failed = f.run('release');
  assert.notEqual(failed.status, 0);
  assert.match(failed.stderr, /checksum/i);
  [packageName, archiveName].forEach((name, index) => assert.deepEqual(fs.readFileSync(path.join(output, name)), previous[index]));
  assert.deepEqual(fs.readdirSync(output).sort(), [packageName, archiveName].sort());
});

test('AppImage staging includes every bundled license and the MarkVerse provenance notice', context => {
  const f = fixture(context);
  const output = path.join(f.root, 'appimage');
  command('/bin/bash', [path.join(f.root, 'scripts/package-appimage.sh'), '--stage-only', 'arm64', '0.1.0', output], { env: f.env });
  const appDir = path.join(output, 'MarkStack-0.1.0-linux-arm64.AppDir');
  assert.doesNotMatch(fs.readFileSync(path.join(appDir, 'markstack.desktop'), 'utf8'), /^MimeType=.*inode\/directory;/m);
  assert.deepEqual(fs.readFileSync(path.join(appDir, 'usr/share/icons/hicolor/scalable/mimetypes/text-markdown.svg')), fs.readFileSync(path.join(f.root, 'internal/documenticon/markdown.svg')));
  const docs = path.join(appDir, 'usr/share/doc/markstack');
  for (const [source, destination] of [
    ['assets/fonts/OFL.txt', 'Code-Font-OFL.txt'],
    ['assets/fonts/OpenSans-OFL.txt', 'OpenSans-OFL.txt'],
    ['assets/third-party/LICENSE.oksvg', 'Media-LICENSE.oksvg.txt'],
    ['assets/third-party/LICENSE.rasterx', 'Media-LICENSE.rasterx.txt'],
    ['assets/third-party/LICENSE.x-image', 'Media-LICENSE.x-image.txt'],
    ['assets/third-party/LICENSE.math-outlines', 'Media-LICENSE.math-outlines.txt'],
    ['assets/third-party/NOTICE', 'Media-NOTICE.txt'],
    ['internal/i18n/LICENSE.markverse', 'Markverse-I18n-MIT.txt'],
    ['THIRD-PARTY-NOTICES.txt', 'THIRD-PARTY-NOTICES.txt'],
  ]) assert.deepEqual(fs.readFileSync(path.join(docs, destination)), fs.readFileSync(path.join(f.root, source)), source);
});
