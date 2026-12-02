import { describe, expect, it } from 'vitest'
import type { ClassInfo } from './api'
import { classFormInput, classFormSchema, classRequest } from './class-input'
import { classDiagnosticMessage } from './class-validation'
import {
  draftFields,
  emptyEnvironment,
  environmentSchema,
  toEnvironmentPayload,
} from './environment-input'
import { recommendClass, release } from './release'

const classInfo: ClassInfo = {
  name: 'local-dev',
  uid: 'class-dev',
  version: '1',
  createdAt: '2026-01-01T00:00:00Z',
  deleting: false,
  usageCount: 0,
  provider: 'kubernetes',
  targetCluster: 'dev',
  defaultRegion: 'local',
  allowedRegions: ['local'],
  capacityBounds: { minNodeCount: 1, maxNodeCount: 3 },
  ready: true,
}

describe('environment inputs', () => {
  const schema = environmentSchema([classInfo])
  const valid = {
    ...emptyEnvironment,
    name: 'my-environment',
    classRef: classInfo.name,
  }

  it('enforces namespace, class-specific capacity, region and Valkey bounds', () => {
    expect(schema.safeParse(valid).success).toBe(true)
    for (const patch of [
      { namespace: 'invalid.namespace' },
      { nodeCount: '4' },
      { nodeCount: '1.5' },
      { region: 'other' },
      { valkeyEnabled: true, valkeyShards: '0' },
      { valkeyEnabled: true, valkeyReplicas: '-1' },
    ]) {
      expect(schema.safeParse({ ...valid, ...patch }).success).toBe(false)
    }
  })

  it('converts a reviewed advisory draft into input fields and preserves zero replicas', () => {
    const payload = toEnvironmentPayload({
      ...valid,
      valkeyEnabled: true,
      valkeyShards: '2',
      valkeyReplicas: '0',
    })
    expect(payload).toMatchObject({
      nodeCount: 1,
      valkeyEnabled: true,
      valkeyShards: 2,
      valkeyReplicas: 0,
    })
    expect(draftFields(payload)).toMatchObject({
      nodeCount: '1',
      valkeyReplicas: '0',
      classRef: classInfo.name,
    })
  })
})

describe('class release configuration', () => {
  it('derives both Terraform bindings and the Halter pins from the deployment lock', () => {
    const input = classFormInput('copy-release', recommendClass('small'))
    const parsed = classFormSchema.parse(input)
    const body = classRequest(parsed)
    expect(body.spec.version).toBe(release.version)
    expect(body.spec.source.revision).toBe(release.sourceRevision)
    expect(body.spec.executor.terraformVersion).toBe(
      release.runnerTerraformVersion
    )
    expect(body.spec.runnerProfile.terraformVersion).toBe(
      release.runnerTerraformVersion
    )
    expect(body.spec.executor.image).toBe(release.images.runner)
    expect(body.spec.runnerProfile.imageDigest).toBe(
      release.images.runner.split('@')[1]
    )
    expect(body.spec.runtimeProfile.operatorImage).toBe(release.images.halter)
    expect(body.spec.approvalPolicy).toBe('Manual')
    expect(body.spec.dataRetentionPolicy).toBe('Retain')
    expect(body.spec.capacityBounds.maxNodeCount).toBe(3)
  })

  it('rejects malformed advanced fields and preserves unrecognized diagnostics', () => {
    const fields = classFormInput('release-test', recommendClass())
    expect(
      classFormSchema.safeParse({ ...fields, runtimeJSON: '{}' }).success
    ).toBe(false)
    expect(
      classFormSchema.safeParse({
        ...fields,
        executionJSON: '{"inputs":{"region":5}}',
      }).success
    ).toBe(false)
    expect(
      classDiagnosticMessage(
        { code: 'FutureCode', message: 'Original message' },
        'fallback',
        (text) => text
      )
    ).toBe('Original message')
  })
})
