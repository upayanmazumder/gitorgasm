import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const script = join(here, 'image-promotion.sh');
const root = join(here, '..');

function repository(t) {
  const cwd = mkdtempSync(join(tmpdir(), 'gitorgasm-promotion-'));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  const git = (...args) => execFileSync('git', args, { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
  git('init', '--initial-branch=main');
  git('config', 'user.name', 'Promotion test');
  git('config', 'user.email', 'promotion@example.invalid');
  git('config', 'core.hooksPath', '/dev/null');
  git('config', 'commit.gpgsign', 'false');
  const commit = (file, value) => {
    mkdirSync(dirname(join(cwd, file)), { recursive: true });
    writeFileSync(join(cwd, file), value);
    git('add', '--', file);
    git('commit', '-m', 'test: change fixture');
    return git('rev-parse', 'HEAD');
  };
  const run = (...args) => spawnSync('bash', [script, ...args], { cwd, encoding: 'utf8' });
  return { git, commit, run };
}

const outputs = (result) => Object.fromEntries(result.stdout.trim().split('\n').map((line) => line.split('=')));

test('a docs-only push after a displaced backend push still selects the backend change', (t) => {
  const { commit, run } = repository(t);
  const a = commit('core/main.go', 'a\n');
  commit('core/main.go', 'b\n');
  const c = commit('docs/readme.md', 'c\n');
  const result = run('unpublished', a, c);
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(outputs(result), { core: 'true', scoring: 'false' });
});

test('a docs-only push after a published backend change selects nothing', (t) => {
  const { commit, run } = repository(t);
  commit('core/main.go', 'a\n');
  const b = commit('core/main.go', 'b\n');
  const c = commit('docs/readme.md', 'c\n');
  assert.deepEqual(outputs(run('unpublished', b, c)), { core: 'false', scoring: 'false' });
});

test('an unpublished scoring change selects the scoring checks', (t) => {
  const { commit, run } = repository(t);
  const a = commit('core/main.go', 'a\n');
  commit('scoring/src/lib.rs', 'b\n');
  const c = commit('docs/readme.md', 'c\n');
  assert.deepEqual(outputs(run('unpublished', a, c)), { core: 'true', scoring: 'true' });
});

test('no published revision selects everything', (t) => {
  const { commit, run } = repository(t);
  const a = commit('docs/readme.md', 'a\n');
  assert.deepEqual(outputs(run('unpublished', '', a)), { core: 'true', scoring: 'true' });
  assert.equal(run('order', '', a).stdout.trim(), 'new');
});

test('a rerun of an older revision is refused after a newer one was published', (t) => {
  const { commit, run } = repository(t);
  const a = commit('core/main.go', 'a\n');
  const b = commit('core/main.go', 'b\n');
  assert.equal(run('order', a, b).stdout.trim(), 'newer');
  const older = run('order', b, a);
  assert.notEqual(older.status, 0);
  assert.match(older.stderr, /older than the published revision/);
  assert.deepEqual(outputs(run('unpublished', b, a)), { core: 'false', scoring: 'false' });
});

test('the published revision itself is neither newer nor refused', (t) => {
  const { commit, run } = repository(t);
  const a = commit('core/main.go', 'a\n');
  const result = run('order', a, a);
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout.trim(), 'same');
});

test('an unknown or unrelated published revision is refused', (t) => {
  const { git, commit, run } = repository(t);
  const a = commit('core/main.go', 'a\n');
  assert.notEqual(run('order', 'f'.repeat(40), a).status, 0);
  git('checkout', '--orphan', 'other');
  const other = commit('core/other.go', 'x\n');
  git('checkout', 'main');
  assert.notEqual(run('order', other, a).status, 0);
  assert.deepEqual(outputs(run('unpublished', other, a)), { core: 'true', scoring: 'true' });
});

test('image publication waits for the core, image and selected scoring checks', () => {
  const ci = readFileSync(join(root, '.github/workflows/ci.yml'), 'utf8');
  const job = ci.match(/\n {2}image-publish:\n([\s\S]*?)\n {2}ci:\n/)?.[1];
  assert.ok(job, 'image-publish job not found');
  assert.match(job, /needs: \[changes, core, scoring, image\]/);
  assert.match(job, /!cancelled\(\)/);
  assert.match(job, /needs\.core\.result == 'success'/);
  assert.match(job, /needs\.image\.result == 'success'/);
  assert.match(
    job,
    /needs\.scoring\.result == 'success' \|\|\s+\(needs\.scoring\.result == 'skipped' && needs\.changes\.outputs\.scoring != 'true'\)/,
  );
});

test('latest is promoted only after signing and the order check', () => {
  const publish = readFileSync(join(root, '.github/workflows/image-publish.yml'), 'utf8');
  assert.doesNotMatch(publish, /value=latest/);
  const sign = publish.indexOf('cosign sign');
  const attest = publish.indexOf('cosign attest');
  const promote = publish.indexOf(':latest"');
  assert.ok(sign > 0 && attest > sign && promote > attest, 'latest must be written after signing');
  assert.match(publish.slice(attest), /image-promotion\.sh order/);
});
