// @ts-check
// Read-only host usage reader for `workkeel task metrics`. The functions are
// those of src/workkeel-host-usage.mjs and src/workkeel-dispatch.mjs at
// 03145a84, copied unchanged apart from the removed write paths (storeRoot
// never creates the store). The usage and dispatch commands left in Workkeel
// 3.0.0; this module never writes .ai-org/host-usage or .ai-org/dispatch.
import fs from 'node:fs/promises';
import {constants} from 'node:fs';
import path from 'node:path';
import {errorCode} from './files.mjs';
import {safeDirectory, existsEntry} from './workkeel-project.mjs';
import {readNativeTask, validateNativeTaskSnapshot} from './workkeel-tasks.mjs';
import {exactKeys, boundedInteger, executionDigest} from './workkeel-execution-policy.mjs';
import {observeSource, observeFileRead} from './workkeel-read-metrics.mjs';
import {readTaskFile, readTaskContractInput} from './task-contract.mjs';
import {validateModelPolicyPin} from './workkeel-model-pin.mjs';

const ROOT='.ai-org/host-usage', SCHEMA='workkeel.host-usage/v1';
const ID=/^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$/;
const TOKEN_KEYS=['input_tokens','cached_input_tokens','cache_write_input_tokens','output_tokens','reasoning_output_tokens','total_tokens'];
const ACTIVITY_KINDS=['planning','implementation','review','repair','verification'];
function activityKind(value) {if(value!==undefined&&value!==null&&!ACTIVITY_KINDS.includes(value))fail('host-activity-kind');return value??null;}
const LIMITS={bindings:1024,record:1024*1024,responses:4096};
const now=()=>new Date().toISOString();
const sameActor=(a,b)=>a?.agent_id===b?.agent_id&&a?.principal_id===b?.principal_id;
const number=x=>Number.isSafeInteger(x)&&x>=0;
const fail=(code,details={})=>{throw Object.assign(new Error(code),{code,...details});};
function object(value,keys) {
  if(!value||typeof value!=='object'||Array.isArray(value)||Object.keys(value).some(k=>!keys.includes(k)))fail('invalid-host-fields');
}
function id(value) {if(typeof value!=='string'||!ID.test(value))fail('invalid-host-identity');return value;}
function text(value,max=160) {if(value===null||value===undefined)return null;if(typeof value!=='string'||!value.trim()||value.length>max||/[\u0000-\u001f]/.test(value))fail('invalid-host-label');return value;}
function date(value) {if(typeof value!=='string'||value.length>40||!Number.isFinite(Date.parse(value)))fail('invalid-host-time');return new Date(value).toISOString();}
function tokens(value) {
  object(value,[...TOKEN_KEYS,'cost_usd']);
  if(value.cost_usd!==undefined&&value.cost_usd!==null)fail('host-cost-unsupported');
  return Object.fromEntries(TOKEN_KEYS.map(k=>{const v=value[k]??null;if(v!==null&&!number(v))fail('invalid-host-tokens');return [k,v];}));
}
const unknown=()=>Object.fromEntries(TOKEN_KEYS.map(k=>[k,null]));
function scopeTokens(value){
  const out=Object.fromEntries(TOKEN_KEYS.map(k=>[k,number(value?.[k])?value[k]:null]));
  if(out.cached_input_tokens!==null&&(out.input_tokens===null||out.cached_input_tokens>out.input_tokens))out.cached_input_tokens=null;
  if(out.reasoning_output_tokens!==null&&(out.output_tokens===null||out.reasoning_output_tokens>out.output_tokens))out.reasoning_output_tokens=null;
  const total=out.input_tokens!==null&&out.output_tokens!==null?out.input_tokens+out.output_tokens:null;
  out.total_tokens=number(total)?total:null;return out;
}

/** References describe only an already-bound source, never additional task attribution. */
export function nativeUsageScope(binding){
  const b=binding,source=b.source?.kind==='codex-rollout';
  const healthy=source&&b.source_status==='observed'&&!b.error_code&&Boolean(b.turn_started_at)&&Boolean(b.last_cumulative);
  const reference=healthy?scopeTokens(b.last_cumulative):unknown(),recorded=scopeTokens(b.usage);
  const outside=scopeTokens(Object.fromEntries(TOKEN_KEYS.map(k=>[k,reference[k]!==null&&recorded[k]!==null&&reference[k]>=recorded[k]?reference[k]-recorded[k]:null])));
  // A field's absence, an incomplete scan or an invalid counter cannot become a zero.
  const status=!source?'not-reported':b.error_code||b.source_status==='unavailable'||b.source_status==='partial-source'?'unavailable':
    !healthy?'unknown':b.collection_closed||['stopped','cancelled'].includes(b.status)?'stopped':b.turn_terminal?'complete':'pending';
  return {basis:source?(b.capture_turn_from_start?'after-claim':'after-attachment'):'host-reported-operation',
    started_at:b.capture_turn_from_start?b.claim_at:b.created_at,
    task_coverage_complete:false,
    excluded_response_count:source&&number(b.unassigned_responses)?b.unassigned_responses:null,
    turn_reference:{status,usage:reference,outside_operation_usage:outside,
      started_at:source?b.turn_started_at??null:null,ended_at:source?b.turn_ended_at??null:null,
      observed_at:source?b.last_source_at??null:null,attribution:'source-turn-only-not-task-total'}};
}

async function readFile(file,max=LIMITS.record) {
  const handle=await fs.open(file,constants.O_RDONLY|constants.O_NOFOLLOW|constants.O_NONBLOCK);
  try {
    const before=await handle.stat();if(!before.isFile()||before.size>max)fail('host-record-bound');
    const bytes=Buffer.alloc(before.size+1);const {bytesRead}=await handle.read(bytes,0,bytes.length,0);
    const after=await handle.stat();
    if(bytesRead!==before.size||after.size!==before.size||after.mtimeMs!==before.mtimeMs)fail('host-record-changed');
    observeFileRead(bytesRead);
    return new TextDecoder('utf-8',{fatal:true}).decode(bytes.subarray(0,bytesRead));
  } finally {await handle.close();}
}
async function record(target,ref) {
  const dir=await safeDirectory(target,path.posix.dirname(ref));
  observeSource(target,ref);
  const envelope=JSON.parse(await readFile(path.join(dir,path.posix.basename(ref))));
  object(envelope,['value','sha256']);
  if(executionDigest(envelope.value)!==envelope.sha256)fail('host-record-integrity');
  return envelope.value;
}
async function storeRoot(target) {
  const dir=await safeDirectory(target,ROOT);
  const ignore=path.join(dir,'.gitignore');
  if(await readFile(ignore,32)!=='*\n')fail('host-ignore-policy');
  return dir;
}
async function names(target) {
  const dir=await storeRoot(target);observeSource(target,ROOT);
  const out=[];
  const entries=await fs.opendir(dir);
  for await(const entry of entries) {
    if(['.gitignore','.locks'].includes(entry.name))continue;
    if(out.length>=LIMITS.bindings)fail('host-inventory-bound');
    if(!ID.test(entry.name)||!entry.isDirectory()||entry.isSymbolicLink())fail('host-inventory-invalid');
    out.push(entry.name);
  }
  return out.sort();
}
function assertBinding(b,bindingId) {
  if(b?.schema_version!==SCHEMA||b.binding_id!==bindingId||!ID.test(b.task_id??'')||
    !['active','paused','completed','interrupted','stopped','cancelled','error'].includes(b.status)||
    !['codex-rollout','host-report'].includes(b.source?.kind)||!ID.test(b.source.thread_id??'')||!ID.test(b.source.turn_id??'')||
    !Array.isArray(b.responses)||b.responses.length>LIMITS.responses||!Array.isArray(b.reports)||b.reports.length>LIMITS.responses)fail('host-binding-invalid');
  const sha=value=>typeof value==='string'&&/^[a-f0-9]{64}$/.test(value);
  if(!sha(b.contract_sha256)||!sha(b.task_hash)||!number(b.task_version)||b.task_version<1||typeof b.capture_turn_from_start!=='boolean'||
    !['real-task','fixture','paired-experiment','unspecified'].includes(b.sample_kind)||!number(b.assigned_responses)||!number(b.unassigned_responses)||
    b.assigned_responses>LIMITS.responses||b.unassigned_responses>LIMITS.responses)fail('host-binding-invalid');
  object(b.actor,['agent_id','principal_id']);id(b.actor.agent_id);id(b.actor.principal_id);id(b.claim_id);
  object(b.source,['kind','path','thread_id','turn_id','start_offset']);
  if(b.source.start_offset!==undefined&&(!number(b.source.start_offset)||b.source.kind!=='codex-rollout'))fail('host-source-offset');
  activityKind(b.activity_kind);
  if(b.activity_reports!==undefined){if(!Array.isArray(b.activity_reports)||b.activity_reports.length>LIMITS.responses)fail('host-binding-invalid');const seen=new Set();for(const r of b.activity_reports){object(r,['id','digest']);id(r.id);if(!sha(r.digest)||seen.has(r.id))fail('host-binding-invalid');seen.add(r.id);}}
  if(b.source.kind==='codex-rollout'&&(typeof b.source.path!=='string'||b.source.path.length>4096||!path.isAbsolute(b.source.path)))fail('host-binding-invalid');
  if(b.source.kind==='host-report'&&b.source.path!==undefined)fail('host-binding-invalid');
  for(const field of ['created_at','claim_at'])date(b[field]);
  for(const field of ['observed_at','collected_at','last_source_at','turn_started_at','turn_ended_at','stop_at','activity_observed_at'])if(b[field]!==null&&b[field]!==undefined)date(b[field]);
  for(const field of ['tool','provider','model','reasoning'])text(b[field]);
  for(const field of ['model_mixed','reasoning_mixed','collection_closed'])if(b[field]!==undefined&&typeof b[field]!=='boolean')fail('host-binding-invalid');
  if(b.source_status!==undefined&&!['unobserved','partial-source','observed','reporter-observed','unavailable'].includes(b.source_status))fail('host-binding-invalid');
  if(b.turn_terminal!==null&&!['completed','interrupted'].includes(b.turn_terminal))fail('host-binding-invalid');
  if(b.error_code!==null&&b.error_code!==undefined&&(typeof b.error_code!=='string'||!/^host-[a-z-]{1,90}$/.test(b.error_code)))fail('host-binding-invalid');
  tokens(b.usage);if(b.last_cumulative!==null)tokens(b.last_cumulative);
  if(b.last_ordinal!==null&&!number(b.last_ordinal)||b.turn_duration_ms!==null&&!number(b.turn_duration_ms))fail('host-binding-invalid');
  if(b.execution_duration_ms===null) {if(!Array.isArray(b.execution_intervals)||b.execution_intervals.length)fail('host-binding-invalid');}
  else {if(!number(b.execution_duration_ms))fail('host-binding-invalid');intervals(b.execution_intervals,b.execution_duration_ms);}
  const seen=new Set();
  for(const entry of b.responses) {object(entry,['key','digest']);if(!sha(entry.key)||!sha(entry.digest)||seen.has(entry.key))fail('host-binding-invalid');seen.add(entry.key);}
  seen.clear();for(const entry of b.reports) {object(entry,['id','digest']);id(entry.id);if(!sha(entry.digest)||seen.has(entry.id))fail('host-binding-invalid');seen.add(entry.id);}
  if(b.source.kind==='codex-rollout'&&b.assigned_responses+b.unassigned_responses!==b.responses.length||b.source.kind==='host-report'&&b.assigned_responses!==b.reports.length)fail('host-binding-invalid');
  if(b.checkpoint!==null) {
    object(b.checkpoint,['ino','dev','offset','anchor']);
    if(!/^[0-9]{1,32}$/.test(b.checkpoint.ino)||!/^[0-9]{1,32}$/.test(b.checkpoint.dev)||!number(b.checkpoint.offset)||!sha(b.checkpoint.anchor))fail('host-binding-invalid');
  }
}
async function load(target,bindingId) {
  id(bindingId);const b=await record(target,`${ROOT}/${bindingId}/binding.json`);assertBinding(b,bindingId);return b;
}
function measurement(b) {
  const usageScope=nativeUsageScope(b);
  const final=b.status==='completed';
  const observed=b.assigned_responses>0||b.reports.length>0||Boolean(b.turn_terminal)||b.execution_duration_ms!==null;
  const intervals=b.execution_intervals??[];
  const op={operation_id:b.binding_id,node:'native-host',visit:0,attempt:0,model_id:null,selection_reason:'host-owned',
    requested_model:null,runtime_model:b.model??null,observed_model:null,tool:b.tool??null,provider:b.provider??null,
    requested_reasoning:b.reasoning?{name:'effort',value:b.reasoning}:null,reported_reasoning:b.reasoning??null,
    sample_kind:b.sample_kind,connection_kind:'native',state:b.status==='active'?'unconfirmed':b.status,
    result_recorded:final,coverage_complete:false,usage_source:'native-host-report',usage:{...b.usage,cost_usd:null},usage_scope:usageScope,
    dispatched_at:intervals.length===1?intervals[0].started_at:null,completed_at:intervals.length===1?intervals[0].completed_at:null,
    ended_at:intervals.length===1?intervals[0].completed_at:null,last_observed_at:b.observed_at??null,
    adapter_elapsed_ms:b.execution_duration_ms??null,observed_elapsed_ms:null,execution_intervals:intervals,
    timing_source:b.execution_duration_ms!==null?'reporter-declared execution intervals':null,
    reported_turn_duration_ms:b.turn_duration_ms??null,
    reported_turn_duration_basis:b.turn_duration_ms!==null?'host-reported turn duration including tools; not active or model compute time':null};
  op.activity_kind=b.activity_kind??null;op.actor=structuredClone(b.actor);
  if(b.dispatch){Object.assign(op,{execution_id:b.dispatch.execution_id,display_label:b.dispatch.display_label,selection_reason:b.dispatch.selection_reason,requested_model:b.dispatch.model,requested_reasoning:b.dispatch.reasoning?{name:'effort',value:b.dispatch.reasoning}:null,activity_kind:b.dispatch.activity_kind});}
  if(b.dispatch?.model_snapshot){const selected=b.dispatch.model_snapshot.selected;Object.assign(op,{model_snapshot:b.dispatch.model_snapshot,selected_model:selected.model,selected_reasoning:selected.reasoning,selected_service:selected.service,reported_service:null,service_report_source:'unreported'});}
  op.selection_match=!b.dispatch||!b.model?'unknown':b.dispatch.model!==b.model?'mismatch':b.dispatch.reasoning===null?'match':b.reasoning===null?'unknown':b.dispatch.reasoning===b.reasoning?'match':'mismatch';
  const usage=Object.fromEntries(['input_tokens','output_tokens','cost_usd'].map(k=>[k,{total:null,known_subtotal:op.usage[k]??null,
    observed_operations:op.usage[k]!==null?1:0,complete_operations:final&&op.usage[k]!==null?1:0,total_operations:observed?1:0,complete:false}]));
  return {schema_version:'workkeel.host-measurements/v1',authority:'observation-only',mutation_status:'no-write',
    measurement_source:'native-host-report',run_id:b.binding_id,task_id:b.task_id,dispatch_execution_id:b.dispatch?.execution_id??null,
    runner_state:b.status==='active'?'running':b.status,created_at:b.created_at,
    last_observed_at:b.observed_at??null,collection_closed:Boolean(b.collection_closed),collection_status:b.collection_closed?'stopped':b.status==='active'?'running':b.status==='completed'?'completed':b.status==='error'?'error':'stopped',
    capture_start:b.capture_turn_from_start?b.claim_at:b.created_at,capture_label:b.capture_turn_from_start?'Explicit bound turn, samples before claim excluded':'After explicit attachment baseline',
    read_at:now(),coverage_complete:false,coverage:b.capture_turn_from_start?'bound-turn-after-claim-only':'bound-host-interval-only',usage_scope:usageScope,
    reporter_trust:'attributed local report; not provider-authenticated',source_kind:b.source.kind,
    wall_elapsed_ms:null,wall_time_basis:'Unavailable; never inferred from task or binding residence.',
    progress:{recorded_attempts:observed?1:0,completed_attempts:final?1:0,unresolved_attempts:['paused','interrupted','error'].includes(b.status)?1:0,percent:null},usage,
    timing:{adapter_work_ms:b.execution_duration_ms??null,known_adapter_work_ms:b.execution_duration_ms??null,
      measured_operations:b.execution_duration_ms!==null?1:0,total_operations:observed?1:0,meaning:'Reporter-declared execution intervals only; host turn elapsed time is separate.'},
    observations:{response_count:b.assigned_responses,unassigned_response_count:b.unassigned_responses,last_observed_at:b.observed_at??null,
      last_collected_at:b.collected_at??null,source_status:b.source_status??'unobserved',error_code:b.error_code??null,
      reported_turn_duration_ms:b.turn_duration_ms??null,mixed_model:b.model_mixed??false,mixed_reasoning:b.reasoning_mixed??false},operations:observed?[op]:[],task_acceptance:'not-performed',
    limitations:['Coverage is limited to the explicitly bound host operation; other turns and child agents are not inferred.',
      'Unknown remains null; observations are not a process liveness guarantee or task acceptance.']};
}
async function checkTask(target,b) {
  const task=await readNativeTask(target,b.task_id);
  const claim=task.history[b.task_version-1];
  if(task.contract_sha256!==b.contract_sha256||task.contract.execution.runtime.kind!=='host-owned'||claim?.hash!==b.task_hash||claim.action!=='claim'||
    !sameActor(claim.actor,b.actor)||claim.at!==b.claim_at)fail('host-task-binding-changed');
  const stop=task.history.slice(b.task_version).find(e=>['release','rework','cancel'].includes(e.action));
  if(b.dispatch){const ticket=await readDispatchTicket(target,b.dispatch.execution_id);if(ticket.task_id!==b.task_id||ticket.claim_id!==b.claim_id||!sameActor(ticket.actor,b.actor)||executionDigest(dispatchFields(ticket))!==executionDigest(b.dispatch))fail('host-dispatch-binding');}
  return {task,stopAt:stop?.at??null};
}
function dispatchFields(ticket){return {execution_id:ticket.execution_id,display_label:ticket.display_label,model:ticket.selected.model,reasoning:ticket.selected.reasoning,selection_reason:ticket.selected.selection_reason,activity_kind:ticket.node.activity_kind,created_at:ticket.created_at,...(ticket.model_snapshot?{model_snapshot:ticket.model_snapshot}:{})};}
function intervals(value,duration) {
  if(value===undefined) {if(duration!==undefined&&duration!==null)fail('host-execution-intervals-required');return [];}
  if(!Array.isArray(value)||!value.length||value.length>128||!number(duration))fail('invalid-host-execution-intervals');
  let previous=-Infinity;
  const out=[];
  for(const v of value) {
    object(v,['started_at','completed_at']);const start=date(v.started_at),end=date(v.completed_at),a=Date.parse(start),z=Date.parse(end);
    if(a<previous||z<a)fail('invalid-host-execution-interval-order');previous=a;
    const last=out.at(-1);
    if(last&&a<=Date.parse(last.completed_at)){if(z>Date.parse(last.completed_at))last.completed_at=end;}
    else out.push({started_at:start,completed_at:end});
  }
  const total=out.reduce((sum,r)=>sum+Date.parse(r.completed_at)-Date.parse(r.started_at),0);
  if(total!==duration)fail('host-execution-duration-mismatch');return out;
}

export async function readHostMeasurements(target) {
  const byTask=new Map(),errors=[];let indexReads=0;
  if(!await existsEntry(target,ROOT))return {byTask,errors,index_reads:0};
  let entries;
  try{entries=await names(target);}catch{return {byTask,errors:[{run_id:null,task_id:null,code:'host-inventory-unavailable'}],index_reads:0};}
  for(const entry of entries) {
    let taskId=null;
    try {
      indexReads++;const b=await load(target,entry);taskId=b.task_id;await checkTask(target,b);
      const p=await record(target,`${ROOT}/${entry}/measurement.json`);
      if(p.binding_sha256!==executionDigest(b)||p.measurement?.task_id!==taskId||p.measurement?.run_id!==entry)fail('host-projection-changed');
      // Re-project verified private state rather than trusting arbitrary display fields.
      const m=measurement(b);if(!byTask.has(taskId))byTask.set(taskId,[]);byTask.get(taskId).push(m);
      if(b.error_code)errors.push({run_id:entry,task_id:taskId,code:b.error_code});
    }catch(error){const caught=errorCode(error);errors.push({run_id:entry,task_id:taskId,code:
      typeof caught==='string'&&['host-claim-proof-missing','host-claim-proof-invalid','host-record-integrity','host-projection-changed','host-task-binding-changed'].includes(caught)
        ?caught:'host-measurement-unavailable'});}
  }
  return {byTask,errors,index_reads:indexReads};
}

// Dispatch ticket validation, read-only (src/workkeel-dispatch.mjs at 03145a84).
const DISPATCH_ROOT='.ai-org/dispatch';
const UUID=/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/;
const dispatchFail=message=>{throw new Error(`Dispatch: ${message}`);};
function dispatchLabel(value) {if(typeof value!=='string'||!value.trim()||value.length>160||/[\x00-\x1f\x7f]/.test(value))dispatchFail('invalid label');}
function dispatchId(value) {if(typeof value!=='string'||!ID.test(value))dispatchFail('invalid identifier');}
function repositoryPath(value) {
  if(typeof value!=='string'||value.length>1024||value.trim()!==value||!value||/[\\\x00-\x1f\x7f*?\[\]{}:]/.test(value)||path.posix.isAbsolute(value)||path.win32.isAbsolute(value)||
    value!=='.'&&value.split('/').some(p=>!p||p==='.'||p==='..'))dispatchFail('invalid scope path');
}
const under=(file,root)=>root==='.'||file===root||file.startsWith(`${root}/`);
function paths(values) {if(!Array.isArray(values)||values.length>128||new Set(values).size!==values.length)dispatchFail('invalid scope paths');values.forEach(repositoryPath);}

function validateDispatchPolicy(policy) {
  exactKeys(policy,['schema_version','models','default_alias','conservative_alias','parallelism'],['model_policy']);
  if(policy.model_policy!==undefined)validateModelPolicyPin(policy.model_policy,{bridge:true});
  if(policy.schema_version!=='workkeel.dispatch-policy/v1'||!Array.isArray(policy.models)||!policy.models.length||policy.models.length>32)dispatchFail('invalid policy');
  boundedInteger(policy.parallelism,1,16,'dispatch parallelism');
  const aliases=new Set();
  for(const model of policy.models) {
    exactKeys(model,['alias','provider','model','reasoning','data_classes'],['reasoning_efforts','service_tiers']);dispatchId(model.alias);dispatchLabel(model.provider);dispatchLabel(model.model);
    validateRoutingDimensions(model);
    if(model.reasoning!==null)dispatchLabel(model.reasoning);
    if(aliases.has(model.alias))dispatchFail('duplicate model alias');aliases.add(model.alias);
    if(!Array.isArray(model.data_classes)||!model.data_classes.length||new Set(model.data_classes).size!==model.data_classes.length||model.data_classes.some(x=>!['public','internal'].includes(x)))dispatchFail('invalid data classes');
  }
  if(!aliases.has(policy.default_alias)||!aliases.has(policy.conservative_alias))dispatchFail('unapproved default alias');
  return policy;
}
function selectDispatchModel(policy,route={}) {
  validateDispatchPolicy(policy);exactKeys(route,[],['alias','risk','classifier']);
  if(route.risk!==undefined&&!['standard','high'].includes(route.risk))dispatchFail('invalid risk');
  if(route.alias!==undefined&&!policy.models.some(m=>m.alias===route.alias))dispatchFail('unapproved explicit alias');
  let advisory=null;
  if(route.classifier!==undefined) {
    exactKeys(route.classifier,['alias','eligible'],['name','tier','selection_reason','model_called']);dispatchId(route.classifier.alias);
    for(const key of ['name','tier','selection_reason'])if(route.classifier[key]!==undefined)dispatchLabel(route.classifier[key]);
    if(route.classifier.model_called!==undefined&&route.classifier.model_called!==false)dispatchFail('classifier must be local advisory metadata');
    if(typeof route.classifier.eligible!=='boolean')dispatchFail('invalid classifier eligibility');
    advisory=structuredClone(route.classifier);
  }
  let alias=policy.default_alias,reason='default';
  if(route.alias!==undefined) {alias=route.alias;reason='explicit';}
  else if(advisory) {
    const eligible=policy.models.some(m=>m.alias===advisory.alias)&&advisory.eligible;
    alias=eligible?advisory.alias:policy.conservative_alias;reason=eligible?'classifier-advisory':'conservative-uncertain-classifier';
  }
  if(route.risk==='high') {alias=policy.conservative_alias;reason='conservative-high-risk';}
  return {...structuredClone(policy.models.find(m=>m.alias===alias)),selection_reason:reason,classifier:advisory,policy_sha256:executionDigest(policy)};
}
function validateDispatchCapabilities(capabilities) {
  exactKeys(capabilities,['host','models']);dispatchLabel(capabilities.host);
  if(!Array.isArray(capabilities.models)||!capabilities.models.length||capabilities.models.length>128)dispatchFail('invalid host capabilities');
  for(const model of capabilities.models) {
    exactKeys(model,['provider','model','reasoning'],['service_tiers']);dispatchLabel(model.provider);dispatchLabel(model.model);
    validateRoutingDimensions(model);
    if(!Array.isArray(model.reasoning)||!model.reasoning.length||model.reasoning.length>16)dispatchFail('invalid reasoning capabilities');
    for(const effort of model.reasoning)if(effort!==null)dispatchLabel(effort);
  }
  return capabilities.host;
}
function assertDispatchCapability(selection,capabilities) {
  validateDispatchCapabilities(capabilities);
  if(!capabilities.models.some(m=>m.provider===selection.provider&&m.model===selection.model&&m.reasoning.includes(selection.reasoning)&&
    (selection.service===undefined||m.service_tiers?.includes(selection.service))))dispatchFail('host capability mismatch; explicit model, reasoning and selected service support required');
  return capabilities.host;
}
function nodeShape(node) {
  exactKeys(node,['id','activity_kind','depends_on','read_paths','write_paths']);dispatchId(node.id);paths(node.read_paths);paths(node.write_paths);
  if(!['implementation','review','repair','verification','planning'].includes(node.activity_kind))dispatchFail('invalid activity kind');
  if(node.activity_kind==='review'&&node.write_paths.length)dispatchFail('review must be read-only');
  if(!Array.isArray(node.depends_on)||node.depends_on.length>64||new Set(node.depends_on).size!==node.depends_on.length)dispatchFail('invalid dependencies');node.depends_on.forEach(dispatchId);
}
async function readDispatchTicket(target,executionId) {
  if(typeof executionId!=='string'||!UUID.test(executionId))dispatchFail('invalid execution ID');
  const matches=(await inventory(target)).filter(name=>name.startsWith(`${executionId}-`));
  if(matches.length!==1)dispatchFail('ticket missing or ambiguous');
  const envelope=JSON.parse((await readTaskFile(target,`${DISPATCH_ROOT}/${matches[0]}`)).content);
  exactKeys(envelope,['value','sha256']);
  if(envelope.value?.schema_version!=='workkeel.dispatch-ticket/v1'||envelope.value.execution_id!==executionId||executionDigest(envelope.value)!==envelope.sha256)dispatchFail('ticket integrity');
  const ticket=envelope.value;
  exactKeys(ticket,['schema_version','execution_id','display_label','operation_id','request_sha256','task_id','task_version','task_hash','contract_sha256','actor','claim_id','created_at','cwd','node','route','selected','requested_host','host_binding_id','policy_ref','policy_file_sha256','policy_parallelism','status','usage','authority'],['model_policy','model_snapshot','capabilities','capability_sha256']);
  dispatchId(ticket.operation_id);dispatchLabel(ticket.requested_host);if(ticket.display_label!==null)dispatchLabel(ticket.display_label);
  if(!/^[a-f0-9]{64}$/.test(ticket.request_sha256)||ticket.status!=='prepared'||ticket.host_binding_id!==null||ticket.authority!=='task-claim-only'||
    executionDigest(ticket.usage)!==executionDigest({input_tokens:null,output_tokens:null,execution_duration_ms:null})||!Number.isFinite(Date.parse(ticket.created_at)))dispatchFail('invalid ticket metadata');
  exactKeys(ticket.actor,['agent_id','principal_id']);dispatchId(ticket.actor.agent_id);dispatchId(ticket.actor.principal_id);
  nodeShape(ticket.node);
  if(!Number.isSafeInteger(ticket.task_version)||ticket.task_version<1)dispatchFail('invalid task version');
  const task=await readNativeTask(target,ticket.task_id),claim=task.history[ticket.task_version-1];
  if(task.contract_sha256!==ticket.contract_sha256||claim?.action!=='claim'||claim.hash!==ticket.task_hash||
    claim.actor.agent_id!==ticket.actor?.agent_id||claim.actor.principal_id!==ticket.actor?.principal_id)dispatchFail('historical claim mismatch');
  if(![task.claim?.id,task.delivery?.claim_id,...task.attempts.flatMap(a=>[a.claim?.id,a.delivery?.claim_id])].includes(ticket.claim_id)) {
    // Cancellation can remove the active claim ID. Only an explicitly retained
    // original body, anchored to the current canonical hash chain, can prove it.
    // This read-only proof never makes an ended claim eligible for new execution.
    const ref=`.ai-org/artifacts/${task.id}/dispatch-claim-${claim.hash}.json`;
    if(!await existsEntry(target,ref))throw Object.assign(new Error('Dispatch: historical claim mismatch; retained proof missing'),{code:'host-claim-proof-missing'});
    let snapshot;
    try {
      snapshot=validateNativeTaskSnapshot((await readTaskContractInput(target,ref)).document,task.id);
    if(snapshot.version!==ticket.task_version||snapshot.state!=='build'||snapshot.contract_sha256!==ticket.contract_sha256||
      snapshot.claim?.id!==ticket.claim_id||snapshot.claim?.actor?.agent_id!==ticket.actor.agent_id||snapshot.claim?.actor?.principal_id!==ticket.actor.principal_id||
      executionDigest(snapshot.history)!==executionDigest(task.history.slice(0,ticket.task_version)))dispatchFail('historical claim snapshot mismatch');
    } catch(error) {
      throw Object.assign(new Error('Dispatch: historical claim snapshot mismatch'),{code:'host-claim-proof-invalid'});
    }
  }
  const policyInput=await pinnedPolicy(target,task,ticket.policy_ref);
  if(policyInput.digest!==ticket.policy_file_sha256||executionDigest(policyInput.document)!==ticket.selected.policy_sha256||
    policyInput.document.parallelism!==ticket.policy_parallelism)dispatchFail('policy binding changed');
  const legacy=selectDispatchModel(policyInput.document,ticket.route);
  if(ticket.model_policy!==undefined) {
    if(!ticket.model_snapshot||!ticket.capabilities||ticket.capability_sha256!==executionDigest(ticket.capabilities))dispatchFail('layered selection capability pin changed');
    if(assertDispatchCapability(ticket.selected,ticket.capabilities)!==ticket.requested_host)dispatchFail('prepared host identity changed');
    // Layered tickets need model routing, which stays in the goal layer until batch 5.
    const {resolveDispatchModelRouting}=await import('./workkeel-model-routing.mjs');
    const routing=await resolveDispatchModelRouting(target,task,policyInput.document,{model_policy:ticket.model_policy,capabilities:ticket.capabilities,node:ticket.node,route:ticket.route},{historical:true});
    const selected={...routing.model,selection_reason:'layered-model-policy',classifier:legacy.classifier,policy_sha256:executionDigest(policyInput.document)};
    if(executionDigest(routing.snapshot)!==executionDigest(ticket.model_snapshot)||executionDigest(selected)!==executionDigest(ticket.selected))dispatchFail('immutable layered selected model or snapshot changed');
  } else {
    if(['model_snapshot','capabilities','capability_sha256'].some(k=>Object.hasOwn(ticket,k))||policyInput.document.model_policy)dispatchFail('layered selection pin missing');
    if(executionDigest(legacy)!==executionDigest(ticket.selected))dispatchFail('selected model changed');
  }
  if(ticket.cwd!==task.contract.environment.cwd)dispatchFail('task working directory changed');
  for(const kind of ['read_paths','write_paths'])if(ticket.node[kind].some(ref=>!task.contract.environment[kind].some(root=>under(ref,root))))dispatchFail('scope exceeds task contract');
  const operationKey=executionDigest({task_id:task.id,operation_id:ticket.operation_id});
  if(matches[0]!==`${executionId}-${operationKey}.json`)dispatchFail('operation identity changed');
  return ticket;
}
async function inventory(target) {
  const dir=await safeDirectory(target,DISPATCH_ROOT),entries=[];
  for await(const entry of await fs.opendir(dir)) {
    if(entry.name==='.gitignore')continue;
    if(entries.length>=1024||!entry.isFile()||entry.isSymbolicLink()||!UUID.test(entry.name.slice(0,36))||!/^-[a-f0-9]{64}\.json$/.test(entry.name.slice(36)))dispatchFail('invalid ticket inventory');
    entries.push(entry.name);
  }
  return entries;
}
async function pinnedPolicy(target,task,ref) {
  repositoryPath(ref);
  if(!task.contract.environment.data.policy_refs.includes(ref))dispatchFail('policy must be pinned in task data policy refs');
  const pin=task.authority_pins.find(p=>p.path===ref);
  const input=await readTaskContractInput(target,ref);
  if(!pin||pin.sha256!==input.digest)dispatchFail('policy authority pin changed');
  validateDispatchPolicy(input.document);return input;
}
// validateRoutingDimensions of src/workkeel-model-routing.mjs at 03145a84.
const ROUTING_ID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$/;
const routingFail = message => { throw Error(`Model routing: ${message}`); };
function routingId(value) { if (typeof value !== 'string' || !ROUTING_ID.test(value) || ['__proto__', 'constructor', 'prototype'].includes(value)) routingFail('invalid identifier'); }
function routingList(values) {
  if (!Array.isArray(values) || !values.length || values.length > 32 || new Set(values).size !== values.length) routingFail('invalid supported dimension list');
  for (const value of values) routingId(value);
}
function validateRoutingDimensions(model) {
  if (model.reasoning_efforts !== undefined) routingList(model.reasoning_efforts);
  if (model.service_tiers !== undefined) routingList(model.service_tiers);
}
