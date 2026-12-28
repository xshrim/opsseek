export function applicationRuntimeLabel(runtimeKind: string) {
  const labels: Record<string, string> = {
    virtual_machine: '虚拟机',
    containerized: '容器化',
    cloud_native: '云原生',
    host: '虚拟机',
    vm: '虚拟机',
    container: '容器化',
    docker: '容器化',
    kubernetes: '云原生'
  };
  const normalized = String(runtimeKind ?? '')
    .trim()
    .toLowerCase();
  return labels[normalized] ?? (normalized || '未知');
}
