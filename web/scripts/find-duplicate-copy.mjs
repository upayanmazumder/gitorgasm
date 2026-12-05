// Reports user-facing literals of 4+ words that appear in more than one file: shared copy belongs in components/common/copy.ts.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import ts from 'typescript';

const ROOT = new URL('..', import.meta.url).pathname;
const PROPS = new Set(['title', 'description', 'aria-label']);
const MIN_WORDS = 4;

function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      if (name !== '__tests__' && name !== 'generated') walk(path, out);
    } else if (name.endsWith('.tsx')) out.push(path);
  }
  return out;
}

const allowlist = new Set(
  readFileSync(join(ROOT, 'scripts/copy-allowlist.txt'), 'utf8')
    .split('\n')
    .map(line => line.trim())
    .filter(line => line && !line.startsWith('#'))
);

const found = new Map();

function record(text, file, line) {
  const normalized = text.replace(/\s+/g, ' ').trim();
  if (normalized.split(' ').length < MIN_WORDS || allowlist.has(normalized)) return;
  const hits = found.get(normalized) ?? [];
  hits.push({ file, line });
  found.set(normalized, hits);
}

for (const path of walk(join(ROOT, 'src'))) {
  const file = relative(ROOT, path);
  const source = ts.createSourceFile(
    path,
    readFileSync(path, 'utf8'),
    ts.ScriptTarget.Latest,
    true,
    ts.ScriptKind.TSX
  );
  const lineOf = node => source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1;
  const visit = node => {
    if (ts.isJsxText(node)) record(node.text, file, lineOf(node));
    if (ts.isJsxAttribute(node) && PROPS.has(node.name.getText(source))) {
      const value = node.initializer;
      if (value && ts.isStringLiteral(value)) record(value.text, file, lineOf(value));
      if (value && ts.isJsxExpression(value) && value.expression) {
        const expr = value.expression;
        if (ts.isStringLiteral(expr) || ts.isNoSubstitutionTemplateLiteral(expr)) {
          record(expr.text, file, lineOf(expr));
        }
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
}

let failed = false;
for (const [text, hits] of found) {
  if (new Set(hits.map(hit => hit.file)).size < 2) continue;
  failed = true;
  console.error(`Duplicate copy: "${text}"`);
  for (const hit of hits) console.error(`  ${hit.file}:${hit.line}`);
}
if (failed) {
  console.error(
    'Move shared copy to src/components/common/copy.ts, or list it in scripts/copy-allowlist.txt.'
  );
  process.exit(1);
}
