export const detailTabs = [
  { value: 'overview', label: 'Overview' },
  { value: 'infrastructure', label: 'Infrastructure' },
  { value: 'runs', label: 'Terraform runs' },
  { value: 'approvals', label: 'Approvals' },
  { value: 'runtime', label: 'Runtime' },
  { value: 'recovery', label: 'Recovery' },
  { value: 'applications', label: 'Applications' },
  { value: 'evidence', label: 'Evidence' },
  { value: 'timeline', label: 'Timeline' },
] as const

export type DetailTab = (typeof detailTabs)[number]['value']
