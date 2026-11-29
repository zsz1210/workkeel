import test from 'node:test';
import assert from 'node:assert/strict';
import {validateExecutionPolicy} from '../src/workkeel-execution-policy.mjs';

// The dispatch ticket cases of this file left with dispatch and host usage in
// Workkeel 3.0.0; they are kept in the workkeel-tools frozen/dispatch copy.

test('execution policy headroom key is optional legacy compatibility', () => {
  const base = {schema_version: 'workkeel.execution-policy/v1', models: [{id: 'native', connection: {kind: 'native'}, data_classes: ['public']}], default_model: 'native', rules: [],
    limits: {steps: 1, attempts_per_node: 1, parallelism: 1, timeout_ms: 1000, max_cost_usd: null}};
  validateExecutionPolicy(structuredClone(base));
  for (const mode of ['off', 'lossless']) validateExecutionPolicy({...structuredClone(base), headroom: {mode}});
  for (const headroom of [{mode: 'lossy'}, {mode: 'off', extra: true}, {}, null, 'off'])
    assert.throws(() => validateExecutionPolicy({...structuredClone(base), headroom}));
});
