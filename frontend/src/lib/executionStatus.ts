export function executionStatusColor(status?: string) {
  switch (status) {
    case 'succeeded':
      return 'var(--theme-success)';
    case 'failed':
    case 'cancelled':
      return 'var(--theme-danger)';
    case 'queued':
    case 'planning':
    case 'collecting':
    case 'analyzing':
    case 'running':
    case 'generating':
    case 'answering':
      return 'var(--theme-warning)';
    default:
      return 'var(--theme-fg-subtle)';
  }
}
