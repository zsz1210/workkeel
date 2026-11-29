// @ts-check
// Core validators for the model fields that execution policies and runtime
// results may still carry: the approved model-policy pin, the runtime routing
// tuple and the workflow routing authority of one approved model. They only
// check shape; they never read a model policy or select a model.
import {exactKeys} from './workkeel-execution-policy.mjs';

const ID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$/;
const fail = message => { throw Error(`Model routing: ${message}`); };
function id(value) { if (typeof value !== 'string' || !ID.test(value) || ['__proto__', 'constructor', 'prototype'].includes(value)) fail('invalid identifier'); }
function sha(value) { if (!/^[a-f0-9]{64}$/.test(value ?? '')) fail('exact digest required'); }
function list(values) {
  if (!Array.isArray(values) || !values.length || values.length > 32 || new Set(values).size !== values.length) fail('invalid supported dimension list');
  for (const value of values) id(value);
}
function validateRoutingDimensions(model) {
  if (model.reasoning_efforts !== undefined) list(model.reasoning_efforts);
  if (model.service_tiers !== undefined) list(model.service_tiers);
}
export function validateModelPolicyPin(pin, {bridge = false} = {}) {
  exactKeys(pin, ['policy_id', 'version', 'sha256', ...(bridge ? ['min_quality'] : [])], bridge ? [] : ['context']);
  id(pin.policy_id); sha(pin.sha256);
  if (!Number.isSafeInteger(pin.version) || pin.version < 1) fail('invalid policy version');
  if (bridge && (!Number.isFinite(pin.min_quality) || pin.min_quality < 0 || pin.min_quality > 100)) fail('invalid approved quality floor');
  if (pin.context !== undefined) { exactKeys(pin.context, [], ['role']); if (pin.context.role !== undefined) id(pin.context.role); }
  return pin;
}
export function validateRoutingTuple(value) {
  exactKeys(value, ['provider', 'model', 'reasoning', 'service']);
  for (const dimension of Object.values(value)) id(dimension);
  return value;
}
export function validateWorkflowRoutingAuthority(model) {
  exactKeys(model.routing, ['provider', 'model', 'reasoning_efforts', 'service_tiers']);
  id(model.routing.provider); id(model.routing.model); validateRoutingDimensions(model.routing);
  if (model.connection?.kind === 'codex-subscription' && (model.routing.provider !== 'openai' || model.routing.model !== model.connection.model ||
      model.routing.reasoning_efforts.length !== 1 || model.routing.reasoning_efforts[0] !== model.connection.effort)) fail('subscription routing must retain its exact approved provider/model/effort connection');
  if (model.connection?.kind === 'gateway' && model.routing.model !== model.connection.model) fail('gateway routing cannot change its fixed approved model');
  return model.routing;
}
