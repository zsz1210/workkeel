import test from 'node:test';
import assert from 'node:assert/strict';
import {validateModelPolicyPin, validateRoutingTuple, validateWorkflowRoutingAuthority} from '../src/workkeel-model-pin.mjs';
import {validateExecutionPolicy, validateRuntimeResult} from '../src/workkeel-execution-policy.mjs';

const unknown = /^Error: Missing or unknown execution fields$/;
const routing = message => new RegExp(`^Error: Model routing: ${message}$`);
const rejects = (fn, pattern) => assert.throws(fn, error => pattern.test(String(error)));

test('a model policy pin needs an exact identifier, version and digest, with an optional role context', () => {
  const pin = {policy_id: 'synthetic', version: 1, sha256: 'a'.repeat(64)};
  assert.equal(validateModelPolicyPin(pin), pin);
  assert.equal(validateModelPolicyPin({...pin, context: {}}).context.role, undefined);
  assert.equal(validateModelPolicyPin({...pin, context: {role: 'developer'}}).context.role, 'developer');
  rejects(() => validateModelPolicyPin({...pin, extra: true}), unknown);
  rejects(() => validateModelPolicyPin({policy_id: 'synthetic', version: 1}), unknown);
  rejects(() => validateModelPolicyPin({...pin, min_quality: 0}), unknown);
  rejects(() => validateModelPolicyPin({...pin, context: {activity: 'planning'}}), unknown);
  for (const policy_id of ['', '-lead', '__proto__', 'constructor', 'a'.repeat(97), 7])
    rejects(() => validateModelPolicyPin({...pin, policy_id}), routing('invalid identifier'));
  for (const sha256 of ['A'.repeat(64), 'a'.repeat(63), null])
    rejects(() => validateModelPolicyPin({...pin, sha256}), routing('exact digest required'));
  for (const version of [0, 1.5, '1', Number.MAX_SAFE_INTEGER + 1])
    rejects(() => validateModelPolicyPin({...pin, version}), routing('invalid policy version'));
  rejects(() => validateModelPolicyPin({...pin, context: {role: 'bad role'}}), routing('invalid identifier'));
});

test('a bridge pin needs an approved quality floor from 0 to 100 and takes no context', () => {
  const bridge = {policy_id: 'synthetic', version: 2, sha256: 'b'.repeat(64), min_quality: 70};
  assert.equal(validateModelPolicyPin(bridge, {bridge: true}), bridge);
  for (const min_quality of [0, 100, 12.5]) validateModelPolicyPin({...bridge, min_quality}, {bridge: true});
  for (const min_quality of [-1, 101, Number.NaN, Number.POSITIVE_INFINITY, '70'])
    rejects(() => validateModelPolicyPin({...bridge, min_quality}, {bridge: true}), routing('invalid approved quality floor'));
  const {min_quality, ...plain} = bridge;
  assert.equal(min_quality, 70);
  rejects(() => validateModelPolicyPin(plain, {bridge: true}), unknown);
  rejects(() => validateModelPolicyPin({...bridge, context: {role: 'developer'}}, {bridge: true}), unknown);
});

test('a routing tuple names exactly provider, model, reasoning and service', () => {
  const tuple = {provider: 'synthetic', model: 'fast-model', reasoning: 'high', service: 'priority'};
  assert.equal(validateRoutingTuple(tuple), tuple);
  rejects(() => validateRoutingTuple({...tuple, extra: 'x'}), unknown);
  const {service, ...partial} = tuple;
  assert.equal(service, 'priority');
  rejects(() => validateRoutingTuple(partial), unknown);
  rejects(() => validateRoutingTuple(null), unknown);
  for (const key of Object.keys(tuple)) for (const value of [null, '', 'has space', 'prototype'])
    rejects(() => validateRoutingTuple({...tuple, [key]: value}), routing('invalid identifier'));
});

test('workflow routing authority keeps the exact approved connection and dimension lists', () => {
  const routingOf = extra => ({provider: 'synthetic', model: 'gateway-model', reasoning_efforts: ['low', 'high'], service_tiers: ['standard'], ...extra});
  const gateway = {connection: {kind: 'gateway', model: 'gateway-model'}, routing: routingOf()};
  assert.equal(validateWorkflowRoutingAuthority(gateway), gateway.routing);
  rejects(() => validateWorkflowRoutingAuthority({...gateway, routing: routingOf({model: 'other-model'})}), routing('gateway routing cannot change its fixed approved model'));
  rejects(() => validateWorkflowRoutingAuthority({...gateway, routing: routingOf({extra: true})}), unknown);
  for (const value of [[], Array(1), ['high', 'high'], ['__proto__'], Array.from({length: 33}, (_, i) => `e${i}`), 'high'])
    rejects(() => validateWorkflowRoutingAuthority({...gateway, routing: routingOf({reasoning_efforts: value})}), /^Error: Model routing: (invalid supported dimension list|invalid identifier)$/);
  rejects(() => validateWorkflowRoutingAuthority({...gateway, routing: routingOf({service_tiers: []})}), routing('invalid supported dimension list'));
  rejects(() => validateWorkflowRoutingAuthority({...gateway, routing: routingOf({provider: 'bad provider'})}), routing('invalid identifier'));
  const subscription = {connection: {kind: 'codex-subscription', model: 'synthetic-model', effort: 'high'},
    routing: {provider: 'openai', model: 'synthetic-model', reasoning_efforts: ['high'], service_tiers: ['provider-default']}};
  assert.equal(validateWorkflowRoutingAuthority(subscription), subscription.routing);
  for (const edit of [r => r.provider = 'other', r => r.model = 'different-model', r => r.reasoning_efforts = ['low'], r => r.reasoning_efforts = ['high', 'low']]) {
    const copy = structuredClone(subscription); edit(copy.routing);
    rejects(() => validateWorkflowRoutingAuthority(copy), routing('subscription routing must retain its exact approved provider/model/effort connection'));
  }
  // Other connection kinds only need a well-formed routing entry.
  validateWorkflowRoutingAuthority({connection: {kind: 'native'}, routing: routingOf({model: 'any-model'})});
});

test('execution policies and runtime results apply the validators to their model fields', () => {
  const base = {schema_version: 'workkeel.execution-policy/v1', models: [{id: 'subscription', connection: {kind: 'codex-subscription', model: 'synthetic-model', effort: 'high'}, data_classes: ['internal'],
    routing: {provider: 'openai', model: 'synthetic-model', reasoning_efforts: ['high'], service_tiers: ['provider-default']}}], default_model: 'subscription', rules: [], headroom: {mode: 'off'},
    limits: {steps: 10, attempts_per_node: 1, parallelism: 1, timeout_ms: 30000, max_cost_usd: null}};
  validateExecutionPolicy(base);
  validateExecutionPolicy({...structuredClone(base), model_policy: {policy_id: 'synthetic', version: 1, sha256: 'c'.repeat(64), min_quality: 0}});
  for (const edit of [p => p.models[0].routing.provider = 'other', p => p.models[0].routing.model = 'different-model', p => p.models[0].routing.reasoning_efforts.push('low'),
    p => p.model_contexts = Array(1), p => p.model_contexts = [{node: 'work', activity: 'planning', extra: true}],
    p => p.model_policy = {policy_id: 'synthetic', version: 1, sha256: 'c'.repeat(64)}, p => p.model_policy = {policy_id: 'synthetic', version: 1, sha256: 'c'.repeat(64), min_quality: 101}]) {
    const copy = structuredClone(base); edit(copy); assert.throws(() => validateExecutionPolicy(copy));
  }
  const result = {status: 'completed', conversation_id: null, output: '', outcome: 'done', observed_model: null, usage: {input_tokens: 0, output_tokens: 0, cost_usd: null}};
  validateRuntimeResult(result);
  validateRuntimeResult({...result, runtime_selection: null});
  validateRuntimeResult({...result, runtime_selection: {provider: 'synthetic', model: 'fast-model', reasoning: 'high', service: 'priority'}});
  rejects(() => validateRuntimeResult({...result, runtime_selection: {provider: 'synthetic', model: 'fast-model', reasoning: 'high'}}), unknown);
  rejects(() => validateRuntimeResult({...result, runtime_selection: {provider: 'synthetic', model: 'fast model', reasoning: 'high', service: 'priority'}}), routing('invalid identifier'));
});
