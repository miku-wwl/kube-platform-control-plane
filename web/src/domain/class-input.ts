import { z } from 'zod'
import type { ClassSpec, RuntimeObject } from './api'
import { dnsSubdomain } from './environment-input'

const int32 = z.number().int().min(0).max(2147483647)
const executionData = z.strictObject({
  executionProfile: z.record(z.string(), z.unknown()).optional(),
  inputs: z.record(z.string(), z.string()).optional(),
})
const runtimeObjects = z.array(z.record(z.string(), z.unknown()))
const parses = (value: string, schema: z.ZodType) => {
  try {
    return schema.safeParse(JSON.parse(value)).success
  } catch {
    return false
  }
}
export const classFormSchema = z
  .object({
    name: z
      .string()
      .max(253, 'Use a Kubernetes resource name.')
      .regex(dnsSubdomain, 'Use a Kubernetes resource name.'),
    spec: z.custom<ClassSpec>(),
    regions: z.string(),
    executionJSON: z
      .string()
      .refine(
        (value) => parses(value, executionData),
        'Enter an object containing executionProfile and/or string-valued inputs.'
      ),
    runtimeJSON: z
      .string()
      .refine(
        (value) => parses(value, runtimeObjects),
        'Enter a JSON array of resource definitions.'
      ),
  })
  .superRefine(({ spec }, context) => {
    if (!spec.version.trim())
      context.addIssue({
        code: 'custom',
        path: ['spec', 'version'],
        message: 'Enter a class version.',
      })
    for (const [key, value] of Object.entries(spec.capacityBounds || {})) {
      if (value != null && !int32.safeParse(value).success)
        context.addIssue({
          code: 'custom',
          path: ['spec', 'capacityBounds', key],
          message: 'Enter a whole number within the supported range.',
        })
    }
    if (
      spec.executor.parallelism != null &&
      (!int32.safeParse(spec.executor.parallelism).success ||
        spec.executor.parallelism < 1)
    ) {
      context.addIssue({
        code: 'custom',
        path: ['spec', 'executor', 'parallelism'],
        message: 'Enter a positive whole number.',
      })
    }
  })
export type ClassFormInput = z.infer<typeof classFormSchema>
export type ClassRequest = { name: string; spec: ClassSpec }

export function classFormInput(
  name: string,
  original: ClassSpec
): ClassFormInput {
  const spec = structuredClone(original)
  spec.capacityBounds ??= {}
  return {
    name,
    spec,
    regions: spec.allowedRegions?.join(', ') || '',
    executionJSON: JSON.stringify(
      { executionProfile: spec.executionProfile, inputs: spec.inputs },
      null,
      2
    ),
    runtimeJSON: JSON.stringify(
      spec.runtimeProfile.runtimeObjects ?? [],
      null,
      2
    ),
  }
}

export function classRequest(input: ClassFormInput): ClassRequest {
  const spec = structuredClone(input.spec)
  const execution = JSON.parse(input.executionJSON) as Pick<
    ClassSpec,
    'executionProfile' | 'inputs'
  >
  spec.executionProfile = execution.executionProfile
  spec.inputs = execution.inputs
  for (const key of Object.keys(
    spec.capacityBounds
  ) as (keyof ClassSpec['capacityBounds'])[]) {
    if (spec.capacityBounds[key] == null) delete spec.capacityBounds[key]
  }
  if (spec.executor.parallelism == null) delete spec.executor.parallelism
  spec.allowedRegions = input.regions
    .split(',')
    .map((region) => region.trim())
    .filter(Boolean)
  spec.executor.terraformVersion = spec.runnerProfile.terraformVersion
  spec.executor.image = spec.runnerProfile.image
  spec.backend.authRef.serviceAccountName =
    spec.runnerProfile.serviceAccountName
  spec.runtimeProfile.runtimeObjects = JSON.parse(
    input.runtimeJSON
  ) as RuntimeObject[]
  return { name: input.name, spec }
}
