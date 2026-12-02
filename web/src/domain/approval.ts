import type { EnvironmentDetail, TerraformRun } from './api'

export type ApprovalBinding = {
  planRunUID: string
  planDigest: string
  executionContextDigest: string
  effectivePlanInputDigest: string
  planReportRef: string
  planReportDigest: string
}

export function approvalBinding(
  run: TerraformRun
): ApprovalBinding | undefined {
  const {
    uid,
    planDigest,
    executionContextDigest,
    effectivePlanInputDigest,
    planReportRef,
    planReportDigest,
  } = run
  if (
    !uid ||
    !planDigest ||
    !executionContextDigest ||
    !effectivePlanInputDigest ||
    !planReportRef ||
    !planReportDigest
  )
    return
  return {
    planRunUID: uid,
    planDigest,
    executionContextDigest,
    effectivePlanInputDigest,
    planReportRef,
    planReportDigest,
  }
}

export function approvalIssue(
  environment: EnvironmentDetail,
  run: TerraformRun,
  now: number
) {
  const linked = environment.terraformRuns.some(
    (item) => item.uid === run.uid && item.name === run.name
  )
  if (
    !linked ||
    environment.namespace !== run.namespace ||
    environment.infrastructureDetail?.latestPlanRun !== run.name
  )
    return 'This run is no longer the current Plan for this environment.'
  if (run.approval) return 'Approval recorded'
  const eligible =
    run.operation === 'Plan' &&
    ((run.outcome === 'ChangesPresent' && run.hasChanges) ||
      (run.outcome === 'NoChange' && !!run.recoveryOf))
  if (!eligible) return 'This run does not require approval.'
  const stack = environment.infrastructureDetail
  if (!stack)
    return 'This run is no longer the current Plan for this environment.'
  if (stack.state !== 'Ready' && stack.condition?.reason !== 'WaitingApproval')
    return 'The infrastructure is not waiting for this approval.'
  if (
    run.state !== 'Ready' ||
    !run.artifactsReady ||
    !run.evidenceCaptured ||
    !run.planRef ||
    !approvalBinding(run)
  )
    return 'Waiting for complete Plan evidence.'
  const expires = Date.parse(run.planExpiresAt || '')
  if (!(expires > now))
    return 'The saved Plan has expired or has no recorded expiration.'
}

export function sameBinding(previous: ApprovalBinding, next?: ApprovalBinding) {
  return (
    !!next &&
    (Object.keys(previous) as (keyof ApprovalBinding)[]).every(
      (key) => previous[key] === next[key]
    )
  )
}
