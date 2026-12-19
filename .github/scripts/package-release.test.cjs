const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const test = require('node:test');

const repository = path.resolve(__dirname, '../..');

function fixture(t) {
  const temporary = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'markstack-release-package-')));
  t.after(() => fs.rmSync(temporary, { recursive: true, force: true }));
  const root = path.join(temporary, 'source with spaces');
  const bin = path.join(temporary, 'bin');
  const output = path.join(temporary, 'output with spaces');
  for (const directory of [root, bin, output]) fs.mkdirSync(directory, { recursive: true });
  for (const file of ['viva.toml', 'assets/markstack-icon.png', 'THIRD-PARTY-NOTICES.txt',
    'internal/bundledfont/font/OFL.txt', 'assets/fonts/OFL.txt', 'assets/fonts/OpenSans-OFL.txt', 'assets/lucide/LICENSE', 'assets/markverse-icons/LICENSE', 'internal/i18n/LICENSE.markverse',
    ...fs.readdirSync(path.join(repository, 'assets/third-party')).map(name => `assets/third-party/${name}`),
    'scripts/build-release-package.sh', 'scripts/release-tag.sh', 'scripts/patch-macos-bundle.sh',
    'scripts/build-macos-dmg.sh', 'scripts/package-windows.sh', 'scripts/patch-windows-program.go', 'scripts/build-update-feed.sh']) {
    fs.mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    fs.copyFileSync(path.join(repository, file), path.join(root, file));
  }
  const log = path.join(temporary, 'commands.jsonl');
  fs.writeFileSync(path.join(bin, 'tool.cjs'), `#!/usr/bin/env node
const fs = require('node:fs');
const path = require('node:path');
const tool = path.basename(process.argv[1]);
const args = process.argv.slice(2);
fs.appendFileSync(process.env.COMMAND_LOG, JSON.stringify([tool, ...args]) + '\\n');
const option = name => args[args.indexOf(name) + 1];
if (tool === 'git') { console.log('a'.repeat(40)); }
if (tool === 'go' && args[0] === 'build') { fs.writeFileSync(option('-o'), 'program'); }
if (tool === 'go' && args[0] === 'tool' && args[2] === 'package') {
  const output = option('--out');
  fs.mkdirSync(output, { recursive: true });
  if (args.includes('darwin')) {
    fs.mkdirSync(path.join(output, 'Contents/Resources'), { recursive: true });
    fs.writeFileSync(path.join(output, 'Contents/Info.plist'), '<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>test.markstack</string></dict></plist>');
  }
  args.forEach((arg, i) => {
    if (arg !== '--file') return;
    const [source, destination] = args[i + 1].split('=');
    fs.copyFileSync(source, path.join(output, destination));
  });
}
if (tool === 'go' && args.includes('./scripts/document-icon.go')) fs.writeFileSync(args.at(-1), 'icns fixture');
if (tool === 'go' && args[1] === './scripts/zip-macos-app.go') { fs.writeFileSync(args.at(-1), 'zip fixture'); }
if (tool === 'go' && args[0] === 'tool' && args[2] === 'feed') {
  fs.writeFileSync(path.join(option('--dir'), 'latest.json'), '{}');
  fs.writeFileSync(path.join(option('--dir'), 'latest.json.sig'), 'signature');
}
if (tool === 'hdiutil' && args[0] === 'create') { fs.writeFileSync(args.at(-1), 'new dmg'); }
if (tool === 'xcrun' && args[0] === 'notarytool') {
  console.log(JSON.stringify({ status: process.env.REJECT_DMG === '1' && args[2].endsWith('.dmg') ? 'Invalid' : 'Accepted' }));
}
`, { mode: 0o755 });
  for (const tool of ['go', 'git', 'codesign', 'xcrun', 'hdiutil']) fs.symlinkSync('tool.cjs', path.join(bin, tool));
  const env = { ...process.env, PATH: `${bin}${path.delimiter}${process.env.PATH}`, COMMAND_LOG: log,
    MARKSTACK_UPDATE_PUBLIC_KEY: 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=',
    MARKSTACK_UPDATE_FEED_URL: 'https://github.com/owner/markstack/releases/latest/download/latest.json',
    MARKSTACK_BUILD_DMG: '1', MARKSTACK_UNSIGNED_DEVELOPMENT: '', APPLE_SIGNING_IDENTITY: 'Test Identity',
    APPLE_CERTIFICATE: '', APPLE_NOTARY_PROFILE: 'test-profile' };
  const run = (target = 'darwin', extra = {}) => spawnSync('bash', [path.join(root, 'scripts/build-release-package.sh'),
    target, 'arm64', 'v0.1.0', output], { cwd: root, env: { ...env, ...extra }, encoding: 'utf8' });
  return { root, output, env, run, commands: () => fs.readFileSync(log, 'utf8').trim().split('\n').map(line => JSON.parse(line)) };
}

test('signed macOS release replaces a stale DMG and signs, notarizes and staples it separately', { skip: process.platform !== 'darwin' }, t => {
  const f = fixture(t);
  const dmg = path.join(f.output, 'markstack-0.1.0-darwin-arm64.dmg');
  const app = path.join(f.output, 'MarkStack.app');
  fs.writeFileSync(dmg, 'stale dmg');
  const result = f.run();
  assert.equal(result.status, 0, result.stderr);
  assert.equal(fs.readFileSync(dmg, 'utf8'), 'new dmg');
  assert.match(fs.readFileSync(path.join(app, 'Contents/Info.plist'), 'utf8'), /<string>public\.folder<\/string>/);
  assert.match(fs.readFileSync(path.join(app, 'Contents/Info.plist'), 'utf8'), /MarkdownDocument\.icns/);
  assert.ok(fs.existsSync(path.join(app, 'Contents/Resources/MarkdownDocument.icns')));
  const commands = f.commands();
  const appStapled = commands.findIndex(command => command[0] === 'xcrun' && command[1] === 'stapler' && command[2] === 'staple' && command[3] === app);
  const created = commands.findIndex(command => command[0] === 'hdiutil' && command[1] === 'create');
  const stagingDMG = commands[created].at(-1);
  assert.notEqual(path.dirname(stagingDMG), f.output);
  const sameDMG = value => path.normalize(value).replace(/^\/private\/var\//, '/var/') === path.normalize(stagingDMG).replace(/^\/private\/var\//, '/var/');
  const signed = commands.findIndex(command => command[0] === 'codesign' && command.includes('--sign') && command.includes('Test Identity') && sameDMG(command.at(-1)));
  const submitted = commands.findIndex(command => command[0] === 'xcrun' && command[1] === 'notarytool' && sameDMG(command[3]));
  const stapled = commands.findIndex(command => command[0] === 'xcrun' && command[1] === 'stapler' && command[2] === 'staple' && sameDMG(command[3]));
  const validated = commands.findIndex(command => command[0] === 'xcrun' && command[1] === 'stapler' && command[2] === 'validate' && sameDMG(command[3]));
  assert.ok(appStapled >= 0 && created > appStapled && signed > created && submitted > signed && stapled > submitted && validated > stapled, JSON.stringify(commands));
  for (const [source, destination] of [
    ['assets/fonts/OFL.txt', 'Code-Font-OFL.txt'],
    ['assets/fonts/OpenSans-OFL.txt', 'OpenSans-OFL.txt'],
    ['internal/i18n/LICENSE.markverse', 'Markverse-I18n-MIT.txt'],
    ['THIRD-PARTY-NOTICES.txt', 'THIRD-PARTY-NOTICES.txt'],
  ]) {
    assert.deepEqual(fs.readFileSync(path.join(app, 'Contents/Resources', destination)), fs.readFileSync(path.join(f.root, source)));
  }
});

test('DMG notarization rejection fails the release and never staples the rejected image', { skip: process.platform !== 'darwin' }, t => {
  const f = fixture(t);
  const result = f.run('darwin', { REJECT_DMG: '1' });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /notarization did not accept/);
  assert.equal(fs.existsSync(path.join(f.output, 'markstack-0.1.0-darwin-arm64.dmg')), false, 'rejected DMG was published in output');
  assert.ok(!f.commands().some(command => command[0] === 'xcrun' && command[1] === 'stapler' && command.at(-1).endsWith('.dmg')));
});

test('unsigned macOS packaging does not send an app or DMG for notarization', { skip: process.platform !== 'darwin' }, t => {
  const f = fixture(t);
  const result = f.run('darwin', { APPLE_SIGNING_IDENTITY: '' });
  assert.equal(result.status, 0, result.stderr);
  assert.ok(fs.existsSync(path.join(f.output, 'markstack-0.1.0-darwin-arm64.dmg')));
  assert.ok(!f.commands().some(command => command[0] === 'xcrun'));
});

test('Windows releases embed the icon before signing and both packages include all required notices', t => {
  const f = fixture(t);
  const release = f.run('windows');
  assert.equal(release.status, 0, release.stderr);
  const commands = f.commands();
  const build = commands.findIndex(cmd => cmd[1] === 'build');
  const resources = commands.findIndex(cmd => cmd[1] === 'run' && cmd[2] === './scripts/patch-windows-program.go');
  const sign = commands.findIndex(cmd => cmd[3] === 'sign');
  const bundle = commands.findIndex(cmd => cmd[3] === 'package');
  assert.ok(build >= 0 && build < resources && resources < sign && sign < bundle);
  const program = commands[build][commands[build].indexOf('-o') + 1];
  for (const index of [resources, sign, bundle]) assert.ok(commands[index].includes(program));
  const developer = spawnSync('bash', [path.join(f.root, 'scripts/package-windows.sh'), '--no-sign', 'arm64', '--portable-only'], { env: f.env, encoding: 'utf8' });
  assert.equal(developer.status, 0, developer.stderr);
  for (const output of [f.output, path.join(f.root, 'build')]) {
    for (const [source, destination] of [
      ['assets/fonts/OFL.txt', 'Code-Font-OFL.txt'],
      ['assets/fonts/OpenSans-OFL.txt', 'OpenSans-OFL.txt'],
      ['internal/i18n/LICENSE.markverse', 'Markverse-I18n-MIT.txt'],
      ['THIRD-PARTY-NOTICES.txt', 'THIRD-PARTY-NOTICES.txt'],
    ]) {
      assert.deepEqual(fs.readFileSync(path.join(output, destination)), fs.readFileSync(path.join(f.root, source)));
    }
  }
});

test('update feed ships provenance and the separate i18n license', t => {
  const f = fixture(t);
  fs.writeFileSync(path.join(f.root, 'THIRD-PARTY-NOTICES.txt'), 'provenance fixture: icons and translations');
  fs.writeFileSync(path.join(f.root, 'internal/i18n/LICENSE.markverse'), 'i18n license fixture');
  fs.writeFileSync(path.join(f.output, 'release-notes.md'), 'release fixture');
  const result = spawnSync('bash', [path.join(f.root, 'scripts/build-update-feed.sh'), 'v0.1.0', f.output, 'https://example.invalid/releases'],
    { cwd: f.root, env: { ...f.env, VIVA_UPDATE_KEY: 'test-key', MARKSTACK_UPDATE_PUBLIC_KEY: f.env.MARKSTACK_UPDATE_PUBLIC_KEY }, encoding: 'utf8' });
  assert.equal(result.status, 0, result.stderr);
  const notices = fs.readFileSync(path.join(f.output, 'THIRD-PARTY-NOTICES.txt'), 'utf8');
  assert.ok(notices.includes('provenance fixture: icons and translations'));
  assert.ok(notices.includes('i18n license fixture'));
  assert.ok(notices.includes(fs.readFileSync(path.join(f.root, 'assets/fonts/OFL.txt'), 'utf8')));
  assert.ok(notices.includes(fs.readFileSync(path.join(f.root, 'assets/fonts/OpenSans-OFL.txt'), 'utf8')));
});
