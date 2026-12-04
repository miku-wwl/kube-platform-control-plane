import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdir, readFile, rename, writeFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { join, resolve } from 'node:path'
import { createInterface } from 'node:readline'
import { setTimeout as delay } from 'node:timers/promises'

const require = createRequire(resolve('web/package.json'))
const { chromium } = require('playwright')
const {
  PRODUCT_MGT: management, PRODUCT_TARGET: target, PRODUCT_NS: namespace,
  PRODUCT_EMULATOR: emulator, PRODUCT_EVIDENCE: out, PRODUCT_ARTIFACTS: artifacts,
  PRODUCT_STATE: stateBucket, PRODUCT_IMAGES: imageFile, PRODUCT_FAULTS: faults,
  PRODUCT_RELAY_EVENTS: relayEvents,
  GITHUB_SHA: commit, GITHUB_RUN_ID: runID,
} = process.env
assert(process.env.RUNNER_ENVIRONMENT === 'github-hosted')
assert.equal(namespace, 'kpcp-' + runID)
assert.equal(management, 'k3d-kpcp-product-management')
assert.equal(target, 'k3d-kpcp-product-target')
assert.equal(emulator, 'kpcp-product-emulator')
const port = 18090
const origin = 'http://127.0.0.1:' + port
const primary = 'release-lab'
const recovery = 'release-recovery'
const bindingKeys = ['planRunUID','planDigest','executionContextDigest','effectivePlanInputDigest','planReportRef','planReportDigest']
const receipt = {
  commit, runID, namespace, passed: [], screenshots: [], environments: {}, imageIdentities: {},
  boundary: {
    kubernetesUnavailableStatus: Number(process.env.PRODUCT_KUBERNETES_NEGATIVE),
    wrongTarget: process.env.PRODUCT_TARGET_NEGATIVE,
  },
}
const images = JSON.parse(await readFile(imageFile, 'utf8'))
const product = JSON.parse(await readFile('config/product.lock.json', 'utf8'))
const backend = JSON.parse(await readFile('config/images.lock.json', 'utf8'))
const halter = JSON.parse(await readFile('config/halter/release.json', 'utf8'))
const staged = join(out, 'screenshots')
await mkdir(staged, { recursive: true })

function kubectl(context, ...args) {
  return execFileSync('kubectl', ['--context', context, '--request-timeout=10s', ...args], { encoding: 'utf8' })
}
function get(context, ...args) {
  return JSON.parse(kubectl(context, 'get', ...args, '-o', 'json'))
}
function scoped(kind) {
  return get(management, '-n', namespace, kind).items
}
function kubeEnv(name) {
  return scoped('platformenvironments').find(env => env.metadata.name === name)
}
function stackOf(env) {
  return scoped('infrastacks').find(stack => stack.spec.ownerEnvironmentUID === env.metadata.uid)
}
function hasCondition(obj, type, status, reason) {
  return obj?.status?.conditions?.some(row => row.type === type && row.status === status &&
    (!reason || row.reason === reason) && row.observedGeneration === obj.metadata.generation)
}
async function eventually(label, check, { seconds = 260, interval = 2000 } = {}) {
  const end = Date.now() + seconds * 1000
  while (Date.now() < end) {
    const value = await check()
    if (value) return value
    await delay(interval)
  }
  throw new Error('Timed out waiting for ' + label)
}
// Watch events retain terminal identity even when normal finalization garbage
// collects the owned Runs and Pods before the next direct API read.
const watchers = []
function watchOwned(kind) {
  const source = spawn('kubectl', ['--context',management,'-n',namespace,'get',kind,
    '--watch','--output-watch-events','-o','json'], {stdio:['ignore','pipe','inherit']})
  const json = spawn('jq', ['--unbuffered','-c','.'], {stdio:['pipe','pipe','inherit']})
  source.stdout.pipe(json.stdin)
  const snapshots = new Map()
  const lines = createInterface({input:json.stdout})
  lines.on('line', line => {
    const event = JSON.parse(line)
    const record = event.object
    if (record?.metadata?.uid && record.metadata.namespace === namespace) {
      snapshots.set(record.metadata.uid,record)
    }
  })
  const watch = {
    snapshots,
    check() {
      assert(source.exitCode === null && json.exitCode === null, 'Kubernetes watch stopped for ' + kind)
    },
    close() {
      lines.close()
      source.stdout.unpipe(json.stdin)
      source.kill()
      json.kill()
    },
  }
  watchers.push(watch)
  return watch
}
let watchedRuns
let watchedPods
async function api(path, options) {
  return fetch(origin + path, { signal: AbortSignal.timeout(20000), ...options })
}
const button = (page, name) => page.getByRole('button', { name, exact: true })
const heading = (page, name) => page.getByRole('heading', { name, exact: true })
const detailPath = name => '/environments/' + namespace + '/' + name
const environmentAPI = name => '/api/environments/' + namespace + '/' + name
const runAPI = plan => '/api/terraform-runs/' + namespace + '/' + plan.metadata.name

let stage = 'startup'
function pass(name) { receipt.passed.push(name); console.log('PASS ' + name) }
async function shot(page, file) {
  await page.evaluate(() => document.fonts.ready)
  assert(await page.evaluate(() => document.documentElement.scrollWidth === innerWidth))
  await page.screenshot({ path: join(staged, file + '.png'), animations: 'disabled', caret: 'hide' })
  receipt.screenshots.push(file + '.png')
}
function bookImage(pod, name, reference, component = name) {
  const container = pod.spec.containers.find(item => item.name === name)
  const observed = pod.status.containerStatuses?.find(item => item.name === name)
  assert.equal(container?.image, reference)
  const expectedDigest = reference.split('@')[1]
  const candidate = images.find(item => item.manifests.some(manifest => manifest.endsWith('@' + expectedDigest)))
  assert(candidate, 'Missing independently pulled image identity for ' + name)
  const digests = [expectedDigest, candidate.config]
  if (reference === halter.operandImage) digests.push(halter.operandLinuxAMD64Image.split('@')[1])
  assert(digests.some(digest => observed?.imageID?.endsWith(digest)), 'Unexpected image ID for ' + name)
  receipt.imageIdentities[component] = { reference, imageID: observed.imageID, config: candidate.config, sourceRevision: candidate.revision }
}
function deploymentPod(ctx, ns, selector) {
  return get(ctx, '-n', ns, 'pods', '-l', selector).items.find(item =>
    item.status.phase === 'Running' && item.status.containerStatuses?.every(c => c.ready))
}
let forwarding
async function forward() {
  forwarding = spawn('kubectl', ['--context',management,'-n','platform-system','port-forward',
    '--address=127.0.0.1','service/kpcp-console',port+':8090'], { stdio: 'ignore' })
  await eventually('Console service port-forward and Kubernetes health', async () => {
    if (forwarding.exitCode !== null) throw new Error('Console port-forward stopped')
    try { return (await api('/readyz')).ok } catch { return false }
  }, {seconds:35, interval:500})
}
async function navigate(page, path, name) {
  const response = await page.goto(origin + path, {waitUntil: 'domcontentloaded'})
  assert(response?.ok(), 'Navigation returned ' + response?.status())
  await heading(page, name).first().waitFor()
}
async function create(page, name, className, enableValkey) {
  await navigate(page, '/environments/new', 'Environment Builder')
  await page.getByLabel('Environment name', {exact:true}).fill(name)
  await page.getByLabel('Namespace', {exact:true}).fill(namespace)
  const classSelect = page.getByRole('combobox', {name:'Environment class', exact:true})
  await classSelect.click()
  await page.getByRole('option', {name:new RegExp('^'+className+'\\b')}).click()
  await page.getByLabel('Node count', {exact:true}).fill('1')
  if (enableValkey) {
    await page.getByRole('switch', {name:'Enable Valkey'}).click()
    await page.getByLabel('Shards', {exact:true}).fill('3')
    await page.getByLabel('Replicas per shard', {exact:true}).fill('0')
    await shot(page, 'environment-builder')
  }
  const sent = page.waitForResponse(res => res.request().method()==='POST' && new URL(res.url()).pathname==='/api/environments')
  await button(page, 'Create environment').click()
  const response = await sent
  assert.equal(response.status(), 201)
  const created = await response.json()
  const env = await eventually('real PlatformEnvironment '+name, () => kubeEnv(name))
  assert.equal(env.metadata.uid, created.uid)
  assert.equal(env.metadata.generation, created.generation)
  assert.equal(env.spec.classRef.name, className)
  receipt.environments[name] = { uid: created.uid, firstGeneration: created.generation, operations: [] }
  return env
}
async function planFor(env, mode, afterGeneration = 0, original = undefined) {
  return eventually('saved '+mode+' Plan', () => {
    const stack = stackOf(env)
    if (!stack) return false
    const runs = scoped('terraformruns').filter(run => run.spec.operation === 'Plan' &&
      run.spec.stackRef.name === stack.metadata.name && run.spec.infraStackGeneration > afterGeneration &&
      (original ? run.spec.recovery?.runUID === original : !run.spec.recovery && run.spec.planMode === mode))
    const rejected = runs.find(run => ['Rejected','Failed'].includes(run.status?.executionOutcome))
    if (rejected) {
      const reason = rejected.status.conditions?.find(condition=>condition.type==='Ready')?.reason
      throw new Error(mode + ' Plan ended with ' + rejected.status.executionOutcome + ' (' + reason + ')')
    }
    return runs.find(run => stack.status?.latestPlanRunRef?.name === run.metadata.name &&
      run.status?.planRef && run.status?.planDigest && run.status?.planReportRef && run.status?.planReportDigest &&
      ['ChangesPresent','NoChange'].includes(run.status.executionOutcome))
  })
}
function planBinding(plan) {
  const result = { planRunUID: plan.metadata.uid }
  for (const key of bindingKeys.slice(1)) result[key] = plan.status[key] ?? plan.spec[key]
  assert(bindingKeys.every(key => typeof result[key]==='string' && result[key].length>0), 'Incomplete immutable Plan binding')
  return result
}
async function approve(page, env, plan, { negatives=false, capture=false } = {}) {
  const name = env.metadata.name
  const route = detailPath(name) + '/plan/' + plan.metadata.name
  const path = runAPI(plan) + '/approve'
  const exact = planBinding(plan)
  await eventually('active Run and Pod watches before approval', () => {
    watchedRuns.check()
    watchedPods.check()
    return watchedRuns.snapshots.has(plan.metadata.uid) &&
      [...watchedPods.snapshots.values()].some(pod=>pod.metadata.ownerReferences?.some(ref=>ref.uid===plan.status.jobUID))
  },{seconds:25,interval:300})
  await navigate(page, route, plan.metadata.name)
  const projection = await api(runAPI(plan) + '/plan').then(res => res.json())
  assert(projection.available && projection.graph)
  assert.equal(projection.graph.terraformRunUID,plan.metadata.uid)
  assert.equal(projection.graph.planDigest,exact.planDigest)
  if (capture) {
    await page.reload({waitUntil:'domcontentloaded'})
    await heading(page, plan.metadata.name).waitFor()
    await page.getByText('Plan topology',{exact:true}).first().waitFor()
    await shot(page, 'terraform-plan')
  }
  if (negatives) {
    const stale = { ...exact, planRunUID: '00000000-0000-4000-8000-000000000001' }
    const denied = await api(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(stale)})
    assert.equal(denied.status,409)
    assert(!scoped('changeapprovals').some(item => item.spec.planRunUID === plan.metadata.uid))
    receipt.staleAndDuplicatePlanSubmissions = { stale: denied.status }
  }
  await button(page, 'Review and approve').click()
  await page.getByRole('dialog').waitFor()
  if (capture) await shot(page, 'exact-approval')
  const sent = page.waitForResponse(res => res.request().method()==='POST' && new URL(res.url()).pathname===path)
  await button(page, 'Record approval').click()
  const response = await sent
  assert.deepEqual(response.request().postDataJSON(), exact)
  assert([200,201,202].includes(response.status()), 'Exact approval returned ' + response.status())
  const approval = await eventually('exact ChangeApproval', () => scoped('changeapprovals').find(item => item.spec.planRunUID === plan.metadata.uid))
  for (const key of bindingKeys) assert.equal(approval.spec[key],exact[key])
  if (negatives) {
    const duplicate = await api(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(exact)})
    assert([200,409].includes(duplicate.status))
    assert.equal(scoped('changeapprovals').filter(item => item.spec.planRunUID === plan.metadata.uid).length, 1)
    Object.assign(receipt.staleAndDuplicatePlanSubmissions, { duplicate: duplicate.status, canonicalApprovals: 1 })
  }
  const operation = { ...exact, approvalUID: approval.metadata.uid, mode: plan.spec.planMode, planRef: plan.status.planRef,
    workspace:plan.spec.workspace, providerLockfileDigest:plan.status.terraformLockfileDigest,
    stackGeneration:plan.spec.infraStackGeneration }
  receipt.environments[name].operations.push(operation)
  return operation
}
async function application(plan, expected) {
  const observed = await eventually('Runner terminal '+expected, () => {
    watchedRuns.check()
    const run = [...watchedRuns.snapshots.values()].find(item=>item.spec.operation==='Apply' && item.spec.planRunUID===plan.metadata.uid)
    const outcome = run?.status?.executionOutcome
    if (outcome === expected) return run
    if (['Rejected','Failed','Succeeded','Indeterminate'].includes(outcome)) {
      throw new Error('The watched Apply ended with ' + outcome + ' instead of ' + expected)
    }
    return false
  })
  const jobUID = observed.status.jobUID
  assert(jobUID, 'The Runner Job UID is required')
  const pod = await eventually('terminal Runner Pod for Job UID', () => {
    watchedPods.check()
    return [...watchedPods.snapshots.values()].find(p=>p.metadata.ownerReferences?.some(ref=>ref.uid===jobUID) &&
      p.status.containerStatuses?.some(item=>item.name==='terraform-runner' && item.state.terminated))
  },{seconds:45})
  bookImage(pod,'terraform-runner',backend.images.runner)
  assert.equal(observed.spec.planDigest,plan.status.planDigest)
  assert.equal(observed.spec.planRef,plan.status.planRef)
  assert.equal(observed.spec.workspace,plan.spec.workspace)
  assert.equal(observed.spec.source.type,'RetainedBundle')
  assert.equal(observed.spec.source.digest,plan.status.sourceBundleDigest)
  assert.equal(pod.spec.serviceAccountName,observed.spec.runnerServiceAccountName)
  const terminal = pod.status.containerStatuses.find(item=>item.name==='terraform-runner')?.state.terminated
  assert(Number.isInteger(terminal?.exitCode))
  const receipt = {runUID:observed.metadata.uid, jobUID, outcome:observed.status.executionOutcome,
    runnerIdentity:pod.spec.serviceAccountName, runnerExitCode:terminal.exitCode,
    sourceBundleDigest:observed.spec.source.digest, evidenceCaptured:observed.status.evidenceCaptured === true,
    terminalDigest:observed.status.terminalResultDigest, recoveryVerified:observed.status.recoveryVerified === true}
  if (expected === 'Succeeded') {
    const terminalObject = 's3://' + artifacts + '/runs/' + receipt.runUID + '/terminal-result.json'
    const data = execFileSync('docker',['exec',emulator,'awslocal','s3','cp',terminalObject,'-'])
    assert.equal('sha256:'+createHash('sha256').update(data).digest('hex'),receipt.terminalDigest)
    const stored = JSON.parse(data)
    assert.equal(stored.terraformRunUID,receipt.runUID)
    assert.equal(stored.jobUID,jobUID)
    assert.equal(stored.operation,'Apply')
    assert.equal(stored.executionOutcome,'Succeeded')
    assert.equal(stored.planDigest,plan.status.planDigest)
    assert.equal(stored.planRef,plan.status.planRef)
    assert.equal(stored.terraformExitCode,0)
    receipt.durableTerminalVerified = true
  }
  return receipt
}
function state(workspace) {
  assert.match(workspace,/^[a-z0-9-]+$/)
  const object = 's3://' + stateBucket + '/product/' + workspace + '/terraform.tfstate'
  const raw = execFileSync('docker', ['exec',emulator,'awslocal','s3','cp',object,'-'])
  const doc = JSON.parse(raw)
  assert(doc.lineage && Number.isInteger(doc.serial))
  return {lineage:doc.lineage, serial:doc.serial, digest:'sha256:'+createHash('sha256').update(raw).digest('hex')}
}
async function lockSample(workspace, baseline) {
  const key = '/' + stateBucket + '/product/' + workspace + '/terraform.tfstate.tflock'
  const content = (await readFile(relayEvents,'utf8')).split('\n')
  const records = content.filter(row => row.endsWith(' path=' + key) && /state-lock method=(PUT|DELETE) status=2[0-9]{2} /.test(row))
  if (baseline === undefined) return records.length
  const cycle = records.slice(baseline)
  const acquired = cycle.findIndex(row => row.includes('method=PUT') && row.includes('conditional=true'))
  assert(acquired >= 0 && cycle.slice(acquired+1).some(row => row.includes('method=DELETE')), 'Missing successful conditional backend lock cycle')
  return { nativeS3AcquireAndRelease:true, conditionalPut:true }
}
function verifyImmutablePlan(plan) {
  const key = plan.status.planRef
  assert.equal(key,'runs/'+plan.metadata.uid+'/plan.binary')
  const ref = 's3://' + artifacts + '/' + key
  const hash = () => 'sha256:' + createHash('sha256').update(execFileSync('docker',
    ['exec',emulator,'awslocal','s3','cp',ref,'-'])).digest('hex')
  assert.equal(hash(),plan.status.planDigest)
  try {
    execFileSync('docker',['exec',emulator,'sh','-ec',
      'file=$(mktemp); trap \'rm -f "$file"\' EXIT; printf fixture > "$file"; awslocal s3api put-object --bucket "$1" --key "$2" --body "$file" --if-none-match "*"',
      'fixture',artifacts,key], {encoding:'utf8',stdio:'pipe'})
    assert.fail('The immutable saved Plan accepted a conflicting write')
  } catch (error) {
    assert.match(error.stderr || '', /PreconditionFailed|412/)
  }
  assert.equal(hash(),plan.status.planDigest)
  return { conditionalOverwriteRejected:true, digestUnchanged:true }
}
function ownedBuckets(purpose) {
  const raw = execFileSync('docker', ['exec',emulator,'awslocal','s3api','list-buckets','--output','json'], {encoding:'utf8'})
  return (JSON.parse(raw).Buckets || []).filter(item => item.Name.startsWith(namespace+'-'+purpose)).map(item=>item.Name)
}
async function deleteFromConsole(page,name) {
  await navigate(page, detailPath(name), name)
  await button(page,'Delete').click()
  await page.getByLabel('Type '+name+' to confirm').fill(name)
  const removed = page.waitForResponse(res => res.request().method()==='DELETE' && new URL(res.url()).pathname===environmentAPI(name))
  await button(page,'Confirm deletion').click()
  const response = await removed
  assert.equal(response.status(),202)
  assert.deepEqual(response.request().postDataJSON(),{uid:receipt.environments[name].uid})
}
async function setFault(rule) {
  await writeFile(faults+'.next', JSON.stringify({runID:namespace,rules:rule ? [rule] : []}))
  await rename(faults+'.next',faults)
}

const browser = await chromium.launch({headless:true})
try {
  const context = await browser.newContext({viewport:{width:1440,height:900}, colorScheme:'light', reducedMotion:'reduce'})
  const unexpected = []
  await context.route('**/*', route => {
    if (new URL(route.request().url()).origin === origin) return route.continue()
    unexpected.push('external resource requested')
    return route.abort()
  })
  const page = await context.newPage()
  page.on('pageerror', error => unexpected.push(error.message))
  watchedRuns = watchOwned('terraformruns')
  watchedPods = watchOwned('pods')
  await forward()
  const ready = await api('/api/health').then(res => res.json())
  assert(ready.artifactPreview && ready.aiProvider==='deterministic')
  assert.equal((await api('/api/unknown')).status,404)
  assert.equal(receipt.boundary.kubernetesUnavailableStatus,503)
  assert.equal(receipt.boundary.wrongTarget,'RuntimeTargetRejected')
  const noJson = await api('/api/environments',{method:'POST',body:'{}'})
  assert.equal(noJson.status,415)
  receipt.boundary.nonJSON = noJson.status
  const otherOrigin = await api('/api/environments',{method:'POST',headers:{
    'Content-Type':'application/json','Origin':'http://127.0.0.1:18099','X-Forwarded-User':'operator',
  },body:'{}'})
  assert.equal(otherOrigin.status,403)
  receipt.boundary.foreignOrigin = otherOrigin.status
  const absent = await api('/api/environments',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({
    name:'invalid-class-fixture',namespace,classRef:'absent-fixture',nodeCount:1,
  })})
  assert([400,422].includes(absent.status))
  assert.equal(kubeEnv('invalid-class-fixture'),undefined)
  receipt.boundary.invalidClass = absent.status
  const consolePod = deploymentPod(management,'platform-system','app.kubernetes.io/name=kpcp-console')
  assert.equal(consolePod.spec.securityContext.runAsUser,65532)
  assert.equal(consolePod.spec.containers[0].securityContext.readOnlyRootFilesystem,true)
  bookImage(consolePod,'console',product.console.reference)
  bookImage(deploymentPod(management,'platform-system','app.kubernetes.io/name=platform-control-plane'),'manager',product.controller.reference,'controller')
  const op = get(target, '-n','valkey-cluster-operator-system','pods').items.find(p => p.status.phase==='Running' && p.spec.containers.some(c => c.image===backend.images.halter))
  bookImage(op,op.spec.containers.find(c => c.image===backend.images.halter).name,backend.images.halter,'halter')
  pass('Clean installation, digest-bound deployment, same-origin API, and negative requests')

  stage = 'create and apply'
  const env = await create(page,primary,'product-live',true)
  const plan = await planFor(env,'Reconcile')
  const pendingDetail = await api(environmentAPI(primary)).then(res=>res.json())
  assert(['Requested','Pending'].includes(pendingDetail.valkey.state))
  receipt.boundary.runtimeBeforeApply=pendingDetail.valkey.state
  await setFault({method:'GET',path:'^/'+artifacts+'/runs/'+plan.metadata.uid+'/plan-visualization\\.json$',action:'status',status:503})
  try {
    const unavailable = await api(runAPI(plan)+'/plan').then(res=>res.json())
    assert.equal(unavailable.available,false)
    assert.equal(ownedBuckets('live').length,0)
    receipt.boundary.failedArtifactRead=true
  } finally {
    await setFault(null)
  }
  const firstLocks = await lockSample(plan.spec.workspace)
  const immutable = verifyImmutablePlan(plan)
  const first = await approve(page,env,plan,{capture:true,negatives:true})
  first.immutable = immutable
  await page.reload({waitUntil:'domcontentloaded'})
  first.runner = await application(plan,'Succeeded')
  assert(first.runner.evidenceCaptured && first.runner.terminalDigest)
  assert.equal(scoped('terraformruns').filter(run=>run.spec.planRunUID===first.planRunUID && run.spec.operation==='Apply').length,1)
  first.state = state(first.workspace)
  first.nativeLock = await lockSample(first.workspace,firstLocks)
  assert.equal(ownedBuckets('live').length,2)
  pass('Environment browser creation, immutable plan, exact approval and actual apply')

  stage = 'Halter data plane'
  await eventually('current Environment readiness', () => {
    const live = kubeEnv(primary)
    if (hasCondition(live,'Ready','True','EnvironmentReady')) return live
    const set = scoped('resourcesets').find(item=>item.metadata.name===live?.status?.resourceSetRef?.name)
    const issue = set?.status?.conditions?.find(condition=>condition.type==='Ready' &&
      ['RuntimeTargetRejected','ApplicationStorageRejected','RuntimeObjectRejected'].includes(condition.reason))
    if (issue) throw new Error('Target reconciliation rejected: ' + issue.reason)
    return false
  })
  const cluster = await eventually('current-generation Halter KPCPReady', () => {
    const owned = get(target,'valkeyclusters.cache.halter.io','-A').items.find(item => item.metadata.namespace.startsWith('valkey-'+primary+'-'))
    return hasCondition(owned,'KPCPReady','True','Converged') && owned
  })
  const cacheNamespace = cluster.metadata.namespace
  const valkeys = get(target, '-n', cacheNamespace, 'pods').items.filter(p => p.spec.containers.some(c => c.image===halter.operandImage))
  assert.equal(valkeys.length,3)
  assert(get(target,'-n',cacheNamespace,'statefulsets').items.length >= 3)
  const valkey = valkeys[0].spec.containers.find(c => c.image===halter.operandImage)
  bookImage(valkeys[0],valkey.name,halter.operandImage)
  const storage = get(target,'-n',cacheNamespace,'pvc').items
  assert(storage.length >= 3 && storage.every(p=>p.status.phase==='Bound'))
  const pvcIDs = storage.map(p=>p.metadata.uid)
  const key = 'kpcp-product:'+runID
  const redis = (...args) => kubectl(target,'-n',cacheNamespace,'exec',valkeys[0].metadata.name,'-c',valkey.name,'--','valkey-cli','-c',...args).trim()
  assert.equal(redis('SET',key,'verified-product'),'OK')
  assert.equal(redis('GET',key),'verified-product')
  receipt.halter = { uid:cluster.metadata.uid,generation:cluster.metadata.generation, statefulPods:valkeys.length, pvcIDs, dataReadWrite:true }
  await navigate(page, detailPath(primary), primary)
  await shot(page, 'environment-detail')
  await page.getByRole('tab',{name:'Applications',exact:true}).click()
  await page.getByText('Halter Valkey',{exact:true}).first().waitFor()
  const halterAPI = await api(environmentAPI(primary)).then(res=>res.json())
  assert.equal(halterAPI.valkey.state,'Ready')
  await page.getByText('Ready',{exact:true}).first().waitFor()
  await shot(page, 'halter-runtime')
  pass('Separate target runtime, current Halter condition and Valkey read/write')

  stage = 'capacity update'
  const before = kubeEnv(primary)
  await page.getByRole('tab',{name:'Overview',exact:true}).click()
  const staleCapacity = await api(environmentAPI(primary),{method:'PUT',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({uid:before.metadata.uid,generation:before.metadata.generation+1,nodeCount:2})})
  assert.equal(staleCapacity.status,409)
  assert.equal(kubeEnv(primary).metadata.generation,before.metadata.generation)
  receipt.staleEnvironmentUpdateStatus = staleCapacity.status
  await button(page,'Update capacity').click()
  await page.getByLabel('Node count',{exact:true}).fill('2')
  const sent = page.waitForResponse(res=>res.request().method()==='PUT' && new URL(res.url()).pathname===environmentAPI(primary))
  await button(page,'Save capacity').click()
  const response = await sent
  assert.equal(response.status(),200)
  assert.deepEqual(response.request().postDataJSON(),{uid:before.metadata.uid,generation:before.metadata.generation,nodeCount:2})
  const advanced = await eventually('new Environment generation', () => {
    const current = kubeEnv(primary)
    return current?.metadata.generation>before.metadata.generation && current.spec.capacity.nodeCount===2 && current
  })
  assert.equal(advanced.metadata.uid,env.metadata.uid)
  const updatedPlan = await planFor(advanced,'Reconcile',first.stackGeneration)
  assert.notEqual(updatedPlan.status.planDigest,plan.status.planDigest)
  const update = await approve(page,advanced,updatedPlan)
  update.runner = await application(updatedPlan,'Succeeded')
  update.state = state(update.workspace)
  assert.equal(update.state.lineage,first.state.lineage)
  assert(update.state.serial>first.state.serial)
  assert.equal(ownedBuckets('live').length,3)
  assert.equal(scoped('terraformruns').filter(run=>run.spec.planRunUID===update.planRunUID && run.spec.operation==='Apply').length,1)
  await eventually('current readiness after capacity update', () => hasCondition(kubeEnv(primary),'Ready','True','EnvironmentReady'))
  assert.equal(get(target,'-n',cacheNamespace,'valkeyclusters.cache.halter.io').items[0].metadata.uid,cluster.metadata.uid)
  assert.equal(redis('GET',key),'verified-product')
  pass('Capacity generation, independently approved Apply, and continued state lineage')

  stage = 'deployment lifecycle and browser views'
  const consoleExit = new Promise(resolve => forwarding.once('exit',resolve))
  forwarding.kill()
  await consoleExit
  await assert.rejects(api('/api/health'))
  receipt.boundary.platformAPIUnavailable = true
  kubectl(management,'-n','platform-system','rollout','restart','deployment/kpcp-console')
  kubectl(management,'-n','platform-system','rollout','status','deployment/kpcp-console','--timeout=150s','--request-timeout=155s')
  await forward()
  const read = await api(environmentAPI(primary)).then(res=>res.json())
  assert.equal(read.uid,env.metadata.uid)
  assert.equal(read.nodeCount,2)
  const prior = await api(runAPI(plan)+'/approve',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify(planBinding(plan))})
  assert.equal(prior.status,409)
  receipt.boundary.oldPlanAfterUpdate = prior.status
  assert.equal(scoped('terraformruns').filter(run=>run.spec.planRunUID===update.planRunUID && run.spec.operation==='Apply').length,1)
  receipt.consoleRestart = true
  await navigate(page, '/', 'Dashboard')
  await page.getByRole('link',{name:primary,exact:true}).waitFor()
  await shot(page, 'dashboard-light')
  await button(page,'Toggle theme').click()
  await page.getByRole('menuitem',{name:'Dark',exact:true}).click()
  await page.locator('html.dark').waitFor()
  await shot(page, 'dashboard-dark')
  await navigate(page, '/environments', 'Environments')
  await page.getByText(primary,{exact:true}).first().waitFor()
  await shot(page, 'environment-list')
  await page.goBack()
  await heading(page,'Dashboard').waitFor()
  await page.goForward()
  await heading(page,'Environments').first().waitFor()
  await page.setViewportSize({width:390,height:844})
  await button(page,'Toggle Sidebar').click()
  await page.getByRole('dialog').waitFor()
  await shot(page,'mobile-navigation')
  await page.keyboard.press('Escape')
  await page.setViewportSize({width:1440,height:900})
  await navigate(page,'/settings?section=language','Settings')
  await page.getByRole('combobox',{name:'Display language'}).click()
  await page.getByRole('option',{name:'简体中文'}).click()
  await page.locator('html[lang=zh-CN]').waitFor()
  await page.reload({waitUntil:'domcontentloaded'})
  await heading(page,'设置').waitFor()
  await page.getByRole('combobox',{name:'显示语言'}).click()
  await page.getByRole('option',{name:'English'}).click()
  await page.locator('html[lang=en]').waitFor()
  receipt.bilingualNavigation = true
  pass('Console restart, existing state query, history navigation and responsive production views')

  stage = 'normal independent Destroy'
  await deleteFromConsole(page,primary)
  const destroyPlan = await planFor(advanced,'Destroy',update.stackGeneration)
  assert.notEqual(destroyPlan.metadata.uid,updatedPlan.metadata.uid)
  assert.equal(get(target,'-n',cacheNamespace,'valkeyclusters.cache.halter.io').items.length,0)
  const destroy = await approve(page,advanced,destroyPlan)
  destroy.runner = await application(destroyPlan,'Succeeded')
  await eventually('normal Environment finalization', () => !kubeEnv(primary))
  assert.deepEqual(ownedBuckets('live'),[])
  assert.equal(get(target,'-n',cacheNamespace,'valkeyclusters.cache.halter.io').items.length,0)
  const retained = get(target,'-n',cacheNamespace,'pvc').items
  const volumes = get(target,'pv').items
  assert(pvcIDs.every(id=>retained.some(p=>p.metadata.uid===id) || volumes.some(p=>p.spec.claimRef?.uid===id && p.spec.persistentVolumeReclaimPolicy==='Retain')))
  const removed = await api(environmentAPI(primary))
  assert.equal(removed.status,404)
  receipt.environments[primary].cleanup = { ownedBucketsAbsent:true, halterRemoved:true, retainedStorage:pvcIDs.length,
    finalized:true, consoleStatus:removed.status }
  pass('Distinct Destroy plan and approval, runtime deletion, retained storage, and normal finalization')

  stage = 'real E04 Recovery'
  const recoveryEnv = await create(page,recovery,'product-recovery',false)
  const ambiguousPlan = await planFor(recoveryEnv,'Reconcile')
  assert.notEqual(ambiguousPlan.spec.workspace,first.workspace)
  // Withhold the terminal receipt for this isolated apply, while the S3
  // resource and state mutations still use the real Runner and emulator.
  await setFault({method:'PUT',path:'^/'+artifacts+'/runs/[0-9a-f-]+/terminal-result\\.json$',action:'status',status:403})
  let ambiguous
  try {
    const original = await approve(page,recoveryEnv,ambiguousPlan)
    ambiguous = await application(ambiguousPlan,'Indeterminate')
    original.runner = ambiguous
  } finally {
    await setFault(null)
  }
  assert(!ambiguous.evidenceCaptured && ambiguous.runnerExitCode>0 && ownedBuckets('recovery').length===2)
  const fenced = await eventually('RecoveryRequired durable fence', () => {
    const object = stackOf(recoveryEnv)
    return hasCondition(object,'Ready','Unknown','RecoveryRequired') && object
  })
  const projection = await eventually('live Recovery API projection', async () => {
    const detail = await api(environmentAPI(recovery)).then(res=>res.json())
    return detail.infrastructureDetail?.condition?.reason==='RecoveryRequired' &&
      detail.runtimeDetail?.mutationBlocked &&
      detail.terraformRuns?.some(run=>run.uid===ambiguous.runUID && run.outcome==='Indeterminate') && detail
  })
  assert.equal(projection.infrastructure,'Unknown')
  await navigate(page, detailPath(recovery), recovery)
  await page.getByRole('tab',{name:'Infrastructure',exact:true}).click()
  await page.getByText(/^Recovery\s?Required$/i).waitFor()
  await page.getByRole('tab',{name:'Recovery',exact:true}).click()
  await page.getByText('Indeterminate',{exact:true}).waitFor()
  await page.getByText('Blocked',{exact:true}).waitFor()
  await shot(page,'recovery-required')
  receipt.recovery = {scenario:'E04', original:ambiguous, fenceObserved:true,
    infrastructureReason:projection.infrastructureDetail.condition.reason, browserOutcome:'Indeterminate', finalized:false}
  await deleteFromConsole(page,recovery)
  await eventually('durable recovery mutation fence', () => stackOf(recoveryEnv)?.spec.mutationFence === true)
  kubectl(management,'-n',namespace,'annotate','infrastack',fenced.metadata.name,
    'platform.example.io/recovery-request='+ambiguous.runUID+'/product')
  const recoveryPlan = await planFor(recoveryEnv,'Recovery',0,ambiguous.runUID)
  assert.equal(recoveryPlan.spec.recovery.jobUID,ambiguous.jobUID)
  const observedState = state(recoveryPlan.spec.workspace)
  assert.notEqual(recoveryPlan.metadata.uid,ambiguousPlan.metadata.uid)
  const correction = await approve(page,recoveryEnv,recoveryPlan)
  correction.runner = await application(recoveryPlan,'Succeeded')
  assert(correction.runner.recoveryVerified)
  correction.state = state(correction.workspace)
  assert.equal(correction.state.lineage,observedState.lineage)
  assert(correction.state.serial > observedState.serial)
  await eventually('Recovery normal finalization', () => !kubeEnv(recovery))
  assert.deepEqual(ownedBuckets('recovery'),[])
  assert.equal((await api(environmentAPI(recovery))).status,404)
  Object.assign(receipt.recovery,{observedState,correction,finalized:true})
  pass('Uncertain terminal receipt, visible mutation fence, fresh Recovery approval and normal cleanup')

  assert.deepEqual(unexpected,[])
  receipt.pageErrors = unexpected.length
  receipt.status = 'PASS'
} catch (error) {
  receipt.status = 'FAIL'
  receipt.failedPhase = stage
  throw error
} finally {
  forwarding?.kill()
  for (const watcher of watchers) watcher.close()
  await browser.close()
  await writeFile(join(out,'receipt.json'),JSON.stringify(receipt,null,2)+'\n')
}
