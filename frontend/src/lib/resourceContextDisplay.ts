function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value);
}

// Only use metadata from this tool call. Target numbers are local to a run.
export function resourceContextDisplay(
  tool: string | undefined,
  detail: Record<string, unknown>
) {
  if (tool !== 'load_resource_context') return;
  const output = isRecord(detail.output) ? detail.output : undefined;
  const resource = detail.resource ?? output?.resource;
  if (!isRecord(resource)) return;
  const targets =
    output?.targets ??
    (isRecord(detail.arguments) ? detail.arguments.targets : undefined);
  const target =
    resource.target ??
    (Array.isArray(targets) && targets.length === 1 ? targets[0] : undefined);
  const { name, kind } = resource;
  if (
    typeof name !== 'string' ||
    !name ||
    typeof kind !== 'string' ||
    !kind ||
    typeof target !== 'string' ||
    !target
  )
    return;
  return {
    purpose: `加载${name}（${kind}）`,
    input: { targets: [{ target, name, kind }] }
  };
}
