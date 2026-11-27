// @ts-check
import { createHash } from "node:crypto";
import { TEMPLATE_VERSION } from "./workkeel-version.mjs";
import { readTaskContractInput } from "./task-contract.mjs";
import { initializeTaskProject, existsEntry, readProjectCompatibility, readTaskProject, defaultPolicy, updateProjectPolicy, upgradeTaskProject } from "./workkeel-project.mjs";
import { assertMutationCompatible, cliCompatibility, drainCompatibilityWarnings, warnIncompatibleCli } from "./workkeel-compat.mjs";
import { parseCommandLine, resolveActor, runLifecycleFromFlags, runCreateFromFlags } from "./workkeel-cli-flags.mjs";
import { createNativeTask, mutateNativeTask, readNativeTask, listTaskItems, diagnoseTaskProject } from "./workkeel-tasks.mjs";
import { planTaskRuntime } from "./workkeel-runtime.mjs";
import { previewInstructions, applyInstructions, readStartGuide } from "./workkeel-onboarding.mjs";

const HELP = `Workkeel — repository-native task coordination for coding agents

workkeel start [target]                     read-only next-step guidance
workkeel init [target] [--builder family] [--reviewer family]  defaults: claude builder, codex reviewer
workkeel task new [target] --goal text --acceptance text [--write path]
workkeel task claim|handoff|review|rework|close|cancel [target] --id task-id --actor id [--summary text] [--evidence path] [--judgment pass|fail] [--rollback text]
workkeel status [target] [--stale-after hours] | doctor [target]
workkeel upgrade [target] [--actor id]      move the project pin to this CLI
workkeel help advanced                      request-file forms and optional subsystems

Commands print JSON. A different Agent reviews; an approving Principal closes.
See docs/getting-started/workkeel.md.
`;
const ADVANCED_HELP = `Workkeel — repository-native task coordination for coding agents

Core lifecycle, every form:
workkeel start [target] [--request brief.json]
workkeel init [target] [--principal id] [--builder family] [--reviewer family] | [--policy repository-policy.json]  defaults: claude builder, codex reviewer
workkeel policy show [target] | policy update [target] --policy repository-policy.json [--actor id]
workkeel status [target] [--stale-after hours] | doctor [target]
workkeel upgrade [target] [--actor id]
workkeel task new [target] --goal text --acceptance text [--acceptance text] [--write path] [--read path] [--risk tier] [--approval path] [--skill path] [--id id] [--actor id]
workkeel task create [target] --source contract.json --request request.json
workkeel task show [target] --id task-id
workkeel task claim|release|handoff|review|rework|close|cancel [target] --id task-id [--actor id] [--summary text] [--evidence path] [--judgment pass|fail] [--revision sha] [--rollback text] [--expect version]
workkeel task claim [target] --id task-id --base sha --pre-claim   (adopt earlier commits made for this task; see docs)
workkeel task <operation> [target] --id task-id --request request.json   (integration form)
workkeel task observe [target] --id task-id --request observation.json   (writes an observation record; task state unchanged)
workkeel intake preview [target] --request brief.json
workkeel intake apply [target] --request brief.json --fingerprint sha256
workkeel instructions preview|apply [target] [--fingerprint sha256]

Read-only checks and reports:
workkeel task assess [target] --id task-id [--request assessment.json]
workkeel task evidence-check [target] --id task-id --request completion-evidence.json
workkeel task metrics|summary [target] --id task-id
workkeel stats [target]                     review scores and rework by risk tier
workkeel stats [target] --report --cutoff ISO --timezone IANA [--previous sha256] [--strict] [--json]
                                            one-pass improvement suggestions (Markdown)
workkeel stats --report --project path [--project path] [--projects-file list] --cutoff ISO --timezone IANA [--previous sha256] [--strict] [--json]
                                            one merged report over several projects
workkeel runtime plan [target] --id task-id
workkeel context prepare [target] --id task-id --request material-request.json
workkeel skills audit [target] --request skill-use.json

Optional subsystems. The core lifecycle never needs them; each one is off until used:
workkeel dispatch prepare|plan|bind [target] --request dispatch-request.json
workkeel dispatch show [target] --id execution-id
workkeel usage bind|report|activity|close [target] --request usage-request.json
workkeel usage collect [target] --id binding-id
workkeel model-policy show [target] --id policy-id
workkeel model-policy draft|approve|preview [target] --request policy-request.json
workkeel learning list [target]
workkeel learning capture|review|use|search|impact [target] --request learning-request.json
workkeel skill-lifecycle list [target]
workkeel skill-lifecycle candidate|evaluate|review|approve|policy|activate|suspend|rollback|revalidate|use|retrospective [target] --request request.json
workkeel goal list [target]
workkeel goal show|tick|serve [target] --id goal-id
workkeel goal create|pause|resume|cancel|recover|extend-admission|dispose-proposal [target] --request request.json
workkeel autonomy show [target]
workkeel autonomy policy|pause|resume|event [target] --request request.json
workkeel autonomy tick|serve [target]
workkeel retention inventory|preview|archive|verify|usage [target] --request request.json

All task commands return JSON. Lifecycle mutation requests contain operation_id,
expected_version and actor.
A CLI with the pinned major version and not older than the pin is compatible.
Otherwise reads warn on stderr and mutations stop until workkeel upgrade.
See docs/getting-started/workkeel.md and docs/README.md for the optional subsystems.
Native host execution is the default. Runtime plans do not launch models or grant
permissions. Workkeel 2.0.0 removed monitor, workspace, workflow and headroom.
`;
// Commands removed in 2.0.0. Each one stops before it reads or writes project state.
const REMOVED_COMMANDS = {
  monitor: "Read task state with `workkeel status` and `workkeel task show|summary|metrics`.",
  workspace: "Run `workkeel status` in each project. Workkeel does not read or change existing workspace state directories.",
  workflow: "Run each step in your agent host and record it with the task lifecycle (`workkeel task claim|handoff|review|close`). Workkeel does not read or change existing workflow records.",
  headroom: "Read tool output directly. Workkeel no longer compresses tool output. Execution policies do not need the `headroom` key; an old `headroom` key with mode `off` or `lossless` is still accepted and has no effect."
};
function removedCommand(command) {
  console.error(JSON.stringify({ schema_version: "workkeel.operation-error/v1", code: "command-removed",
    message: `The \`workkeel ${command}\` command was removed in Workkeel 2.0.0.`, mutation_status: "no-write", next_action: REMOVED_COMMANDS[command] }));
  return 1;
}
function required(options, key) { if (!options[key]) throw new Error(`Missing ${key}`); return options[key]; }
function allow(options, keys) { if (Object.keys(options).some(k => !keys.includes(k))) throw new Error("Option is not supported by this command"); }
// Commands that never write project state. Everything else counts as a mutation.
const READ_ONLY = {
  start: null, status: null, doctor: null, stats: null, policy: ["show"], runtime: ["plan"], context: ["prepare"], skills: ["audit"],
  task: ["show", "assess", "evidence-check", "metrics", "summary"], dispatch: ["show", "plan"], intake: ["preview"],
  "model-policy": ["show", "preview"], learning: ["list", "search", "impact"], "skill-lifecycle": ["list"], autonomy: ["show"], goal: ["list", "show"],
  instructions: ["preview"], retention: ["inventory", "preview", "verify", "usage"]
};
const readOnly = (command, action) => Object.hasOwn(READ_ONLY, command) && (READ_ONLY[command] === null || READ_ONLY[command].includes(action));
/** Reads warn when this CLI is incompatible with the pin; mutations stop. */
async function checkCompatibility(target, command, action) {
  if (readOnly(command, action)) {
    const compatibility = await readProjectCompatibility(target);
    if (compatibility) warnIncompatibleCli(compatibility);
  } else assertMutationCompatible(cliCompatibility((await readTaskProject(target)).cli.version));
}

/** Weekly report over one project or several; --strict exits 3 on any read failure. */
async function statsReport(target, options, json, { targetGiven, multiSource = false }) {
  allow(options, ["--report", "--days", "--previous", "--cutoff", "--timezone", "--project", "--projects-file", "--strict"]);
  const stats = await import("./workkeel-stats-report.mjs");
  const days = options["--days"] === undefined ? undefined : Number(options["--days"]);
  if (!options["--cutoff"] || !options["--timezone"]) throw Error("Weekly report requires --cutoff and --timezone");
  const settings = { days, cutoff: options["--cutoff"], timezone: options["--timezone"], previous: options["--previous"] ?? null };
  let report;
  if (multiSource) {
    if (targetGiven) throw Error("Name every project with --project or --projects-file, not as a positional target");
    const roots = [...(options["--project"] ?? []), ...(options["--projects-file"] ? await stats.readSourceList(options["--projects-file"]) : [])];
    report = await stats.readMultiSourceStatsReport(roots, settings);
  } else report = await stats.readStatsReport(target, settings);
  // The report is printed in every case, so a scheduler can read why it failed.
  process.stdout.write(json ? JSON.stringify(report, null, 2) + "\n" : stats.formatStatsReport(report));
  return options["--strict"] && stats.strictFailure(report) ? 3 : 0;
}

export async function workkeelMain(args) {
  try { return await runCommand(args); }
  finally { printWarnings(); }
}
function printWarnings() {
  for (const warning of drainCompatibilityWarnings()) console.error(JSON.stringify({ schema_version: "workkeel.warning/v1", ...warning }));
}

/** Advisory only: an unlabeled rework summary is still recorded unchanged and the command still succeeds. */
async function warnUnlabeledRework(summary) {
  const { REWORK_CATEGORIES, reworkSummaryLabel } = await import("./workkeel-scoring.mjs");
  if (reworkSummaryLabel(summary)) return;
  const labels = REWORK_CATEGORIES.map(category => `[${category}]`);
  console.error(JSON.stringify({ schema_version: "workkeel.warning/v1", code: "rework-summary-unlabeled", accepted_labels: labels,
    message: `The rework summary does not start with an accepted category label. The rework was recorded unchanged. Accepted labels: ${labels.join(", ")}.`,
    next_action: "Start the next rework summary with one accepted label, for example: [code-error] Fix the off-by-one in the parser." }));
}

async function runCommand(args) {
  if (!args.length || ["help", "--help", "-h"].includes(args[0])) { console.log(args[1] === "advanced" ? ADVANCED_HELP : HELP); return 0; }
  if (["version", "--version"].includes(args[0])) { console.log(TEMPLATE_VERSION); return 0; }
  if (Object.hasOwn(REMOVED_COMMANDS, args[0])) return removedCommand(args[0]);
  const { command, action, target, targetGiven, options, json } = parseCommandLine(args);
  // A multi-source report names its projects with --project; each one reports its own format.
  const multiSource = command === "stats" && (options["--project"] || options["--projects-file"]);
  if (!multiSource && !["init", "upgrade"].includes(command) && await existsEntry(target, "workkeel.lock")) await checkCompatibility(target, command, action);
  let output;
  if (command === "start") {
    allow(options, ["--request"]);
    output = await readStartGuide(target, { requestRef: options["--request"] ?? null });
  } else if (command === "init") {
    // Without --policy, model families default to claude for builder and codex for reviewer.
    if (options["--policy"]) { allow(options, ["--policy"]); output = await initializeTaskProject(target, (await readTaskContractInput(target, options["--policy"])).document); }
    else {
      allow(options, ["--principal", "--builder", "--reviewer"]);
      output = await initializeTaskProject(target, defaultPolicy(options["--principal"], { builder: options["--builder"], reviewer: options["--reviewer"] }));
    }
  } else if (multiSource && options["--report"]) {
    // Each --project is checked by the report itself, so the current directory needs no project.
    return statsReport(target, options, json, { targetGiven, multiSource });
  } else if (!await existsEntry(target, "workkeel.lock")) {
    throw new Error("Initialize the project with workkeel init before using task commands");
  } else if (command === "upgrade") {
    allow(options, ["--actor"]);
    output = await upgradeTaskProject(target, await resolveActor(target, await readTaskProject(target), options["--actor"]));
  } else if (command === "policy") {
    if (action === "show") { allow(options, []); output = (await readTaskProject(target)).policy; }
    else if (action === "update") {
      allow(options, ["--policy", "--actor"]);
      const project = await readTaskProject(target);
      output = await updateProjectPolicy(target, (await readTaskContractInput(target, required(options, "--policy"))).document, await resolveActor(target, project, options["--actor"]));
    } else throw new Error("Policy requires show or update");
  } else if (["status", "doctor"].includes(command)) {
    allow(options, command === 'status' ? ['--stale-after'] : []);
    output = command === "doctor" ? await diagnoseTaskProject(target) : {
      schema_version: "workkeel.status/v1", tasks: await listTaskItems(target, {
        staleAfter: options['--stale-after'] === undefined ? undefined : Number(options['--stale-after'])
      }), authority: "observation-only", mutation_status: "no-write"
    };
    if (options['--stale-after'] !== undefined) output.stale_tasks = output.tasks.filter(task => task.stale).map(task => task.id);
  } else if (command === "stats" && options["--report"]) {
    return statsReport(target, options, json, { targetGiven });
  } else if (command === "stats") {
    allow(options, []);
    const { readScoreStats } = await import("./workkeel-scoring.mjs");
    output = await readScoreStats(target);
  } else if(command==='retention') {
    allow(options,['--request']);const retention=await import('./workkeel-retention.mjs');const request=(await readTaskContractInput(target,required(options,'--request'))).document;
    if(action==='inventory')output=await retention.inventoryRetention(target,request);
    else if(action==='preview')output=await retention.previewRetention(target,request);
    else if(action==='archive')output=await retention.applyRetentionArchive(target,request);
    else if(action==='verify')output=await retention.verifyRetentionArchive(target,request);
    else if(action==='usage')output=retention.summarizeRetentionUsage(request.samples);
    else throw Error('Unknown retention action');
  } else if(command==='model-policy') {
    const policy=await import('./workkeel-model-policy.mjs');
    if(action==='show'){allow(options,['--id']);output=await policy.readModelPolicy(target,required(options,'--id'));}
    else {allow(options,['--request']);const request=(await readTaskContractInput(target,required(options,'--request'))).document;
      if(action==='draft')output=await policy.saveModelPolicyDraft(target,request);
      else if(action==='approve')output=await policy.approveModelPolicy(target,request);
      else if(action==='preview')output=policy.selectModelPolicy(request.policy,request.context);
      else throw Error('Unknown model policy action');}
  } else if(command==='skill-lifecycle') {
    const learning=await import('./workkeel-learning-lifecycle.mjs');
    if(action==='list'){allow(options,[]);output=await learning.listNativeSkillLifecycle(target);}
    else {allow(options,['--request']);output=await learning.mutateNativeSkillLifecycle(target,action,(await readTaskContractInput(target,required(options,'--request'))).document);}
  } else if(command==='goal') {
    const goals=await import('./workkeel-goals.mjs');
    if(action==='list'){allow(options,[]);output=await goals.listNativeGoals(target);}
    else if(['show','tick','serve'].includes(action)){
      allow(options,['--id']);const id=required(options,'--id');
      if(action==='show')output=await goals.readNativeGoal(target,id);
      else if(action==='tick')output=await goals.runNativeGoalStep(target,id);
      else {const controller=new AbortController(),onError=e=>console.error(JSON.stringify({error:e.message})),service=await goals.serveNativeGoal(target,id,{signal:controller.signal,onError});const stop=async()=>{try{controller.abort();await service.close();}catch(e){onError(e);}};process.once('SIGINT',stop);process.once('SIGTERM',stop);console.log(JSON.stringify({schema_version:'workkeel.goal-service/v1',goal_id:id,state:'listening',foreground:true,inference:'sealed-approved-operations-only'}));return 0;}
    }else{allow(options,['--request']);const request=(await readTaskContractInput(target,required(options,'--request'))).document;
      if(action==='create')output=await goals.createNativeGoal(target,request);
      else if(action==='extend-admission'){const {extendGoalAdmission}=await import('./workkeel-autonomy-admission.mjs');output=await extendGoalAdmission(target,request);}
      else if(action==='dispose-proposal'){const {disposeGoalProposal}=await import('./workkeel-autonomy-admission.mjs');output=await disposeGoalProposal(target,request);}
      else {const {goal_id,...control}=request;output=await goals.controlNativeGoal(target,goal_id,action,control);}}
  } else if(command==='autonomy') {
    const autonomy=await import('./workkeel-autonomy.mjs');
    if(action==='show'){allow(options,[]);output=await autonomy.readAutonomy(target);}
    else if(['tick','serve'].includes(action)){
      allow(options,[]);
      if(action==='tick')output=await autonomy.runAutonomyStep(target);
      else {const controller=new AbortController();const service=await autonomy.serveAutonomy(target,{signal:controller.signal,onError:e=>console.error(JSON.stringify({error:e.message}))});const stop=()=>{controller.abort();service.close();};process.once('SIGINT',stop);process.once('SIGTERM',stop);console.log(JSON.stringify({schema_version:'workkeel.autonomy-service/v1',state:'listening',inference:'only-on-approved-work',foreground:true}));return 0;}
    } else {allow(options,['--request']);const request=(await readTaskContractInput(target,required(options,'--request'))).document;
      output=await autonomy.mutateAutonomy(target,action,request);}
  } else if (command === 'learning') {
    const learning=await import('./workkeel-learning.mjs');
    if(action==='list'){allow(options,[]);output=await learning.listNativeLearning(target);}
    else {
      const handler={capture:learning.captureNativeLearning,review:learning.reviewNativeLearning,use:learning.recordNativeLearningUse,search:learning.searchNativeLearning,impact:learning.nativeLearningImpact}[action];
      if(!handler)throw Error('Learning requires capture, review, use, list, search or impact');
      allow(options,['--request']);output=await handler(target,(await readTaskContractInput(target,required(options,'--request'))).document);
    }
  } else if (command === 'intake') {
    allow(options, action==='preview' ? ['--request'] : ['--request','--fingerprint']);
    const {previewTaskIntake,applyTaskIntake}=await import('./workkeel-intake.mjs');
    const brief=(await readTaskContractInput(target,required(options,'--request'))).document;
    if(action==='preview')output=await previewTaskIntake(target,brief);
    else if(action==='apply')output=await applyTaskIntake(target,brief,required(options,'--fingerprint'));
    else throw Error('Intake requires preview or apply');
  } else if (command === 'dispatch') {
    const {prepareDispatchTicket,readDispatchTicket,planDispatch,bindDispatchTicket}=await import('./workkeel-dispatch.mjs');
    if(action==='show'){
      allow(options,['--id']);output=await readDispatchTicket(target,required(options,'--id'));
    }else{
      allow(options,['--request']);const request=(await readTaskContractInput(target,required(options,'--request'))).document;
      if(action==='prepare')output=await prepareDispatchTicket(target,request);
      else if(action==='plan')output=planDispatch(request.policy,request.plan);
      else if(action==='bind')output=await bindDispatchTicket(target,request);
      else throw Error('Dispatch requires prepare, plan, bind or show');
    }
  } else if (command === 'usage') {
    const {bindHostUsage,reportHostUsage,reportHostActivity,collectHostUsage,closeHostUsage}=await import('./workkeel-host-usage.mjs');
    if(action==='collect'){
      allow(options,['--id']);output=await collectHostUsage(target,required(options,'--id'));
    }else{
      const handler={bind:bindHostUsage,report:reportHostUsage,activity:reportHostActivity,close:closeHostUsage}[action];
      if(typeof handler!=='function')throw Error('Usage requires bind, report, activity, collect or close');
      allow(options,['--request']);output=await handler(target,(await readTaskContractInput(target,required(options,'--request'))).document);
    }
  } else if (command === "task") {
    if (action === 'evidence-check') {
      allow(options, ['--id', '--request']);
      const {checkCompletionEvidence}=await import('./workkeel-completion-evidence.mjs');
      output=await checkCompletionEvidence(target,required(options,'--id'),(await readTaskContractInput(target,required(options,'--request'))).document);
    } else if (action === 'assess') {
      allow(options, ['--id', '--request']);
      const { assessNativeTask } = await import('./workkeel-review-assessment.mjs');
      output = await assessNativeTask(target, required(options, '--id'), options['--request']
        ? (await readTaskContractInput(target, options['--request'])).document : {});
    } else if(action==='summary'||action==='observe'){
      allow(options,action==='summary'?['--id']:['--id','--request']);
      const {readTaskSummary,recordTaskObservation}=await import('./workkeel-task-summary.mjs');
      output=action==='summary'?await readTaskSummary(target,required(options,'--id')):
        await recordTaskObservation(target,required(options,'--id'),(await readTaskContractInput(target,required(options,'--request'))).document);
    } else if (action === "metrics") {
      allow(options, ["--id"]);
      const { readTaskMeasurements } = await import("./workkeel-measurements.mjs");
      output = await readTaskMeasurements(target, required(options, "--id"));
    } else if (action === "show") { allow(options, ["--id"]); output = await readNativeTask(target, required(options, "--id")); }
    else if (action === "new" || action === "create" && !options["--source"]) {
      allow(options, ["--goal", "--acceptance", "--write", "--read", "--include", "--exclude", "--risk", "--id", "--actor", "--approval", "--skill"]);
      output = await runCreateFromFlags(target, options);
    } else if (options["--request"]) {
      // Integration form: an exact request document, unchanged.
      allow(options, action === "create" ? ["--source", "--request"] : ["--id", "--request"]);
      const request = (await readTaskContractInput(target, required(options, "--request"))).document;
      output = action === "create" ? await createNativeTask(target, (await readTaskContractInput(target, required(options, "--source"))).document, request) :
        await mutateNativeTask(target, required(options, "--id"), action, request);
    } else if (action === "create") {
      allow(options, ["--source", "--actor"]);
      const project = await readTaskProject(target), draft = (await readTaskContractInput(target, options["--source"])).document;
      output = await createNativeTask(target, draft, { operation_id: `cli-create-${createHash("sha256").update(JSON.stringify(draft ?? null)).digest("hex").slice(0, 24)}`, expected_version: 0, actor: await resolveActor(target, project, options["--actor"]) });
    } else {
      allow(options, ["--id", "--actor", "--revision", "--base", "--claim", "--summary", "--evidence", "--judgment", "--rollback", "--unresolved", "--mode", "--expect", "--attempt", "--pre-claim"]);
      const id = required(options, "--id");
      output = await runLifecycleFromFlags(target, id, action, options);
      if (action === "rework") await warnUnlabeledRework(options["--summary"]);
    }
  } else if (command === "context" && action === "prepare") {
    allow(options, ["--id", "--request"]);
    const { prepareTaskMaterial } = await import("./workkeel-material.mjs");
    const item = await readNativeTask(target, required(options, "--id"));
    output = await prepareTaskMaterial(target, item.contract, (await readTaskContractInput(target, required(options, "--request"))).document);
  } else if (command === "runtime" && action === "plan") {
    allow(options, ["--id"]);
    const item = await readNativeTask(target, required(options, "--id"));
    output = planTaskRuntime(item.contract);
  } else if (command === "skills" && action === "audit") {
    allow(options, ["--request"]);
    const { auditSkillUse } = await import("./workkeel-skill-audit.mjs");
    output = await auditSkillUse(target, (await readTaskContractInput(target, required(options, "--request"))).document);
  } else if (command === "instructions") {
    allow(options, action === "preview" ? [] : ["--fingerprint"]);
    if (action === "preview") output = await previewInstructions(target);
    else if (action === "apply") output = await applyInstructions(target, required(options, "--fingerprint"));
    else throw new Error("Instructions requires preview or apply");
  } else throw new Error("Unsupported Workkeel command");
  console.log(JSON.stringify(output, null, 2));
  return output.valid === false || output.coverage_consistent === false ? 1 : 0;
}
