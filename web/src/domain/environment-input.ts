import { z } from 'zod'
import type { ClassInfo, DraftResponse } from './api'

const label = '[a-z0-9](?:[a-z0-9-]*[a-z0-9])?'
export const dnsSubdomain = new RegExp('^' + label + '(?:\\.' + label + ')*$')
export const dnsLabel = new RegExp('^' + label + '$')
const int32Max = 2147483647

export const emptyEnvironment = {
  name: '',
  namespace: 'default',
  classRef: '',
  region: '',
  nodeCount: '1',
  valkeyEnabled: false,
  valkeyShards: '1',
  valkeyReplicas: '1',
}

export type EnvironmentInput = typeof emptyEnvironment
export type EnvironmentPayload = DraftResponse['intent']
export type CapacityBounds = ClassInfo['capacityBounds']

export function nodeError(raw: string, bounds?: CapacityBounds) {
  if (!/^\d+$/.test(raw) || Number(raw) > int32Max)
    return 'Enter a whole number of nodes.'
  const count = Number(raw)
  if ((bounds?.minNodeCount ?? 0) > count)
    return 'Node count is below the class minimum.'
  if (bounds?.maxNodeCount && count > bounds.maxNodeCount)
    return 'Node count exceeds the class maximum.'
}

export function environmentSchema(classes: ClassInfo[]) {
  return z
    .object({
      name: z
        .string()
        .max(253, 'Use a Kubernetes resource name.')
        .regex(dnsSubdomain, 'Use a Kubernetes resource name.'),
      namespace: z
        .string()
        .max(63, 'Use a Kubernetes namespace name.')
        .regex(dnsLabel, 'Use a Kubernetes namespace name.'),
      classRef: z.string().min(1, 'Select an available EnvironmentClass.'),
      region: z.string().trim(),
      nodeCount: z.string(),
      valkeyEnabled: z.boolean(),
      valkeyShards: z.string(),
      valkeyReplicas: z.string(),
    })
    .superRefine((value, context) => {
      const selected = classes.find((item) => item.name === value.classRef)
      const add = (field: keyof EnvironmentInput, message: string) =>
        context.addIssue({ code: 'custom', path: [field], message })
      if (!selected?.ready || selected.deleting)
        add('classRef', 'Select an available EnvironmentClass.')
      const limit = selected?.capacityBounds.maxEnvironments
      if (selected && limit && selected.usageCount >= limit)
        add('classRef', 'The class environment limit has been reached.')
      const region = value.region || selected?.defaultRegion || ''
      if (
        selected?.allowedRegions?.length &&
        !selected.allowedRegions.includes(region)
      )
        add('region', 'Choose a region allowed by the class.')
      const capacity = nodeError(value.nodeCount, selected?.capacityBounds)
      if (capacity) add('nodeCount', capacity)
      if (value.valkeyEnabled) {
        if (nodeError(value.valkeyShards) || Number(value.valkeyShards) < 1)
          add('valkeyShards', 'Enter at least one shard.')
        if (nodeError(value.valkeyReplicas))
          add('valkeyReplicas', 'Enter zero or more replicas per shard.')
      }
    })
}

export function toEnvironmentPayload(
  input: EnvironmentInput
): EnvironmentPayload {
  return {
    name: input.name,
    namespace: input.namespace,
    classRef: input.classRef,
    region: input.region || undefined,
    nodeCount: Number(input.nodeCount),
    valkeyEnabled: input.valkeyEnabled,
    valkeyShards: input.valkeyEnabled ? Number(input.valkeyShards) : 0,
    valkeyReplicas: input.valkeyEnabled ? Number(input.valkeyReplicas) : 0,
  }
}

export function draftFields(intent: EnvironmentPayload): EnvironmentInput {
  return {
    ...intent,
    region: intent.region || '',
    nodeCount: String(intent.nodeCount),
    valkeyShards: String(intent.valkeyShards ?? 1),
    valkeyReplicas: String(intent.valkeyReplicas ?? 1),
  }
}
