#!/usr/bin/env node
// Test-only Kubernetes transport. Never falls through to a real kubectl.
import { appendFileSync, readFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';

const state = JSON.parse(readFileSync(process.env.RESET_TEST_STATE, 'utf8'));
const args = process.argv.slice(2);
const prefix = ['--context', 'reset-smoke', '--namespace', 'gitorgasm', '--request-timeout=20s'];
if (JSON.stringify(args.slice(0, prefix.length)) !== JSON.stringify(prefix)) {
  throw new Error('Test adapter refuses any other context or namespace');
}
appendFileSync(process.env.RESET_TEST_LOG, `${JSON.stringify(args)}\n`);
const command = args.slice(prefix.length);
if (JSON.stringify(command) === JSON.stringify(['get', 'deployments', 'api', 'worker', '--output=json'])) {
  if (state.getFailure) process.exit(1);
  process.stdout.write(JSON.stringify({ items: ['api', 'worker'].filter(name => name !== state.missingDeployment).map(name => ({
    metadata: { name, namespace: state.namespace ?? 'gitorgasm' },
    spec: { replicas: state[`${name}Replicas`] ?? 0, selector: { matchLabels: { 'app.kubernetes.io/name': name } } },
  })) }));
} else if (JSON.stringify(command) === JSON.stringify(['get', 'pods', '--output=json'])) {
  process.stdout.write(JSON.stringify({ items: state.pods ?? [] }));
} else if (JSON.stringify(command.slice(0, 7)) === JSON.stringify(['exec', '-i', 'postgres-0', '--container', 'postgres', '--', 'sh'])) {
  let input = readFileSync(0, 'utf8');
  if (state.failBeforeCommit) {
    // A transport fault injects a SQL error after the real TRUNCATE, before COMMIT.
    // The assertion is database state/sequence rollback, not the SQL string.
    input = input.replace(/\nCOMMIT;\n$/, '\nSELECT 1 / 0;\nCOMMIT;\n');
  }
  const env = [];
  if (state.database) env.push('--env', `POSTGRES_DB=${state.database}`);
  if (state.user) env.push('--env', `POSTGRES_USER=${state.user}`);
  const result = spawnSync('docker', ['exec', '-i', ...env, process.env.RESET_TEST_CONTAINER, ...command.slice(6)], {
    input, encoding: 'utf8', maxBuffer: 4 * 1024 * 1024, timeout: 90_000, killSignal: 'SIGKILL',
  });
  process.stdout.write(result.stdout ?? '');
  process.stderr.write(result.stderr ?? '');
  process.exit(result.status ?? 1);
} else {
  throw new Error(`Test adapter refuses unexpected command: ${command[0]}`);
}
