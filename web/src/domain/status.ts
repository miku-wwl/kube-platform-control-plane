const names: Record<string, string> = {
  ChangesPresent: 'Changes present',
  NoChange: 'No change',
  NotCreated: 'Not created',
  NotReady: 'Not ready',
  PlanFailed: 'Plan failed',
  ReconciliationPending: 'Reconciling',
  RecoveryRequired: 'Recovery required',
  WaitingApproval: 'Awaiting approval',
}

export function statusLabel(value: string) {
  return Object.hasOwn(names, value) ? names[value] : value
}
