import { describe, expect, it } from 'vitest'
import type { EnvironmentDetail, TerraformRun } from './api'
import { approvalBinding, approvalIssue, sameBinding } from './approval'

const run: TerraformRun = {
  uid: 'run-a',
  name: 'ready-plan',
  namespace: 'apps',
  operation: 'Plan',
  state: 'Ready',
  createdAt: '2026-01-01T00:00:00Z',
  planExpiresAt: '2026-01-01T00:30:00Z',
  planRef: 'plans/saved.binary',
  planDigest: 'plan-digest',
  executionContextDigest: 'context-digest',
  effectivePlanInputDigest: 'input-digest',
  planReportRef: 'plans/report.json',
  planReportDigest: 'report-digest',
  hasChanges: true,
  outcome: 'ChangesPresent',
  artifactsReady: true,
  evidenceCaptured: true,
}
const environment: EnvironmentDetail = {
  uid: 'environment-a',
  name: 'app',
  namespace: 'apps',
  generation: 1,
  phase: 'WaitingApproval',
  nodeCount: 1,
  ready: false,
  readyStatus: 'False',
  target: {},
  infrastructure: 'WaitingApproval',
  runtime: 'Pending',
  createdAt: run.createdAt,
  conditions: [],
  terraformRuns: [run],
  approvals: [],
  evidence: {},
  timeline: [],
  timelineNote: '',
  infrastructureDetail: {
    name: 'infra-a',
    state: 'WaitingApproval',
    latestPlanRun: run.name,
    convergenceEvidence: false,
    condition: { type: 'Ready', status: 'False', reason: 'WaitingApproval' },
  },
}
const now = Date.parse(run.createdAt)

describe('exact approval', () => {
  it('binds only the six keys accepted by the Go API', () => {
    expect(approvalIssue(environment, run, now)).toBeUndefined()
    expect(approvalBinding(run)).toEqual({
      planRunUID: 'run-a',
      planDigest: 'plan-digest',
      executionContextDigest: 'context-digest',
      effectivePlanInputDigest: 'input-digest',
      planReportRef: 'plans/report.json',
      planReportDigest: 'report-digest',
    })
  })

  it('rejects replacement identities, new bindings, stale plans and expired plans', () => {
    const reviewed = approvalBinding(run)!
    expect(
      sameBinding(
        reviewed,
        approvalBinding({ ...run, planReportDigest: 'replacement' })
      )
    ).toBe(false)
    expect(
      sameBinding(
        reviewed,
        approvalBinding({ ...run, effectivePlanInputDigest: undefined })
      )
    ).toBe(false)
    expect(approvalIssue(environment, { ...run, uid: 'other' }, now)).toMatch(
      /current Plan/
    )
    expect(
      approvalIssue(
        { ...environment, infrastructureDetail: undefined },
        run,
        now
      )
    ).toMatch(/current Plan/)
    expect(
      approvalIssue(environment, run, Date.parse(run.planExpiresAt!))
    ).toMatch(/expired/)
  })

  it('requires a decision for NoChange Recovery and not for an ordinary NoChange Plan', () => {
    const unchanged = { ...run, hasChanges: false, outcome: 'NoChange' }
    expect(approvalIssue(environment, unchanged, now)).toMatch(
      /does not require/
    )
    expect(
      approvalIssue(
        environment,
        { ...unchanged, recoveryOf: 'run-indeterminate' },
        now
      )
    ).toBeUndefined()
    expect(
      approvalIssue(environment, { ...run, evidenceCaptured: false }, now)
    ).toMatch(/complete Plan evidence/)
  })
})
