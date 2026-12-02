import type { ClassSpec } from './api'

export type ReleaseContract = {
  version: string
  sourceRevision: string
  platform: string
  runnerTerraformVersion: string
  runnerAWSProviderVersion: string
  images: Record<'controller' | 'runner' | 'halter', string>
  example: {
    apiVersion: string
    kind: string
    metadata: { name: string }
    spec: ClassSpec
  }
}

export const release = __KPCP_RELEASE__

export function recommendClass(
  profile: 'release' | 'small' | 'team' = 'release'
): ClassSpec {
  const spec = structuredClone(release.example.spec)
  spec.capacityBounds ??= {}
  if (profile === 'small') {
    spec.capacityBounds = {
      minNodeCount: 1,
      maxNodeCount: 3,
      maxEnvironments: 3,
      maxConcurrentPlans: 1,
      maxConcurrentApplies: 1,
    }
  }
  if (profile === 'team') {
    spec.capacityBounds = {
      minNodeCount: 1,
      maxNodeCount: 10,
      maxEnvironments: 10,
      maxConcurrentPlans: 2,
      maxConcurrentApplies: 1,
    }
  }
  return spec
}

export function availableClassName(suggested: string, names: string[]) {
  const base =
    suggested
      .toLowerCase()
      .replace(/[^a-z0-9.-]/g, '-')
      .replace(/^[.-]+|[.-]+$/g, '')
      .slice(0, 220)
      .replace(/[.-]+$/g, '') || 'new-class'
  if (!names.includes(base)) return base
  let suffix = 2
  while (names.includes(base + '-' + suffix)) suffix++
  return base + '-' + suffix
}
