// @ts-check
import fs from 'node:fs/promises';
import { constants } from 'node:fs';
import path from 'node:path';
import { readNativeTask, taskCandidateHead, evidenceStatus as taskEvidenceStatus } from './workkeel-tasks.mjs';
import { readTaskProject, assertActor, safeDirectory, existsEntry, readNativeGit } from './workkeel-project.mjs';
import { readTaskContractInput, readTaskFile } from './task-contract.mjs';
import { withProjectMutationLock } from './workkeel-lock.mjs';
import { durableAtomicCreate, sha256, errorCode } from './files.mjs';
import { executionDigest, exactKeys } from './workkeel-execution-policy.mjs';
import { projectTaskTiming } from './workkeel-task-timing.mjs';
import { observeFileRead, observeSource } from './workkeel-read-metrics.mjs';
import {validateDeliveryProgress,validateIteration,iterationEvidence,summarizeIterations} from './workkeel-iteration.mjs';

const SHA = /^[a-f0-9]{40}(?:[a-f0-9]{24})?$/;
const bounded = (value, max=2000) => typeof value==='string' && value.trim().length>0 && value.length<=max;
export function safeObservationLink(value, kind) {
  if (typeof value !== 'string' || value.length>500) return null;
  if (kind==='conversation') return /^codex:\/\/threads\/[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(value) ? value : null;
  return /^https:\/\/github\.com\/[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+\/pull\/[1-9][0-9]*$/.test(value) ? value : null;
}
function validateObservation(value, task) {
  exactKeys(value,['schema_version','task_id','task_version','actor','candidate_revision','observed_at','source','sample_kind','comparison_group','checks','links','note'],['pre_delivery_review','delivery_progress','iteration']);
  if (value.schema_version!=='workkeel.task-observation/v1' || value.task_id!==task.id || !Number.isSafeInteger(value.task_version) || value.task_version<1 || value.task_version>task.version) throw Error('Invalid task observation binding');
  if (!(value.candidate_revision===null || SHA.test(value.candidate_revision)) || !bounded(value.source,160) || !bounded(value.note)) throw Error('Invalid observation metadata');
  if (typeof value.observed_at!=='string' || !/^\d{4}-\d\d-\d\dT/.test(value.observed_at) || !Number.isFinite(Date.parse(value.observed_at)) || Date.parse(value.observed_at)>Date.now()+300000) throw Error('Invalid observation timestamp');
  if (!['real-task','paired-experiment','fixture','unspecified'].includes(value.sample_kind) || !(value.comparison_group===null || bounded(value.comparison_group,120))) throw Error('Invalid measurement grouping');
  if (!Array.isArray(value.checks) || value.checks.length>40) throw Error('Invalid check inventory');
  for (const check of value.checks) {
    exactKeys(check,['name','status','evidence_ref']);
    if (!bounded(check.name,160) || !['pass','fail','unknown'].includes(check.status) || !(check.evidence_ref===null || bounded(check.evidence_ref,500))) throw Error('Invalid check observation');
  }
  exactKeys(value.links,['conversation','pull_request']);
  for (const kind of ['conversation','pull_request']) if (value.links[kind]!==null && !safeObservationLink(value.links[kind],kind)) throw Error('Unsupported observation link');
  if (value.pre_delivery_review!==undefined) {
    const review=value.pre_delivery_review;
    exactKeys(review,['review_id','judgment','findings_count','evidence_ref']);
    if (typeof review.review_id!=='string'||!/^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$/.test(review.review_id)||
      !['pass','fail'].includes(review.judgment)||!Number.isSafeInteger(review.findings_count)||review.findings_count<0||!bounded(review.evidence_ref,500))throw Error('Invalid pre-delivery review');
    if(value.candidate_revision===null||task.history[value.task_version-1]?.state!=='build')throw Error('Pre-delivery review requires a candidate and a build-stage task version');
  }
  if(value.delivery_progress!==undefined)validateDeliveryProgress(value.delivery_progress,value);
  if(value.iteration!==undefined)validateIteration(value.iteration,value);
  return value;
}
async function checkEvidence(target, value) {
  const pins=[];
  for(const check of [...value.checks,...(value.pre_delivery_review?[value.pre_delivery_review]:[]),...iterationEvidence(value).map(evidence_ref=>({evidence_ref}))]) if(check.evidence_ref!==null) {
    const file=await readTaskFile(target,check.evidence_ref);
    if(!file.content.trim())throw Error('Check evidence is empty');
    pins.push({path:check.evidence_ref,sha256:file.digest});
  }
  return pins;
}
/** Append attributed observations, without modifying task state or acceptance. */
export async function recordTaskObservation(target, id, value) {
  return withProjectMutationLock(target,async()=>{
    const task=await readNativeTask(target,id),project=await readTaskProject(target);
    validateObservation(value,task);assertActor(project.policy,value.actor);
    const record={value,evidence:await checkEvidence(target,value)},sha256=executionDigest(record);
    // Validate the whole bounded history before any append or replay. Review IDs
    // bind the complete observation, including attribution and pinned evidence.
    const history=await observation(target,task);
    const previous=value.pre_delivery_review&&history.records?.find(item=>item.pre_delivery_review?.review_id===value.pre_delivery_review.review_id);
    if(previous&&executionDigest(previous)!==executionDigest(value))throw Error('Pre-delivery review ID already binds a different observation');
    const priorIteration=value.iteration&&history.records?.find(item=>item.iteration?.id===value.iteration.id);
    if(priorIteration&&executionDigest(priorIteration)!==executionDigest(value))throw Error('Iteration ID already binds a different observation');
    if(!previous&&!priorIteration&&value.task_version!==task.version)throw Error('Stale task observation; inspect the current task');
    const ref=`.ai-org/observations/${id}`,directory=await safeDirectory(target,ref,{create:true});
    // Keep project-local observations out of product changes and ordinary Git staging.
    const ignoreRef='.ai-org/observations/.gitignore';
    try{await durableAtomicCreate(path.join(target,ignoreRef),'*\n');}
    catch(error){if(errorCode(error)!=='EEXIST')throw error;if((await readTaskFile(target,ignoreRef)).content!=='*\n')throw Error('Observation ignore policy changed; inspect before recording');}
    const file=path.join(directory,sha256+'.json');
    if(await existsEntry(target,`${ref}/${sha256}.json`)) {
      const existing=(await readTaskContractInput(target,`${ref}/${sha256}.json`)).document;
      if(executionDigest(existing.record)!==sha256 || existing.sha256!==sha256)throw Error('Observation digest mismatch');
      return {schema_version:'workkeel.observation-result/v1',path:`${ref}/${sha256}.json`,replayed:true,acceptance_granted:false};
    }
    if((await fs.readdir(directory)).length>=64)throw Error('Observation limit reached; preserve this history');
    await durableAtomicCreate(file,JSON.stringify({record,sha256},null,2)+'\n');
    return {schema_version:'workkeel.observation-result/v1',path:`${ref}/${sha256}.json`,replayed:false,acceptance_granted:false};
  });
}
async function observation(target,task) {
  const ref=`.ai-org/observations/${task.id}`;
  if(!await existsEntry(target,ref))return {status:'unobserved',value:null,records:[]};
  const directory=await safeDirectory(target,ref),names=(await fs.readdir(directory)).sort();
  if(names.length>64)throw Error('Observation history exceeds limit');
  const records=[],pins=new Map(),reviewIds=new Set(),iterationIds=new Set(),project=await readTaskProject(target);
  for(const name of names){
    if(!/^[a-f0-9]{64}\.json$/.test(name))throw Error('Invalid observation file');
    const doc=(await readTaskContractInput(target,`${ref}/${name}`)).document;
    exactKeys(doc,['record','sha256']);exactKeys(doc.record,['value','evidence']);
    if(doc.sha256!==name.slice(0,-5)||executionDigest(doc.record)!==doc.sha256)throw Error('Observation integrity failure');
    validateObservation(doc.record.value,task);
    assertActor(project.policy,doc.record.value.actor);
    if(executionDigest(await checkEvidence(target,doc.record.value))!==executionDigest(doc.record.evidence))throw Error('Observation evidence changed');
    for(const pin of doc.record.evidence)pins.set(pin.path,pin);
    const reviewId=doc.record.value.pre_delivery_review?.review_id;
    if(reviewId&&reviewIds.has(reviewId))throw Error('Duplicate pre-delivery review ID in observation history');
    if(reviewId)reviewIds.add(reviewId);
    const iterationId=doc.record.value.iteration?.id;
    if(iterationId&&iterationIds.has(iterationId))throw Error('Duplicate iteration ID in observation history');
    if(iterationId)iterationIds.add(iterationId);
    records.push(doc.record.value);
  }
  records.sort((a,b)=>Date.parse(b.observed_at)-Date.parse(a.observed_at));
  const value=records[0]??null;
  return {status:!value?'unobserved':value.candidate_revision===null?'unbound':value.candidate_revision===task.delivery?.revision?'candidate-matched':'stale',value,records,pins:[...pins.values()]};
}

function preDeliverySummary(observed) {
  const events=(observed.records??[]).filter(value=>value.pre_delivery_review).map(value=>({
    ...value.pre_delivery_review,actor:value.actor,candidate_revision:value.candidate_revision,
    task_version:value.task_version,observed_at:value.observed_at,source:value.source}));
  const recorded=events.length>0;
  const findings=events.reduce((sum,event)=>sum+BigInt(event.findings_count),0n);
  return {status:observed.status==='unavailable'?'unavailable':recorded?'recorded':'unobserved',
    metric_scope:'pre-delivery-source-review',coverage:'recorded-only',independence:'not-asserted',
    recorded_count:recorded?events.length:null,failures_count:recorded?events.filter(event=>event.judgment==='fail').length:null,
    findings_count:recorded&&findings<=BigInt(Number.MAX_SAFE_INTEGER)?Number(findings):null,events};
}

const REASON_ACTIONS=new Set(['release','handoff','review','rework','close','cancel']);
const REQUEST_NAME=/^(?:request|release|handoff|review|rework|close|cancel)(?:-[A-Za-z0-9][A-Za-z0-9._-]{0,95})?\.json$/;
const REQUEST_FILE_LIMIT=64*1024,REQUEST_TOTAL_LIMIT=512*1024;
// Read only bounded operation-request candidates in this task's own artifact
// directory. Keep decoding separate from the exact parsed-request digest.
async function readReasonRequest(target,ref,limit) {
  const name=path.join(target,ref);
  observeSource(target,ref);
  const file=await fs.open(name,constants.O_RDONLY|constants.O_NOFOLLOW|constants.O_NONBLOCK);
  let length=0;
  try {
    const before=await file.stat();
    if(!before.isFile()||before.size>limit)return {document:null,bytes:0};
    const buffer=Buffer.alloc(limit+1);
    while(length<buffer.length) {
      const {bytesRead}=await file.read(buffer,length,buffer.length-length,null);
      if(!bytesRead)break;
      length+=bytesRead;
    }
    const after=await file.stat(),entry=await fs.lstat(name);
    if(length>limit||length!==before.size||before.size!==after.size||before.mtimeMs!==after.mtimeMs||before.ctimeMs!==after.ctimeMs||
      before.dev!==entry.dev||before.ino!==entry.ino||entry.isSymbolicLink()||await fs.realpath(name)!==name)return {document:null,bytes:length};
    try {return {document:JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(buffer.subarray(0,length))),bytes:length};}
    catch {return {document:null,bytes:length};}
  } catch {return {document:null,bytes:length};
  } finally {observeFileRead(length);await file.close();}
}
async function recordedReasons(target,task) {
  const missing=new Map(task.history.filter(e=>REASON_ACTIONS.has(e.action)&&
    (!bounded(e.summary,8000)||e.action==='review'&&!['pass','fail'].includes(e.judgment))).map(e=>[e.operation_id,e]));
  const recovered=new Map();
  if(!missing.size)return recovered;
  const root=await fs.realpath(target),ref=`.ai-org/artifacts/${task.id}`;
  // Watching the directory also invalidates summaries when a missing request
  // is restored or a previously nonmatching request is replaced.
  observeSource(root,ref);
  try {
    const directory=await fs.opendir(await safeDirectory(root,ref)),names=[];
    let entries=0;
    for await(const entry of directory) {
      if(++entries>128)return recovered;
      if(entry.isFile()&&REQUEST_NAME.test(entry.name))names.push(entry.name);
    }
    if(names.length>64)return recovered;
    let remaining=REQUEST_TOTAL_LIMIT;
    for(const name of names.sort()) {
      if(remaining<=0||recovered.size===missing.size)break;
      let input;
      try {input=await readReasonRequest(root,`${ref}/${name}`,Math.min(REQUEST_FILE_LIMIT,remaining));}
      catch {continue;}
      remaining-=input.bytes;
      const request=input.document;
      if(!request||typeof request!=='object'||Array.isArray(request))continue;
      const event=missing.get(request.operation_id);
      if(!event||executionDigest({action:event.action,request})!==event.request_sha256)continue;
      recovered.set(event.operation_id,{reason:bounded(request.summary,8000)?request.summary:null,
        outcome:event.action==='review'&&['pass','fail'].includes(request.judgment)?request.judgment:null});
    }
  } catch {/* Unavailable historical requests never invalidate canonical state. */}
  return recovered;
}
async function taskTimeline(target,task) {
  const recovered=await recordedReasons(target,task);
  return task.history.map(event=>{
    const recorded=bounded(event.summary,8000),request=recovered.get(event.operation_id);
    return {action:event.action,at:event.at,state:event.state,revision:event.revision,
      actor:bounded(event.actor?.agent_id,96)&&bounded(event.actor?.principal_id,96)?
        {agent_id:event.actor.agent_id,principal_id:event.actor.principal_id}:null,
      reason:recorded?event.summary:request?.reason??null,
      outcome:event.action==='review'?(['pass','fail'].includes(event.judgment)?event.judgment:request?.outcome??null):null,
      reason_source:recorded?'event':request?.reason?'request':'unknown'};
  });
}
export async function readTaskSummary(target,id,{now=new Date()}={}) {
  const task=await readNativeTask(target,id);
  // Missing candidate history, as in a shallow clone, never hides the canonical record.
  const candidateHead=await taskCandidateHead(target,task,{observe:true});
  const terminal=['done','cancelled'].includes(task.state);
  // A terminal task's candidate commit can be absent, as in a shallow clone. Its
  // committed evidence is then unreadable history: neither verified nor a reason
  // to reopen the record.
  const unreadableHistory=async revision=>{
    if(!terminal||!revision)return false;
    try{await readNativeGit(target,['rev-parse','--verify','--quiet',`${revision}^{commit}`]);return false;}catch{return true;}
  };
  let attemptEvidenceChanged=false;
  // Older attempts may retain evidence hashes. Observe them without adding pins
  // to path-only records or changing the current lifecycle's evidence rules.
  for(const attempt of task.attempts.filter(a=>a.kind==='rejected'))for(const stage of ['delivery','review'])for(const entry of attempt[stage]?.evidence??[]) {
    if(typeof entry.sha256!=='string')continue;
    // Unreadable history is not a changed file.
    if(entry.source==='candidate'&&await unreadableHistory(attempt.delivery?.revision))continue;
    try {
      const revision=attempt.delivery?.revision;
      const current=entry.source==='candidate' ? revision&&sha256(await readNativeGit(target,['cat-file','blob',`${revision}:${entry.path}`],{encoding:'buffer'})) :
        (await readTaskFile(target,entry.path)).digest;
      if(current!==entry.sha256)attemptEvidenceChanged=true;
    }
    catch {attemptEvidenceChanged=true;}
  }
  const project=await readTaskProject(target),policyCurrent=executionDigest(project.policy)===task.policy_sha256;
  const authorityExpired=task.contract.authorization.expires_at!==null&&Date.parse(task.contract.authorization.expires_at)<=now.getTime();
  const activeAuthorityExpired=authorityExpired&&!terminal;
  const rejected=task.attempts.filter(a=>a.kind==='rejected').length;
  let observed;
  try{observed=await observation(target,task);}catch{observed={status:'unavailable',value:null};}
  const last=task.history.at(-1),runStates={intake:'ready',build:'working',test:'review',release_gate:'acceptance',done:'done',cancelled:'cancelled'};
  let next={intake:'Claim this approved task to begin.',build:'Inspect the recorded run and continue within the active claim.',test:'Review the delivered candidate with a distinct Agent.',release_gate:'Record acceptance and rollback for the reviewed candidate.',done:'Accepted locally. External merge or release is a separate observation.',cancelled:'Task cancelled; preserve its evidence.'}[task.state];
  if(task.review?.judgment==='fail')next='Resolve the review findings and request same-scope rework.';
  if(observed.status==='unavailable')next='Inspect the observation record and its referenced evidence.';
  const evidenceStatus=[];
  // Evidence is a recorded path, committed in the candidate or kept under .ai-org/;
  // edits never invalidate it, only a missing path needs attention.
  const deliveredHistoryUnavailable=await unreadableHistory(task.delivery?.revision);
  for(const stage of ['delivery','review','closeout'])for(const entry of task[stage]?.evidence??[]){
    const status=entry.source==='candidate'&&deliveredHistoryUnavailable?'history-unavailable':await taskEvidenceStatus(target,task.delivery?.revision??null,entry);let current_digest=null;
    if(status==='present')try{current_digest=(await readTaskFile(target,entry.path)).digest;}catch{}
    evidenceStatus.push({stage,path:entry.path,source:entry.source??'workspace',status,current_digest});
  }
  if(evidenceStatus.some(p=>p.status==='unavailable'))next='Recover the exact recorded evidence before continuing this task.';
  if(task.state==='test'&&task.delivery?.unresolved?.length)next='Review the delivered candidate and decide on its listed unresolved issues.';
  if(!policyCurrent)next='Inspect the project policy change and re-establish task authority before continuing.';
  if(activeAuthorityExpired)next='Task approval has expired. Obtain renewed approval through a new task before continuing.';
  const attentionReasons=[];
  if(!['done','cancelled'].includes(task.state)&&candidateHead.later_in_scope_paths.length)attentionReasons.push('head-moved-past-candidate');
  if(!['done','cancelled'].includes(task.state)&&candidateHead.history_status==='unavailable')attentionReasons.push('candidate-history-unavailable');
  if(attemptEvidenceChanged)attentionReasons.push('attempt-evidence-changed');
  if(activeAuthorityExpired)attentionReasons.push('approval-expired');
  if(!policyCurrent)attentionReasons.push('policy-changed');
  if(evidenceStatus.some(p=>p.status==='unavailable'))attentionReasons.push('evidence-unavailable');
  if(task.delivery?.unresolved?.length)attentionReasons.push('unresolved-at-delivery');
  if(observed.status==='unavailable')attentionReasons.push('observation-unavailable');
  if(task.review?.judgment==='fail')attentionReasons.push('review-failed');
  else if(task.state==='test')attentionReasons.push('awaiting-review');
  if(task.state==='release_gate')attentionReasons.push('awaiting-acceptance');
  const lifecycle=projectTaskTiming(task,{now});
  if(lifecycle.coverage!=='complete-history')attentionReasons.push('timing-unavailable');
  return {schema_version:'workkeel.task-summary/v1',authority:'observation-only',mutation_status:'no-write',
    task_id:id,title:task.contract.goal,goal:task.contract.goal,scope:task.contract.scope,
    execution_scope:{read_paths:task.contract.environment.read_paths,write_paths:task.contract.environment.write_paths,tools:task.contract.environment.tools,network:task.contract.environment.network},task_state:task.state,version:task.version,
    display_state:runStates[task.state],needs_attention:attentionReasons.length>0,
    next_action:next,attention_reasons:attentionReasons,lifecycle,updated_at:last.at,created_at:task.history[0].at,
    actor:task.claim?.actor??task.contract.actor,acceptance_criteria:task.contract.acceptance.criteria,
    candidate_revision:task.delivery?.revision??null,candidate_head:candidateHead,delivery:task.delivery,review:task.review,closeout:task.closeout,
    evidence:evidenceStatus,observation:{status:observed.status,value:observed.value},
    quality:{rework_count:rejected,review_judgment:task.review?.judgment??null,
      first_review_pass:rejected>0?false:task.review?task.review.judgment==='pass':null,
      formal_rework_count:rejected,formal_first_review_pass:rejected>0?false:task.review?task.review.judgment==='pass':null,
      metric_scope:'formal-task-review',pre_delivery_review:preDeliverySummary(observed),delivery_progress:summarizeIterations(observed,task.delivery?.revision??null),
      approval_status:authorityExpired?'expired':'current',
      locally_accepted:task.state==='done',evidence_current:policyCurrent&&evidenceStatus.every(p=>!['unavailable','history-unavailable'].includes(p.status)),policy_current:policyCurrent,
      lifecycle_elapsed_ms:['done','cancelled'].includes(task.state)?lifecycle.elapsed_ms:null},
    timeline:await taskTimeline(target,task),
    limitations:['Recorded task state is not process liveness.','Attribution is not provider authentication.','Check and PR observations never satisfy acceptance gates.']};
}
